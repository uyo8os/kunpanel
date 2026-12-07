package nativenginx

import (
	"strings"
	"testing"
)

func TestApplySiteSettingsPreservesHandwrittenConfig(t *testing.T) {
	const before = `server {
    listen 443 ssl;
    server_name example.test www.example.test;
    ssl_certificate example.pem;
    root /srv/project;
    index index.html index.htm;
    location ^~ /.well-known/acme-challenge/ { root /srv/project; }
}
server {
    listen 80;
    server_name example.test www.example.test;
    location ^~ /.well-known/acme-challenge/ { root /srv/project; }
    return 301 https://$host$request_uri;
}
`
	after := strings.Replace(before, "    root /srv/project;", `    root "/srv/project/public assets";`, 1)
	after = strings.Replace(after, "index index.html index.htm;", "index default.html index.php index.html;", 1)
	active := strings.Replace(before, "listen 80;", "listen 81; # handwritten", 1)
	active = strings.Replace(active, "index index.html index.htm;", "index index.html # first choice\n          index.htm;", 1)
	active = strings.Replace(active, "server_name example.test www.example.test;", "server_name www.example.test example.test;", 1)
	active = strings.Replace(active, "    ssl_certificate example.pem;", "    ssl_certificate example.pem;\n    location /images/ { root /var/cache; }", 1)
	want := strings.Replace(active, "    root /srv/project;", `    root "/srv/project/public assets";`, 1)
	want = strings.Replace(want, "index index.html # first choice\n          index.htm;", "index default.html # first choice\n          index.php index.html;", 1)
	got, err := ApplySiteSettings(active, before, after)
	if err != nil || got != want {
		t.Fatalf("got error %v and configuration:\n%s\nwant:\n%s", err, got, want)
	}
	conflicting := strings.Replace(active, "    root /srv/project;", "    root /custom;", 1)
	if _, err := ApplySiteSettings(conflicting, before, after); err == nil {
		t.Fatal("replaced a handwritten root without reporting a conflict")
	}
}

func TestSiteLogFileUsesCurrentVhost(t *testing.T) {
	const conf = `server { server_name other.test; access_log /var/log/nginx/other.log; }
server {
    server_name alias.test example.test;
    access_log off;
    error_log "/var/log/nginx/example errors.log" warn;
    location /health { error_log /var/log/nginx/health.log; }
}`
	path, found, err := SiteLogFile(conf, "example.test alias.test", "access")
	if err != nil || !found || path != "" {
		t.Fatalf("disabled access log: path=%q found=%t err=%v", path, found, err)
	}
	path, found, err = SiteLogFile(conf, "example.test alias.test", "error")
	if err != nil || !found || path != "/var/log/nginx/example errors.log" {
		t.Fatalf("error log: path=%q found=%t err=%v", path, found, err)
	}
}
