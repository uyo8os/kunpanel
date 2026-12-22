package plugins

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Exercise the embedded Lua engine on a private socket when OpenResty is available.
func startWafEngine(t *testing.T, conf *wafConfigFile) func(string, string, string, int) {
	t.Helper()
	bin, err := exec.LookPath("openresty")
	if err != nil {
		t.Skip("requires OpenResty")
	}
	t.Setenv("KP_DATA_DIR", t.TempDir())
	dir := wafDir()
	logs := filepath.Dir(wafLogPath())
	if err := os.MkdirAll(logs, 0755); err != nil {
		t.Fatal(err)
	}
	if err := saveWafConfig(conf); err != nil {
		t.Fatal(err)
	}
	script, err := assets.ReadFile("wafassets/waf.lua")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "waf.lua"), bytes.ReplaceAll(script, []byte("/usr/local/kunwaf"), []byte(dir)), 0600); err != nil {
		t.Fatal(err)
	}
	const config = `daemon off;
master_process off;
error_log stderr;
events {}
http {
    lua_shared_dict kunwaf_cc 1m;
    lua_shared_dict kunwaf_ban 1m;
    lua_shared_dict kunwaf_viol 1m;
    access_log off;
    server {
        listen unix:waf.sock;
        set_real_ip_from unix:;
        real_ip_header X-Real-IP;
        set $kunpanel_site_waf "1:${host}:";
        access_by_lua_file waf.lua;
        location / { content_by_lua_block { ngx.say("ok") } }
    }
}`
	control, err := withWafControl(nil, true)
	if err != nil {
		t.Fatal(err)
	}
	configWithControl := strings.Replace(config, "http {", "http {\n"+string(control), 1)
	if err := os.WriteFile(filepath.Join(dir, "nginx.conf"), []byte(configWithControl), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), bin, "-p", dir+"/", "-c", "nginx.conf")
	cmd.Dir = dir
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	socket := filepath.Join(dir, "waf.sock")
	for deadline := time.Now().Add(3 * time.Second); !exists(socket) && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
	}
	client := http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		},
	}}
	t.Cleanup(client.CloseIdleConnections)
	return func(host, path, ip string, want int) {
		t.Helper()
		req, err := http.NewRequest("GET", "http://"+host+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Real-IP", ip)
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("site %s%s (%s): got %d, want %d", host, path, ip, res.StatusCode, want)
		}
	}
}

func TestWafOpenRestyCCAndRotation(t *testing.T) {
	conf := defaultWafConfig()
	conf.CcLimit, conf.CcInterval = 5, 1
	conf.AutoBanEnable, conf.AutoBanThreshold = true, 2
	conf.IpBanEnable, conf.IpBanThreshold, conf.IpBanDuration = true, 2, 4
	do := startWafEngine(t, conf)
	logs := filepath.Dir(wafLogPath())
	request := func(host string, want int) { do(host, "/", "192.0.2.19", want) }
	if got := ListWafBans(t.Context()); got.RuntimeError != "" || len(got.Items) != 0 {
		t.Fatalf("expected empty ban list before traffic: %+v", got)
	}
	// Start near the beginning of a CC window.
	time.Sleep(time.Until(time.Now().Truncate(time.Second).Add(1100 * time.Millisecond)))
	for range 5 {
		request("a.test", 200)
	}
	request("a.test", 403)
	request("a.test", 403)
	expires := time.Now().Add(4100 * time.Millisecond)
	request("b.test", 200)
	if got, err := WafLogs(2); err != nil || len(got) != 2 || got[0].Rule != "cc" || got[1].Rule != "cc" {
		t.Fatalf("wanted two CC events before the ban, got %+v, err=%v", got, err)
	}

	// Each batch exceeds 8 MiB. Trigger both rotations with the banned IP.
	record, err := json.Marshal(WafLogEntry{Time: time.Now().Add(-time.Minute).Format(time.RFC3339),
		IP: "192.0.2.11", Rule: "cc", Action: "block", Detail: strings.Repeat("x", 450)})
	if err != nil {
		t.Fatal(err)
	}
	batch := bytes.Repeat(append(record, '\n'), 18500)
	for range 2 {
		time.Sleep(1100 * time.Millisecond)
		now := time.Now().UTC()
		path := filepath.Join(logs, "waf-"+now.Format("2006010215")+".log")
		f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.Write(batch)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		request("a.test", 403)
	}
	if files, err := filepath.Glob(filepath.Join(logs, "waf-*-*.log")); err != nil || len(files) != 2 {
		t.Fatalf("expected two distinct archive files, got %v, err=%v", files, err)
	}
	page, err := QueryWafLogs(t.Context(), WafLogQuery{IP: "192.0.2.11"})
	if err != nil || page.Total != 37000 {
		t.Fatalf("rotated events = %d, want 37000, err=%v", page.Total, err)
	}
	if added, _, err := scanWafAutoBan(20000, nil); err != nil || len(added) != 1 || added[0] != "192.0.2.11" {
		t.Fatalf("auto-ban across rotations: %v, %v", added, err)
	}
	if WafStats()["total"] != 37004 || WafDailyDigest().Total != 37004 {
		t.Fatal("expected both batches, two CC events and two IP ban events")
	}
	time.Sleep(time.Until(expires))
	request("a.test", 200)
	// Two sites can ban the same client independently. Clearing logs must
	// not affect the list; releasing one site must also reset its counters.
	for _, host := range []string{"a.test", "b.test"} {
		time.Sleep(time.Until(time.Now().Truncate(time.Second).Add(1050 * time.Millisecond)))
		for range 5 {
			request(host, 200)
		}
		request(host, 403)
		request(host, 403)
	}
	if err := ClearWafLogs(); err != nil {
		t.Fatal(err)
	}
	bans := ListWafBans(t.Context())
	if len(bans.Items) != 2 || bans.RuntimeError != "" {
		t.Fatalf("runtime bans: %+v", bans)
	}
	first := bans.Items[0]
	if first.Reason != "cc" || first.Expires-first.Start != 4 || first.Scope != "site:"+first.Host+":" {
		t.Fatalf("wrong ban: %+v", first)
	}
	if err := ReleaseWafBan(t.Context(), first); err != nil {
		t.Fatal(err)
	}
	if err := ReleaseWafBan(t.Context(), first); err == nil {
		t.Fatal("stale release succeeded")
	}
	request(first.Host, 200)
	request(bans.Items[1].Host, 403)
	if got := ListWafBans(t.Context()); len(got.Items) != 1 || got.Items[0].Host == first.Host {
		t.Fatalf("unexpected remaining bans: %+v", got)
	}
	if err := ClearWafLogs(); err != nil {
		t.Fatal(err)
	}
	added, _, err := RunWafAutoBan(0)
	if err != nil || len(added) != 1 || added[0] != "192.0.2.19" {
		t.Fatalf("independent counts after log cleanup: %v %v", added, err)
	}
	time.Sleep(5100 * time.Millisecond)
	request("third.test", 403)
	if got, err := WafLogs(1); err != nil || len(got) != 1 || got[0].Rule != "ip_auto_ban" {
		t.Fatalf("expected global automatic ban event, got %+v, err=%v", got, err)
	}
	if err := ClearWafAutoBan(); err != nil {
		t.Fatal(err)
	}
	if _, remaining, err := RunWafAutoBan(0); err != nil || len(remaining) != 0 {
		t.Fatalf("old hits restored after clear: %v %v", remaining, err)
	}
	time.Sleep(5100 * time.Millisecond)
	request("third.test", 200)
}

