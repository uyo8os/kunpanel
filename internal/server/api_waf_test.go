package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"kunpanel/internal/plugins"
)

func TestWafAutoBanRunAndClear(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("KP_DATA_DIR", dir)
	logs := filepath.Join(dir, "plugins", "waf", "logs")
	if err := os.MkdirAll(logs, 0o755); err != nil {
		t.Fatal(err)
	}
	log, err := os.Create(filepath.Join(logs, "waf.log"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Format("2006-01-02 15:04:05")
	entries := []plugins.WafLogEntry{
		{Time: now, IP: "198.51.100.8", Rule: "custom", Action: "block"},
		{Time: now, IP: "198.51.100.9", Rule: "custom", Action: "monitor"},
		{Time: now, IP: "198.51.100.10", Rule: "rule_error", Action: "block"},
	}
	for _, entry := range entries {
		if err := json.NewEncoder(log).Encode(entry); err != nil {
			log.Close()
			t.Fatal(err)
		}
	}
	if err := log.Close(); err != nil {
		t.Fatal(err)
	}

	s := &Server{}
	res := httptest.NewRecorder()
	s.handleWafAutoBanRun(res, httptest.NewRequest(http.MethodPost, "/api/v1/waf/auto-ban/run", strings.NewReader(`{"threshold":1}`)))
	if res.Code != http.StatusOK {
		t.Fatalf("run returned %d: %s", res.Code, res.Body)
	}
	settings := plugins.GetWafSettings()
	if !settings.AutoBanEnable || settings.AutoBanThreshold != 1 ||
		!slices.Equal(settings.AutoBlackList, []string{"198.51.100.8"}) {
		t.Fatalf("unexpected settings after run: enabled=%v threshold=%d list=%v",
			settings.AutoBanEnable, settings.AutoBanThreshold, settings.AutoBlackList)
	}

	if err := plugins.ClearWafLogs(); err != nil {
		t.Fatal(err)
	}
	added, list, err := plugins.RunWafAutoBan(0)
	if err != nil || len(added) != 0 || !slices.Equal(list, settings.AutoBlackList) {
		t.Fatalf("clearing logs changed existing auto-bans: added=%v list=%v err=%v", added, list, err)
	}

	res = httptest.NewRecorder()
	s.handleWafAutoBanClear(res, httptest.NewRequest(http.MethodPost, "/api/v1/waf/auto-ban/clear", nil))
	if res.Code != http.StatusOK {
		t.Fatalf("clear returned %d: %s", res.Code, res.Body)
	}
	if list := plugins.GetWafSettings().AutoBlackList; len(list) != 0 {
		t.Fatalf("clear left banned IPs: %v", list)
	}
}

func TestWafLogListKeepsLegacyAPIAlongsidePagination(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("KP_DATA_DIR", dir)
	logs := filepath.Join(dir, "plugins", "waf", "logs")
	if err := os.MkdirAll(logs, 0o755); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Add(-time.Minute).Format(time.RFC3339)
	var log strings.Builder
	for _, entry := range []plugins.WafLogEntry{
		{Time: now, Rule: "sql", IP: "192.0.2.1", RequestID: "older"},
		{Time: now, Rule: "sql", IP: "192.0.2.1", RequestID: "newer"},
		{Time: now, Rule: "xss", IP: "192.0.2.2", RequestID: "latest"},
	} {
		if err := json.NewEncoder(&log).Encode(entry); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(logs, "waf.log"), []byte(log.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	request := func(params string) json.RawMessage {
		t.Helper()
		s := &Server{}
		res := httptest.NewRecorder()
		s.handleWafLogs(res, httptest.NewRequest(http.MethodGet, "/api/v1/waf/logs?"+params, nil))
		if res.Code != http.StatusOK {
			t.Fatalf("query returned %d: %s", res.Code, res.Body)
		}
		var result struct {
			Data json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result.Data
	}
	var legacy []plugins.WafLogEntry
	if err := json.Unmarshal(request("n=1"), &legacy); err != nil || len(legacy) != 1 || legacy[0].RequestID != "latest" {
		t.Fatalf("legacy list: %v, %v", legacy, err)
	}
	var page plugins.WafLogPage
	if err := json.Unmarshal(request("page=2&page_size=1&ip=192.0.2.1&rule=sql"), &page); err != nil ||
		page.Total != 2 || page.Page != 2 || len(page.Items) != 1 || page.Items[0].RequestID != "older" {
		t.Fatalf("filtered page: %+v, %v", page, err)
	}
}
