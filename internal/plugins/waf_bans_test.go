package plugins

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func recordHits(t *testing.T, ts time.Time, ip string, count int) string {
	t.Helper()
	dir := filepath.Dir(wafLogPath())
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "hits-"+ts.UTC().Format("2006010215")+".cnt")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for range count {
		if _, err := fmt.Fprintf(f, "%d %s\n", ts.Unix(), ip); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func TestAutoBanDuringScan(t *testing.T) {
	t.Setenv("KP_DATA_DIR", t.TempDir())
	const ip = "198.51.100.25"
	now := time.Now().UTC().Truncate(time.Hour).Add(5 * time.Minute)
	recordHits(t, now, ip, 1)
	recordHits(t, now.Add(time.Second), ip, 1)
	for i, want := range []int{1, 2, 2} {
		counts, err := readHitCounts(now.Add(time.Duration(i)*time.Minute), nil)
		if err != nil || counts[ip] != want {
			t.Fatalf("scan %d: got %v want %d: %v", i, counts, want, err)
		}
	}
}

func TestIndependentAutoBansAndRelease(t *testing.T) {
	t.Setenv("KP_DATA_DIR", t.TempDir())
	const ip = "198.51.100.7"
	const other = "2001:db8::7"
	const old = "203.0.113.9"
	c := defaultWafConfig()
	c.AutoBanEnable, c.AutoBanThreshold, c.AutoBanHours = true, 3, 1
	c.AutoBlackList = []string{old}
	now := time.Now().UTC().Add(-2 * time.Minute).Truncate(time.Second)
	expired := recordHits(t, now.Add(-26*time.Hour), ip, 3)
	recordHits(t, now.Add(-23*time.Hour), ip, 1)
	recordHits(t, now.Add(-time.Second), ip, 1)
	recordHits(t, now, "127.0.0.1", 4)
	recordHits(t, now, "192.168.1.1", 4)
	if err := PruneWafLogs(now); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(expired); !os.IsNotExist(err) {
		t.Fatal("expired counts retained")
	}
	check := func(ts time.Time, want ...string) {
		t.Helper()
		_, list, err := scanAndSaveWafAutoBan(c, ts)
		if err != nil || !slices.Equal(list, want) {
			t.Fatalf("at %v: got %v want %v: %v", ts, list, want, err)
		}
	}
	check(now, old)
	check(now, old)
	recordHits(t, now, ip, 1)
	recordHits(t, now, other, 3)
	if err := ClearWafLogs(); err != nil {
		t.Fatal(err)
	}
	check(now, old, ip, other)
	records := ListWafBans(t.Context())
	if records.RuntimeError == "" || len(records.Items) != 3 {
		t.Fatalf("partial list: %+v", records)
	}
	for _, r := range records.Items {
		if r.IP == old {
			if r.Start != 0 || r.Expires != 0 {
				t.Fatal("invented time for legacy ban")
			}
			continue
		}
		if r.Expires-r.Start != 3600 || r.Start != now.Unix() {
			t.Fatalf("times: %+v", r)
		}
		if r.IP == ip {
			if err := ReleaseWafBan(t.Context(), r); err != nil {
				t.Fatal(err)
			}
			if err := ReleaseWafBan(t.Context(), r); !errors.Is(err, errBanChanged) {
				t.Fatal("stale release accepted")
			}
		}
	}
	c = loadWafConfig()
	hitBuckets = nil // panel restart
	check(time.Now(), old, other)
	check(now.Add(time.Hour), old)
	recordHits(t, now.Add(time.Hour+time.Minute), ip, 3)
	check(now.Add(time.Hour+time.Minute), old, ip)
}

func TestManualBanReleaseKeepsOtherSources(t *testing.T) {
	t.Setenv("KP_DATA_DIR", t.TempDir())
	c := defaultWafConfig()
	const ip = "198.51.100.8"
	c.AutoBlackList = []string{ip}
	c.IpBlack = []string{"192.0.2.0/24"}
	if err := saveWafConfig(c); err != nil {
		t.Fatal(err)
	}
	st := GetWafSettings()
	st.IpBlack = append(st.IpBlack, ip)
	if err := SaveWafSettings(st); err != nil {
		t.Fatal(err)
	}
	rows := ListWafBans(t.Context())
	if len(rows.Items) != 3 || rows.Items[0].IP != ip || rows.Items[0].Kind != "manual" || rows.Items[0].Start == 0 {
		t.Fatalf("%+v", rows)
	}
	if err := ReleaseWafBan(t.Context(), rows.Items[0]); err != nil {
		t.Fatal(err)
	}
	c = loadWafConfig()
	if !slices.Equal(c.IpBlack, []string{"192.0.2.0/24"}) || !slices.Equal(c.AutoBlackList, []string{ip}) {
		t.Fatalf("bad release: %v %v", c.IpBlack, c.AutoBlackList)
	}
}
