package plugins

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"kunpanel/internal/websites"
)

func TestWafLogQueryPagesScanRetainedFiles(t *testing.T) {
	t.Setenv("KP_DATA_DIR", t.TempDir())
	dir := filepath.Dir(wafLogPath())
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 10, 12, 30, 5, 0, time.UTC)
	current := filepath.Join(dir, "waf-"+now.Format("2006010215")+".log")
	entries := make([]WafLogEntry, 5200)
	for i := range entries {
		entries[i] = WafLogEntry{
			Time: now.Add(-time.Second).Format(time.RFC3339), Rule: "sql", Label: "SQL",
			SiteID: "site_b", Host: "shared.test", IP: "192.0.2.11", RequestID: strconv.Itoa(i),
		}
	}
	appendWafLogTestEntries(t, current, entries...)
	longDetail := strings.Repeat("x", 75<<10)
	appendWafLogTestEntries(t, current+".old", WafLogEntry{
		Time: now.Add(-time.Minute).Format(time.RFC3339), Rule: "xss", Label: "XSS",
		SiteID: "site_a", Host: "shared.test", IP: "2001:db8::1", RequestID: "rotated", Detail: longDetail,
	})
	cutoff := now.Add(-24 * time.Hour)
	appendWafLogTestEntries(t, filepath.Join(dir, "waf-"+cutoff.Format("2006010215")+".log"),
		WafLogEntry{Time: cutoff.Add(-time.Second).Format(time.RFC3339), Rule: "expired"},
		WafLogEntry{Time: cutoff.Format(time.RFC3339), Rule: "xss", Host: "m.demo.test", IP: "2001:db8::2", RequestID: "subdomain"},
	)
	appendWafLogTestEntries(t, wafLogPath(), WafLogEntry{
		Time: cutoff.In(time.Local).Format("2006-01-02 15:04:05"), Rule: "sql", Host: "shared.test", RequestID: "ambiguous",
	})

	withSite := matchLegacyWafSite("site_a", []websites.Site{
		{ID: "site_a", Domain: "demo.test shared.test *.a.demo.test", Subs: []websites.SiteSub{{SubDomain: "m.demo.test"}}},
		{ID: "site_b", Domain: "shared.test", Port: 1002},
	})
	read := func(query WafLogQuery) WafLogPage {
		t.Helper()
		p, err := queryWafLogs(context.Background(), query, now, withSite)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	first := read(WafLogQuery{})
	if first.PageSize != 100 || len(first.Items) != 100 || first.Total != 5203 ||
		first.Items[0].RequestID != "5199" || first.Items[99].RequestID != "5100" {
		t.Fatalf("wrong first page: page size %d, items %d, total %d", first.PageSize, len(first.Items), first.Total)
	}
	if !slices.ContainsFunc(first.Types, func(typ WafLogType) bool { return typ.Rule == "xss" && typ.Label == "XSS" }) {
		t.Fatalf("types omitted a rule from older files: %v", first.Types)
	}
	last := read(WafLogQuery{Page: 53})
	if len(last.Items) != 3 || last.Items[0].RequestID != "rotated" || last.Items[0].Detail != longDetail ||
		last.Items[1].RequestID != "subdomain" || last.Items[2].RequestID != "ambiguous" {
		t.Fatalf("unexpected items on page 53: %d", len(last.Items))
	}
	filtered := read(WafLogQuery{Page: 2, PageSize: 1, SiteID: "site_a", Rule: "xss", IP: "DB8::"})
	if filtered.Total != 2 || len(filtered.Items) != 1 || filtered.Items[0].RequestID != "subdomain" {
		t.Fatalf("site, rule and IP filters must precede pagination: %+v", filtered)
	}
	if withSite("shared.test") || !withSite("child.a.demo.test") || !withSite("M.DEMO.TEST.") {
		t.Fatal("historic host names were assigned incorrectly")
	}

	appendWafLogTestEntries(t, current, WafLogEntry{
		Time: now.Format(time.RFC3339), Rule: "sql", RequestID: "arrived-during-pagination",
	})
	second := read(WafLogQuery{Page: 2, Before: first.Before})
	if second.Total != first.Total || len(second.Items) != 100 || second.Items[0].RequestID != "5099" {
		t.Fatal("appending a log record moved an existing page")
	}
}

func appendWafLogTestEntries(t *testing.T, path string, entries ...WafLogEntry) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	for _, entry := range entries {
		if err := enc.Encode(entry); err != nil {
			t.Fatal(err)
		}
	}
}
