package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"kunpanel/internal/nativenginx"
	"kunpanel/internal/websites"
	"kunpanel/internal/webstat"
)

func TestWebsiteReportScopesSharedDomainsBySiteID(t *testing.T) {
	data := t.TempDir()
	t.Setenv("KP_DATA_DIR", data)
	websites.InvalidateNginxCache()
	t.Cleanup(websites.InvalidateNginxCache)
	write := func(path, contents string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(nativenginx.Binary(), "fixture")
	siteDir := filepath.Join(data, "websites")
	write(filepath.Join(siteDir, "sites.json"), `[
		{"id":"site_a","domain":"example.test","alias":"网站 A","port":1002,"enabled":true},
		{"id":"site_b","domain":"example.test","alias":"网站 B","port":80,"enabled":true}
	]`)
	stamp := time.Now().Format("02/Jan/2006:15:04:05 -0700")
	line := fmt.Sprintf("192.0.2.6 - - [%s] \"GET /index HTTP/1.1\" 200 64 \"-\" \"Chrome/133.0\"\n", stamp)
	dir := filepath.Join(siteDir, "logs")
	write(filepath.Join(dir, "kp~site_a.access.log"), strings.Repeat(line, 3))
	write(filepath.Join(dir, "kp~site_b.access.log"), strings.Repeat(line, 7))
	write(filepath.Join(dir, "example.test.access.log"), strings.Repeat(line, 40))
	request := func(handler http.HandlerFunc, url string, dst any) {
		t.Helper()
		recorder := httptest.NewRecorder()
		handler(recorder, httptest.NewRequest(http.MethodGet, url, nil))
		var response struct {
			Data json.RawMessage `json:"data"`
		}
		if recorder.Code != http.StatusOK {
			t.Fatalf("status=%d: %s", recorder.Code, recorder.Body.String())
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(response.Data, dst); err != nil {
			t.Fatal(err)
		}
	}
	s := &Server{}
	var summary struct {
		Report webstat.SiteReport `json:"report"`
		Shared bool               `json:"shared_history"`
	}
	request(s.handleWebsiteReport, "/api/v1/websites/report?site_id=site_a", &summary)
	if summary.Report.Total.Requests != 3 || !summary.Shared {
		t.Fatalf("selected site's total or historic overlap warning: %v, %v", summary.Report.Total, summary.Shared)
	}
	request(s.handleWebsiteReport, "/api/v1/websites/report", &summary)
	if summary.Report.Total.Requests != 10 || summary.Report.Total.UniqueIPs != 1 {
		t.Fatalf("aggregate included ambiguous history or duplicated unique IPs: %+v", summary.Report.Total)
	}
	var logs webstat.ReportLogPage
	request(s.handleWebsiteReportLogs, "/api/v1/websites/report/logs?kind=access&site_id=site_b", &logs)
	if logs.Total != 7 || len(logs.Items) != 7 || logs.Items[0].SiteID != "site_b" {
		t.Fatalf("log API mixed sites: total %d, rows %d", logs.Total, len(logs.Items))
	}
}
