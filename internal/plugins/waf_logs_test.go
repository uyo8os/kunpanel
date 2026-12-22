package plugins

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestWafMultipleRotationsPerHour(t *testing.T) {
	t.Setenv("KP_DATA_DIR", t.TempDir())
	dir := filepath.Dir(wafLogPath())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	prefix := filepath.Join(dir, "waf-"+now.Format("2006010215"))
	newer := "-1796600002000-" + strings.Repeat("a", 32) + ".log"
	older := "-1796600001000-" + strings.Repeat("b", 32) + ".log"
	for _, suffix := range []string{".log.old", older, newer, ".log"} {
		appendWafLogTestEntries(t, prefix+suffix, WafLogEntry{
			Time: now.Add(-time.Minute).Format(time.RFC3339), IP: "192.0.2.11",
			SiteID: "site_a", Rule: "cc", Action: "block", RequestID: suffix,
		})
	}
	expired := filepath.Join(dir, "waf-"+now.Add(-25*time.Hour).Format("2006010215")+older)
	unrelated := prefix + "-1796600001000-not-an-archive.log"
	for _, name := range []string{expired, unrelated} {
		appendWafLogTestEntries(t, name, WafLogEntry{Rule: "custom"})
	}
	if err := PruneWafLogs(now); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(expired); !os.IsNotExist(err) {
		t.Fatalf("expired rotation still present: %v", err)
	}
	for i, want := range []string{".log", newer, older, ".log.old"} {
		page, err := queryWafLogs(context.Background(), WafLogQuery{
			Page: i + 1, PageSize: 1, SiteID: "site_a", IP: "192.0.2.11", Rule: "cc",
		}, now, nil)
		if err != nil || page.Total != 4 || len(page.Items) != 1 || page.Items[0].RequestID != want {
			t.Fatalf("page %d = %+v, want %s, err=%v", i+1, page, want, err)
		}
	}
	if WafStats()["total"] != 4 || WafDailyDigest().Total != 4 {
		t.Fatal("not all rotations counted in statistics")
	}
	if added, _, err := scanWafAutoBan(4, nil); err != nil || !slices.Equal(added, []string{"192.0.2.11"}) {
		t.Fatalf("auto-ban across rotations: %v, %v", added, err)
	}
	if err := ClearWafLogs(); err != nil {
		t.Fatal(err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 || files[0].Name() != filepath.Base(unrelated) {
		t.Fatalf("unexpected files after clearing rotations: %v, %v", files, err)
	}
}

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

func TestWafLongLogEntryDoesNotInterruptAutoBan(t *testing.T) {
	t.Setenv("KP_DATA_DIR", t.TempDir())
	path := wafLogPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Add(-time.Minute).Format(time.RFC3339)
	appendWafLogTestEntries(t, path,
		WafLogEntry{Time: now, IP: "198.51.100.9", Rule: "custom", Action: "block", UA: strings.Repeat("a", 300<<10)},
		WafLogEntry{Time: now, IP: "198.51.100.9", Rule: "custom", Action: "block"},
	)
	if total := WafStats()["total"]; total != 2 {
		t.Fatalf("dashboard count with large log record = %v, want 2", total)
	}
	added, _, err := scanWafAutoBan(2, nil)
	if err != nil || !slices.Equal(added, []string{"198.51.100.9"}) {
		t.Fatalf("large log record interrupted auto-ban: added=%v err=%v", added, err)
	}
}

func TestWafLogsKeepOriginalDetailAndOnlyCountBlocks(t *testing.T) {
	t.Setenv("KP_DATA_DIR", t.TempDir())
	path := wafLogPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Add(-time.Second).Format(time.RFC3339)
	var log bytes.Buffer
	enc := json.NewEncoder(&log)
	for _, e := range []WafLogEntry{
		{Time: now, Rule: "cc", Action: "challenge", Status: 200},
		{Time: now, Rule: "custom", Action: "block", Status: 403, URI: "/notes?key=example", Detail: "example", UA: "example"},
		{Time: now, Rule: "custom", Action: "alert", URI: "/notes", Detail: "请求体 | ordinary text"},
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
	events, err := WafLogs(6)
	if err != nil || len(events) != 6 {
		t.Fatalf("logs: len=%d err=%v", len(events), err)
	}
	old := events[4]
	if old.URI != "/notes?key=example" || old.Detail != "example" || old.UA != "example" ||
		events[3].Detail != "请求体 | ordinary text" {
		t.Fatalf("log details were overwritten: legacy=%+v current=%+v", old, events[3])
	}
	if old.Status != 403 || events[5].Action != "challenge" || events[5].Status != 200 {
		t.Fatalf("log responses were lost: block=%+v challenge=%+v", old, events[5])
	}
}

func TestWafHourlyRetentionAndClear(t *testing.T) {
	t.Setenv("KP_DATA_DIR", t.TempDir())
	legacy := wafLogPath()
	dir := filepath.Dir(legacy)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Hour).Add(15 * time.Minute)
	logPath := func(t time.Time) string {
		return filepath.Join(dir, "waf-"+t.Format("2006010215")+".log")
	}
	recent := logPath(now)
	previous := logPath(now.Add(-24*time.Hour)) + ".old"
	expired := logPath(now.Add(-25 * time.Hour))
	unrelated := filepath.Join(dir, "other.log")
	for _, file := range []string{recent, previous, expired, legacy, unrelated} {
		line, err := json.Marshal(WafLogEntry{Time: time.Now().Format(time.RFC3339), Rule: "custom", URI: filepath.Base(file)})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, append(line, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := PruneWafLogs(now); err != nil {
		t.Fatal(err)
	}
	entries, err := WafLogs(10)
	if err != nil || len(entries) != 3 || entries[0].URI != filepath.Base(recent) ||
		entries[1].URI != filepath.Base(previous) || entries[2].URI != "waf.log" {
		t.Fatalf("unexpected retained logs: %v, %v", entries, err)
	}
	if _, err := os.Stat(expired); !os.IsNotExist(err) {
		t.Fatalf("expected hourly log older than the retained window to be deleted: %v", err)
	}
	if err := ClearWafLogs(); err != nil {
		t.Fatal(err)
	}
	if entries, err := WafLogs(10); err != nil || len(entries) != 0 {
		t.Fatalf("cleared logs still present: %v, %v", entries, err)
	}
	if _, err := os.Stat(unrelated); err != nil {
		t.Fatalf("unrelated log was changed: %v", err)
	}
}

func TestWafScheduledAutoBanPersistsLastRun(t *testing.T) {
	t.Setenv("KP_DATA_DIR", t.TempDir())
	path := wafConfSnippet()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("# installed WAF\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	config := defaultWafConfig()
	config.AutoBanEnable = true
	if err := saveWafConfig(config); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Minute)
	for _, offset := range []time.Duration{0, 30 * time.Second, time.Minute, time.Hour, 24 * time.Hour} {
		if err := RunScheduledWafAutoBan(now.Add(offset)); err != nil {
			t.Fatal(err)
		}
		want := now
		if offset >= time.Minute {
			want = now.Add(offset)
		}
		if got := loadWafConfig().AutoBanLastRun; !got.Equal(want) {
			t.Fatalf("last run after %v: got %v, want %v", offset, got, want)
		}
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

func TestWafUpdatesLegacyBuiltInRules(t *testing.T) {
	t.Setenv("KP_DATA_DIR", t.TempDir())
	legacy := defaultWafConfig()
	const oldBenchmark = `benchmark\s*\(`
	const oldUnion = `union\s+(all\s+)?select`
	const oldAlert = `alert\s*\(`
	legacy.Rules["sql"] = []string{oldBenchmark, oldUnion}
	legacy.Rules["xss"] = []string{oldAlert, `<\s*script`, `</\s*script`}
	legacy.CustomRules = []CustomRule{{Pattern: oldAlert, Label: "custom rule"}}
	if err := saveWafConfig(legacy); err != nil {
		t.Fatal(err)
	}
	updated := loadWafConfig()
	if slices.Contains(updated.Rules["sql"], oldBenchmark) || !slices.Contains(updated.Rules["sql"], wafBenchmarkCall) ||
		slices.Contains(updated.Rules["sql"], oldUnion) || !slices.Contains(updated.Rules["sql"], wafUnionSelect) ||
		!slices.Equal(updated.Rules["xss"], []string{wafScriptTag}) {
		t.Fatal("legacy built-in rules were not updated")
	}
	if !slices.Equal(updated.CustomRules, legacy.CustomRules) {
		t.Fatal("updating built-in rules modified the custom rule")
	}
}

func TestWafLegacySpiderListKeepsWhitelistDisabled(t *testing.T) {
	t.Setenv("KP_DATA_DIR", t.TempDir())
	if err := os.MkdirAll(wafDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wafSettingsPath(), []byte("{\"enabled\":true}"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := loadWafConfig()
	if got.SpiderWhiteEnable || !slices.Equal(got.SpiderWhite, defaultWafConfig().SpiderWhite) {
		t.Fatal("adding the default crawler list changed the whitelist switch")
	}
}

func TestWafBuiltInRuleBoundaries(t *testing.T) {
	for _, test := range []struct {
		group, text string
		want        bool
	}{
		{"sql", "Reference for UNION SELECT", false},
		{"sql", "Select a tutorial from the catalog", false},
		{"sql", "SELECT title, author FROM articles", true},
		{"sql", "SELECT title FROM news UNION ALL SELECT title FROM archive", true},
		{"xss", "<scripture-note>Study notes</scripture-note>", false},
		{"xss", `<script type="text/plain">`, true},
	} {
		matched := false
		for _, pattern := range defaultRules()[test.group] {
			rule, err := regexp.Compile("(?i)" + pattern)
			if err != nil {
				t.Fatal(err)
			}
			matched = matched || rule.MatchString(test.text)
		}
		if matched != test.want {
			t.Errorf("%s rule match for %q: got %v, want %v", test.group, test.text, matched, test.want)
		}
	}
}
