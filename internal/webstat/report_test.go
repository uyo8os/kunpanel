package webstat

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSiteReportReadsSelectedSitesAndArchives(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "kp~site_a.access.log")
	b := filepath.Join(dir, "kp~site_b.access.log")
	archive := filepath.Join(dir, "archive")
	if err := os.Mkdir(archive, 0o755); err != nil {
		t.Fatal(err)
	}
	line := func(stamp, target string, status int, ip string) string {
		return fmt.Sprintf("%s - - [%s] \"GET %s HTTP/1.1\" %d 64 \"https://news.example.test/story\" \"Mozilla/5.0 (Windows) Chrome/130.0\"\n",
			ip, stamp, target, status)
	}
	old := line("09/Dec/2026:23:30:01 +0800", "/archive?q=1", 404, "192.0.2.10")
	writeReportArchive(t, filepath.Join(archive, "nginx_20261210_010000.tar.gz"), "staging/"+filepath.Base(a)+".20261210_010000", old)
	const stamp = "10/Dec/2026:09:30:00 +0800"
	write := func(path, data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var log strings.Builder
	for i := 0; i < 101; i++ {
		log.WriteString(line(stamp, fmt.Sprintf("/news?id=%d", i), 200, "192.0.2.10"))
	}
	write(a, log.String())
	write(b, line(stamp, "/other", 500, "2001:db8::2")+line("11/Dec/2026:00:00:00 +0800", "/outside", 200, "192.0.2.11"))
	loc := time.FixedZone("test", 8*3600)
	window := ReportWindow{
		Start: time.Date(2026, 12, 9, 0, 0, 0, 0, loc), End: time.Date(2026, 12, 11, 0, 0, 0, 0, loc),
	}
	feeds := []ReportFeed{{SiteID: "site_a", Path: a}, {SiteID: "site_b", Path: b}}
	report, err := BuildSiteReport(context.Background(), archive, window, feeds, func(string) string { return "测试地区" })
	if err != nil {
		t.Fatal(err)
	}
	if report.Total.Requests != 103 || report.Total.UniqueIPs != 2 || report.Total.Errors4xx != 1 || report.Total.Errors5xx != 1 ||
		report.Total.Bytes != 103*64 || len(report.Sites) != 2 {
		t.Fatalf("unexpected totals: %+v, sites %+v", report.Total, report.Sites)
	}
	if report.URIs[0].Key != "/news" || report.URIs[0].Count != 101 || report.Browsers[0].Key != "Chrome" ||
		report.Regions[0].Count != 103 || report.Referers[0].Key != "news.example.test" {
		t.Fatal("URI, client, region or referrer ranking was incorrect")
	}
	if len(report.Trend) != 48 || report.Trend[33].Requests != 102 {
		t.Fatal("hourly trend did not aggregate by hour")
	}
	page, err := BuildReportLogPage(context.Background(), archive, window, feeds[:1], ReportLogQuery{Kind: "access"})
	if err != nil || len(page.Items) != 100 || page.Total != 102 || page.Next == "" || page.Items[0].URI != "/news?id=100" {
		t.Fatalf("unexpected first page: size=%d total=%d err=%v", len(page.Items), page.Total, err)
	}
	page, err = BuildReportLogPage(context.Background(), archive, window, feeds[:1], ReportLogQuery{Kind: "access", Before: page.Next})
	if err != nil || len(page.Items) != 2 || page.Items[1].Status != 404 || page.Next != "" {
		t.Fatalf("unexpected cursor page: %+v, %v", page, err)
	}
	page, err = BuildReportLogPage(context.Background(), archive, window, feeds, ReportLogQuery{Kind: "access", Status: "5xx", Search: "2001:DB8"})
	if err != nil || len(page.Items) != 1 || page.Items[0].SiteID != "site_b" {
		t.Fatalf("status or IP filter leaked another site: %+v, %v", page, err)
	}
	errFile := filepath.Join(dir, "kp~site_a.error.log")
	write(errFile, "2026/12/10 09:31:00 [error] 7#7: upstream unavailable\n")
	page, err = BuildReportLogPage(context.Background(), archive, window, []ReportFeed{{SiteID: "site_a", Path: errFile}}, ReportLogQuery{Kind: "error", Search: "upstream"})
	if err != nil || len(page.Items) != 1 || page.Items[0].Level != "error" {
		t.Fatalf("error log query: %+v, %v", page, err)
	}
}

func writeReportArchive(t *testing.T, path, name, lines string) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(file)
	writer := tar.NewWriter(gz)
	if err := writer.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(lines))}); err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write([]byte(lines)); err != nil {
		t.Fatal(err)
	}
	for _, closer := range []interface{ Close() error }{writer, gz, file} {
		if err := closer.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
