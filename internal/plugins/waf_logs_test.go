package plugins

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestWafAutoBanScansRetainedLogs(t *testing.T) {
	t.Setenv("KP_DATA_DIR", t.TempDir())
	path := wafLogPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	recent := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	event := WafLogEntry{Time: recent, IP: "198.51.100.9", Rule: "custom", Action: "block"}
	line, err := json.Marshal(event)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, bytes.Repeat(append(line, '\n'), 2001), 0o600); err != nil {
		t.Fatal(err)
	}
	event.RequestID = "same-request"
	rotation, err := os.Create(path + ".old")
	if err != nil {
		t.Fatal(err)
	}
	enc := json.NewEncoder(rotation)
	for _, e := range []WafLogEntry{event, event, {
		Time: time.Now().Add(-25 * time.Hour).Format(time.RFC3339), IP: event.IP, Rule: event.Rule, Action: event.Action,
	}} {
		if err := enc.Encode(e); err != nil {
			rotation.Close()
			t.Fatal(err)
		}
	}
	if err := rotation.Close(); err != nil {
		t.Fatal(err)
	}

	added, _, err := scanWafAutoBan(2002, nil)
	if err != nil || !slices.Equal(added, []string{event.IP}) {
		t.Fatalf("threshold including rotated records: added=%v err=%v", added, err)
	}
	added, _, err = scanWafAutoBan(2003, nil)
	if err != nil || len(added) != 0 {
		t.Fatalf("duplicate or expired record counted: added=%v err=%v", added, err)
	}
}

func TestWafLogPrivacyAndBlockCounts(t *testing.T) {
	t.Setenv("KP_DATA_DIR", t.TempDir())
	path := wafLogPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Add(-time.Second).Format(time.RFC3339)
	var log bytes.Buffer
	enc := json.NewEncoder(&log)
	for _, e := range []WafLogEntry{
		{Time: now, Rule: "custom", Action: "block", URI: "/notes?key=example", Detail: "example", UA: "example"},
		{Time: now, Rule: "custom", Action: "alert", Redacted: true, URI: "/notes", Detail: "查询参数"},
		{Time: now, Rule: "custom", Action: "monitor"},
		{Time: now, Rule: "rule_error", Action: "block"},
		{Time: now, Rule: "body_limit", Action: "notice"},
	} {
		if err := enc.Encode(e); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(path, log.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if total := WafStats()["total"]; total != 1 {
		t.Fatalf("dashboard counted %v blocks, want 1", total)
	}
	if total := WafDailyDigest().Total; total != 1 {
		t.Fatalf("digest counted %d blocks, want 1", total)
	}
	events, err := WafLogs(5)
	if err != nil || len(events) != 5 {
		t.Fatalf("logs: len=%d err=%v", len(events), err)
	}
	old := events[4]
	if old.URI != "/notes" || old.Detail != "" || old.UA != "" || events[3].Detail != "查询参数" {
		t.Fatalf("unexpected redaction: legacy=%+v current=%+v", old, events[3])
	}
}

func TestWafTrustedProxiesAcceptOnlyExplicitNetworks(t *testing.T) {
	settings := WafSettings{
		RealIPHeader: "X-Forwarded-For", TrustedProxies: []string{"192.0.2.3/24", "2001:0db8:0::1"},
	}
	if err := normalizeWafTrustedProxies(&settings); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(settings.TrustedProxies, []string{"192.0.2.0/24", "2001:db8::1"}) {
		t.Fatalf("unexpected trusted networks: %v", settings.TrustedProxies)
	}
	for _, invalid := range []string{"", "0.0.0.0/0", "::/0", ".*", "2001:db8::1%eth0"} {
		settings.TrustedProxies = []string{invalid}
		if err := normalizeWafTrustedProxies(&settings); err == nil {
			t.Errorf("accepted invalid proxy %q", invalid)
		}
	}
}
