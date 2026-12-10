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

	res = httptest.NewRecorder()
	s.handleWafAutoBanClear(res, httptest.NewRequest(http.MethodPost, "/api/v1/waf/auto-ban/clear", nil))
	if res.Code != http.StatusOK {
		t.Fatalf("clear returned %d: %s", res.Code, res.Body)
	}
	if list := plugins.GetWafSettings().AutoBlackList; len(list) != 0 {
		t.Fatalf("clear left banned IPs: %v", list)
	}
}
