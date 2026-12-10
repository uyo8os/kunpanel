package nativenginx

import (
	"strings"
	"testing"
)

func TestReportLogMigrationKeepsCustomDirectives(t *testing.T) {
	old := `server {
    listen 1002;
    server_name example.test;
    access_log /logs/example.test.access.log custom_fmt;
    error_log /logs/example.test.error.log warn;
    location /health { access_log off; }
}
server {
    listen 1002;
    server_name m.example.test;
    access_log /logs/example.test.m.access.log;
}
server {
    listen 80;
    server_name extra.example.test;
    error_log /custom/errors.log;
}`
	paths := map[string]string{
		"/logs/example.test.access.log":   "/logs/kp~site_a.access.log",
		"/logs/example.test.error.log":    "/logs/kp~site_a.error.log",
		"/logs/example.test.m.access.log": "/logs/kp~site_a.m.example.test.access.log",
	}
	sub := map[string]string{"m.example.test": "/logs/kp~site_a.m.example.test.error.log"}
	got, err := UpdateReportLogPaths(old, paths, sub)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`access_log "/logs/kp~site_a.access.log" custom_fmt;`,
		`error_log "/logs/kp~site_a.error.log" warn;`,
		`error_log "/logs/kp~site_a.m.example.test.error.log";`,
		"access_log off", "/custom/errors.log",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in:\n%s", want, got)
		}
	}
	again, err := UpdateReportLogPaths(got, paths, sub)
	if err != nil || again != got {
		t.Fatalf("migration was not idempotent: %v", err)
	}
}