func TestWafOpenRestyShortBanAndRepeatedTriggers(t *testing.T) {
	conf := defaultWafConfig()
	conf.CcLimit, conf.CcInterval = 5, 3600
	conf.IpBanEnable, conf.IpBanThreshold, conf.IpBanDuration = true, 1, 2
	conf.DirscanEnable, conf.DirscanThreshold, conf.DirscanWindow = true, 2, 3600
	conf.HoneypotEnable, conf.HoneypotPaths = true, []string{"/trap"}
	conf.AutoBanEnable = true
	conf.AutoBlackList = []string{"192.0.2.20"}
	request := startWafEngine(t, conf)
	const ip = "2001:db8::10"
	request("a.test", "/", "::ffff:192.0.2.20", 403)
	for range 5 {
		request("a.test", "/", ip, 200)
	}
	request("a.test", "/", ip, 403)
	request("a.test", "/trap", ip, 403)
	request("b.test", "/one", ip, 200)
	request("b.test", "/two", ip, 200)
	request("b.test", "/three", ip, 403)
	request("c.test", "/trap", ip, 404)
	bans := ListWafBans(t.Context())
	if len(bans.Items) != 4 {
		t.Fatalf("unexpected bans: %+v", bans)
	}
	request("c.test", "/trap", ip, 403)
	for _, row := range bans.Items {
		if row.Host == "c.test" {
			if row.Reason != "honeypot" || ReleaseWafBan(t.Context(), row) != nil {
				t.Fatal("repeat hit replaced the original honeypot ban")
			}
		}
	}
	time.Sleep(2200 * time.Millisecond)
	request("a.test", "/", ip, 200)
	request("b.test", "/one", ip, 200)
	request("b.test", "/two", ip, 200)
	request("b.test", "/three", ip, 403)
	request("c.test", "/", ip, 200)
	counts, err := readHitCounts(time.Now(), nil)
	if err != nil || counts[ip] != 4 || len(counts) != 1 {
		t.Fatalf("expected four fresh events only, got %v: %v", counts, err)
	}
}

func TestWafOpenRestyAlertAndMonitor(t *testing.T) {
	for _, mode := range []string{"monitor", "alert"} {
		t.Run(mode, func(t *testing.T) {
			conf := defaultWafConfig()
			conf.Mode, conf.AutoBanEnable = mode, true
			conf.IpBanEnable, conf.IpBanThreshold, conf.IpBanDuration = true, 2, 60
			conf.CustomRules = []CustomRule{{Pattern: "test-event", Label: "test"}}
			conf.CcLimit, conf.CcInterval = 5, 3600
			request := startWafEngine(t, conf)
			const ip = "192.0.2.18"
			for range 5 {
				request("a.test", "/", ip, 200)
			}
			request("a.test", "/test-event", ip, 200)
			request("a.test", "/test-event", ip, 200)
			want, status := 0, 200
			if mode == "alert" {
				want, status = 2, 403
			}
			request("a.test", "/", ip, status)
			counts, err := readHitCounts(time.Now(), nil)
			if err != nil || counts[ip] != want {
				t.Fatalf("counted multiple hits per request: %v, %v", counts, err)
			}
		})
	}
}
