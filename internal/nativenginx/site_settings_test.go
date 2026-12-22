package nativenginx

import (
	"regexp"
	"strings"
	"testing"
)

func TestSiteProtectionPreservesConfigurationAndACME(t *testing.T) {
	const active = `# existing configuration
server {
    listen 443 ssl;
    include /etc/nginx/custom.conf;
    location ^~ /.well-known/acme-challenge/ { root /srv/app; }
    location /images/ { alias /srv/assets/; }
}
server { listen 81; server_name sub.example.test; }
`
	updated, err := ProtectSiteFiles(active)
	if err != nil || strings.Count(updated, SiteFileProtection()) != 2 || !strings.Contains(updated, "    include /etc/nginx/custom.conf;") || !strings.Contains(updated, "location ^~ /.well-known/acme-challenge/") {
		t.Fatalf("unexpected protected configuration: %v\n%s", err, updated)
	}
	repeated, err := ProtectSiteFiles(updated)
	if err != nil || repeated != updated {
		t.Fatalf("second application changed the configuration: %v\n%s", err, repeated)
	}
	for path, want := range map[string]string{
		"/.env": "404", "/app/.env.local": "404", "/app/.git/HEAD": "404", "/dump.sql.gz": "404", "/.user.ini": "404",
		"/config/application-test.yaml": "404", "/runtime/logs": "404", "/README.md": "404",
		"/.well-known/acme-challenge/bundle.tar.gz": "403", "/.well-known/upload.php": "403",
		"/.well-known/acme-challenge/example_token-81": "", "/index.php": "", "/download/app.zip": "", "/assets/cover.jpg": "",
	} {
		got := ""
		for _, rule := range siteProtectionRules {
			if regexp.MustCompile("(?i)" + rule.pattern).MatchString(path) {
				got = rule.status
				break
			}
		}
		if got != want {
			t.Errorf("%s matched %q, want %q", path, got, want)
		}
	}
}

func TestApplySiteSettingsUpdatesDomainsPortsAndPHP(t *testing.T) {
	const generated = `server {
    listen 82;
    listen 443 ssl;
    server_name example.test www.example.test;
    access_log /logs/example.access.log;
    error_log /logs/example.error.log;
    location ~ \.php$ { fastcgi_pass "unix:/run/php/8.4.sock"; }
}
server {
    listen 82;
    server_name sub.example.test;
    location ~ \.php$ { fastcgi_pass "unix:/run/php/8.4.sock"; }
}
`
	updated := strings.ReplaceAll(generated, "listen 82;", "listen 81;")
	updated = strings.Replace(updated, "listen 81;", "listen 81;\n    listen 8081;", 1)
	updated = strings.Replace(updated, "example.test www.example.test", "example.net www.example.net", 1)
	updated = strings.ReplaceAll(updated, "/logs/example.", "/logs/example-net.")
	updated = strings.ReplaceAll(updated, "8.4.sock", "8.5.sock")
	active := strings.Replace(generated, "server_name example.test www.example.test;", "server_name www.example.test example.test; # keep this", 1)
	active = strings.Replace(active, "    access_log /logs/example.access.log;", "    access_log /logs/example.access.log custom_fmt;\n    location /custom/ { alias /data/custom/; }", 1)
	active = strings.Replace(active, "/logs/example.error.log", "/logs/custom.error.log", 1)
	got, err := ApplySiteSettings(active, generated, updated)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"listen 81;", "listen 443 ssl;", "server_name example.net www.example.net; # keep this", "alias /data/custom/;", "/logs/example-net.access.log custom_fmt", "/logs/custom.error.log", `fastcgi_pass "unix:/run/php/8.5.sock";`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in:\n%s", want, got)
		}
	}
	if strings.Count(got, "listen 81;") != 2 || strings.Count(got, "8.5.sock") != 2 {
		t.Fatalf("subdomain was not updated:\n%s", got)
	}
	if !strings.Contains(got, "listen 81;\n    listen 8081;") {
		t.Fatalf("missing additional HTTP listener:\n%s", got)
	}
	withoutExtra, err := ApplySiteSettings(got, updated, strings.Replace(updated, "    listen 8081;\n", "", 1))
	if err != nil || strings.Contains(withoutExtra, "listen 8081;") || !strings.Contains(withoutExtra, "alias /data/custom/;") {
		t.Fatalf("could not remove the additional listener while preserving custom settings: %v\n%s", err, withoutExtra)
	}
	conflict := strings.Replace(active, "8.4.sock", "handwritten.sock", 1)
	if _, err := ApplySiteSettings(conflict, generated, updated); err == nil || !strings.Contains(err.Error(), "fastcgi_pass") {
		t.Fatalf("expected a PHP binding conflict, got %v", err)
	}
}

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

