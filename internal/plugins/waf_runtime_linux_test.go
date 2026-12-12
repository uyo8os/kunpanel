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
func TestWafOpenRestyCCAndRotation(t *testing.T) {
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
	conf := defaultWafConfig()
	conf.CcLimit, conf.CcInterval = 5, 1
	conf.IpBanEnable, conf.IpBanThreshold, conf.IpBanDuration = true, 2, 4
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
        set $kunpanel_site_waf "1:${host}:";
        access_by_lua_file waf.lua;
        location / { content_by_lua_block { ngx.say("ok") } }
    }
}`
	if err := os.WriteFile(filepath.Join(dir, "nginx.conf"), []byte(config), 0600); err != nil {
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
	defer client.CloseIdleConnections()
	request := func(host string, want int) {
		t.Helper()
		res, err := client.Get("http://" + host + "/")
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("site %s: got %d, want %d", host, res.StatusCode, want)
		}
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
}
