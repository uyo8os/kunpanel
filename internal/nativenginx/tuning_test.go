package nativenginx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTunePerformancePreservesScopeAndFormatting(t *testing.T) {
	main := `# worker_processes 100;
worker_processes auto; # keep
events { worker_connections 1024; }
http { keepalive_timeout 65 # timeout
    30;
    server { client_max_body_size 50m; location / { return 200 "a;}{ #"; } }
    map ${host} $target { default localhost; }
}
`
	want := `# worker_processes 100;
worker_processes 4; # keep
events { worker_connections 2048; }
http {
    client_max_body_size 80m;
 keepalive_timeout 90 # timeout
    40;
    server { client_max_body_size 50m; location / { return 200 "a;}{ #"; } }
    map ${host} $target { default localhost; }
}
`
	got, _, err := TunePerformance(main, "", map[string]string{
		"worker_processes": "4", "worker_connections": "2048",
		"keepalive_timeout": "90 40", "client_max_body_size": "80m",
	})
	if err != nil || got != want {
		t.Fatalf("configuration = %q, error = %v", got, err)
	}
	if _, _, err := TunePerformance(main, "", map[string]string{"worker_processes": "4; include other.conf"}); err == nil {
		t.Fatal("invalid setting accepted")
	}
}

func TestTuneExistingGzipFragment(t *testing.T) {
	dir := t.TempDir()
	main := "events {}\nhttp { include \"" + filepath.ToSlash(dir) + "/*.conf\"; }\n"
	legacy := "gzip on;\ngzip_comp_level 5;\ngzip_min_length 1k;\ngzip_vary on;\n"
	fields, err := Performance(main, legacy)
	if err != nil || fields[3].Value != "on" || fields[5].Value != "5" {
		t.Fatalf("fields = %+v, error = %v", fields, err)
	}
	got, gzip, err := TunePerformance(main, legacy, map[string]string{"gzip": "off", "gzip_min_length": "2k"})
	if err != nil || got != main || gzip != "gzip off;\ngzip_comp_level 5;\ngzip_min_length 2k;\ngzip_vary on;\n" {
		t.Fatalf("main = %q, gzip = %q, error = %v", got, gzip, err)
	}
	path := filepath.Join(dir, "kungzip.conf")
	site := filepath.Join(dir, "site.conf")
	for _, file := range []string{path, site} {
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	candidate := filepath.Join(dir, ".gzip-candidate")
	isolated, err := WithCandidateInclude(main, path, candidate)
	if err != nil || strings.Contains(isolated, "/*.conf") || !strings.Contains(isolated, "include "+quotedPath(t, candidate)) || !strings.Contains(isolated, "include "+quotedPath(t, site)) {
		t.Fatalf("candidate = %q, error = %v", isolated, err)
	}
}

func quotedPath(t *testing.T, path string) string {
	t.Helper()
	q, err := nginxQuote(path)
	if err != nil {
		t.Fatal(err)
	}
	return q
}

func TestParseLoad(t *testing.T) {
	stats, err := parseLoad("Active connections: 9 \nserver accepts handled requests\n 130 129 240 \nReading: 1 Writing: 2 Waiting: 6 \n")
	if err != nil || stats != (LoadStats{Active: 9, Accepted: 130, Handled: 129, Requests: 240, Reading: 1, Writing: 2, Waiting: 6}) {
		t.Fatalf("stats = %+v, error = %v", stats, err)
	}
	if _, err := parseLoad("unknown content"); err == nil {
		t.Fatal("accepted invalid load stats")
	}
}