func TestSiteSettingsManagedSubdomainAfterWAFChange(t *testing.T) {
	const main = "server { listen 80; server_name example.test; }\n"
	const sub = "server {\n    listen 80;\n    server_name sub.example.test;\n    root /srv/sub;\n}\n"
	const hook = "    set $kunpanel_site_waf 0;\n    access_by_lua_file /usr/local/kunwaf/waf.lua;\n"
	const custom = "    set_real_ip_from 188.68.52.230;\n"
	live := strings.Replace(main, "listen", custom+"listen", 1)
	withWAF := strings.Replace(sub, "    root", hook+"    root", 1)
	got, err := ApplySiteSettings(live+sub, main+sub, main+withWAF)
	if err != nil || !strings.Contains(got, "access_by_lua_file") {
		t.Fatalf("enable WAF: %v\n%s", err, got)
	}
	if _, err := ApplySiteSettings(strings.Replace(got, "/srv/sub", "/srv/custom", 1), main+withWAF, main); err == nil {
		t.Fatal("removed a subdomain containing manual changes")
	}
	clean, err := ApplySiteSettings(got, main+withWAF, main)
	if err != nil || !strings.Contains(clean, custom) || strings.Contains(clean, "sub.example.test") {
		t.Fatalf("removing managed subdomain after WAF update: %v\n%s", err, clean)
	}
}

func TestSiteSettingsNeverPatchRedirectAsMainServer(t *testing.T) {
	const main = "server { listen 443 ssl; server_name a.test; root /srv/site; }\n"
	const redirect = "server { listen 80; server_name a.test; return 301 https://$host$request_uri; }\n"
	next := strings.Replace(main, "root", "access_by_lua_file /waf.lua; root", 1)
	if _, err := ApplySiteSettings(redirect, main+redirect, next+redirect); err == nil {
		t.Fatal("patched the redirect instead of reporting the missing HTTPS vhost")
	}
}

func TestApplySiteWAFRestoresMissingHookAndPreservesExtraDirectives(t *testing.T) {
	const hook = "access_by_lua_file /usr/local/kunwaf/waf.lua;"
	const manual = "add_header X-Custom keep; # keep comment\n"
	before := "server { server_name a.test alias.test; " + hook + " }\n" +
		"server { server_name sub.a.test; " + hook + " }"
	state := "set " + SiteWAFVariable + " 0;"
	after := strings.ReplaceAll(before, hook, state+" "+hook)
	live := strings.Replace(before, hook, manual, 1)
	applied, err := ApplySiteSettings(live, before, after)
	if err != nil || strings.Count(applied, state) != 2 || strings.Count(applied, hook) != 2 || !strings.Contains(applied, manual) {
		t.Fatalf("failed to apply WAF to both vhosts: %v\n%s", err, applied)
	}
	enabled := strings.ReplaceAll(after, " 0;", " 1;")
	applied, err = ApplySiteSettings(applied, after, enabled)
	if err != nil || strings.Contains(applied, state) || strings.Count(applied, "set "+SiteWAFVariable+" 1;") != 2 {
		t.Fatalf("failed to enable both vhosts: %v\n%s", err, applied)
	}
	withSiteID := strings.ReplaceAll(enabled, " 1;", ` "1:site_a:";`)
	reset, err := ApplySiteSettings(applied, withSiteID, after)
	if err != nil || strings.Count(reset, state) != 2 || !strings.Contains(reset, manual) {
		t.Fatalf("failed to update legacy enabled vhosts: %v\n%s", err, reset)
	}
	conflict := strings.Replace(before, hook, "access_by_lua_file /custom/handler.lua;", 1)
	if _, err := ApplySiteSettings(conflict, before, after); err == nil {
		t.Fatal("expected the custom Lua handler to be preserved and reported as a conflict")
	}
}
