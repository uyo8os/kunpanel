//go:build linux

package websites

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kunpanel/internal/nativenginx"
)

func TestHandwrittenProxySurvivesSiteOperations(t *testing.T) {
	t.Setenv("KP_DATA_DIR", t.TempDir())
	InvalidateNginxCache()
	t.Cleanup(InvalidateNginxCache)
	write := func(path, content string, mode os.FileMode) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	a := Site{ID: "site_a", Domain: "a.test", Type: "proxy", Enabled: true, Port: 80, Root: filepath.Join(rootsDir(), "a"), ProxyTo: "http://127.0.0.1:8080"}
	b := Site{ID: "site_b", Domain: "b.test", Type: "proxy", Enabled: true, Port: 80, Root: filepath.Join(rootsDir(), "b"), ProxyTo: "http://127.0.0.1:8081"}
	data, err := json.Marshal([]Site{a, b})
	must(err)
	write(storeFile(), string(data), 0o600)
	write(nativenginx.ConfigPath(), "# original main config\n", 0o644)
	write(nativenginx.Binary(), `#!/bin/sh
if [ "$REJECT_CONFIG" = "1" ]; then echo 'fixture rejected configuration'; exit 1; fi
if [ "$4" = "-T" ] || [ "$5" = "-T" ]; then
  printf '# configuration file %s/websites/conf.d/kunwaf.conf:\n' "$KP_DATA_DIR"
fi
exit 0
`, 0o755)
	write(certMetaPath("cert_a"), `{"id":"cert_a","name":"test"}`, 0o600)
	must(writeConf(&a))
	must(writeConf(&b))
	const realIP = "    set_real_ip_from 188.68.52.230;\n    real_ip_header X-Real-IP;\n    real_ip_recursive off;\n"
	const customProxy = `    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $remote_addr;
        proxy_set_header X-Forwarded-Proto $http_x_forwarded_proto;
        proxy_read_timeout 90s;
    }
`
	conf, err := GetSiteConf(a.ID)
	must(err)
	start := strings.Index(conf, "    location / {")
	if start < 0 {
		t.Fatal("generated root location missing")
	}
	end := strings.Index(conf[start:], "\n    }\n")
	if end < 0 {
		t.Fatal("generated root location not closed")
	}
	original := conf
	conf = conf[:start] + realIP + customProxy + conf[start+end+7:]
	revision, err := SaveSiteConf(a.ID, conf, SiteConfRevision(original))
	must(err)
	if revision != SiteConfRevision(conf) {
		t.Fatal("save returned the wrong revision")
	}
	for _, stale := range []string{"", SiteConfRevision(original)} {
		if _, err := SaveSiteConf(a.ID, original, stale); !errors.Is(err, ErrSiteConfChanged) {
			t.Fatalf("stale save was not rejected: %v", err)
		}
	}
	current := func() string {
		t.Helper()
		got, err := GetSiteConf(a.ID)
		must(err)
		for _, want := range []string{realIP, customProxy} {
			if !strings.Contains(got, want) {
				t.Fatalf("handwritten configuration lost:\n%s", got)
			}
		}
		return got
	}
	must(UpdateSiteDetails(b.ID, b.ProxyTo, "other site", 8082, "", ""))
	if got := current(); got != conf {
		t.Fatal("changing another website modified the custom config")
	}
	must(SetSiteSSL(a.ID, "cert_a", true))
	if _, err := SaveSiteConf(a.ID, conf, revision); !errors.Is(err, ErrSiteConfChanged) {
		t.Fatalf("editor opened before SSL changes overwrote the new configuration: %v", err)
	}
	for _, want := range []string{"listen 443 ssl;", "ssl_certificate ", "return 301 https://$host$request_uri;"} {
		if !strings.Contains(current(), want) {
			t.Fatalf("HTTPS setting missing %q", want)
		}
	}
	must(SetSiteExtras(a.ID, true, true, nil, true, 128, false, true))
	for _, want := range []string{"http2;", "Strict-Transport-Security", "limit_rate 128k;", "Cache-Control", "X-Frame-Options"} {
		if !strings.Contains(current(), want) {
			t.Fatalf("site extra missing %q", want)
		}
	}
	must(SetSiteAuth(a.ID, true, "tester", "fixture-password"))
	must(SetSiteHotlink(a.ID, true, "example.test"))
	if got := current(); !strings.Contains(got, "auth_basic_user_file") || !strings.Contains(got, "valid_referers") {
		t.Fatal("protection directives missing")
	}
	must(SetSiteAuth(a.ID, false, "", ""))
	must(SetSiteHotlink(a.ID, false, ""))
	must(SetRewrite(a.ID, "location /health { return 200; }"))
	if !strings.Contains(current(), "location /health { return 200; }") {
		t.Fatal("rewrite not applied")
	}
	const orderedRules = "# keep these regular expressions ordered\nlocation ~ ^/health/ { return 200; }\nlocation ~ ^/ { return 404; }"
	must(SetRewrite(a.ID, orderedRules))
	if !strings.Contains(current(), orderedRules) {
		t.Fatal("rewrite order or comments changed")
	}
	must(SetRewrite(a.ID, ""))
	if strings.Contains(current(), "location /health") {
		t.Fatal("rewrite not removed")
	}
	must(SetSiteSubs(a.ID, []SiteSub{{SubDomain: "sub.a.test", Dir: ""}, {SubDomain: "another.a.test", Dir: ""}}))
	if !strings.Contains(current(), "server_name another.a.test;") {
		t.Fatal("subdomain not added")
	}
	must(SetSiteSubs(a.ID, nil))
	if strings.Contains(current(), "server_name another.a.test;") {
		t.Fatal("subdomain not removed")
	}
	must(SetSiteSSL(a.ID, "", false))
	if strings.Contains(current(), "return 301 https://$host$request_uri;") {
		t.Fatal("redirect not removed")
	}
	const wafMain = `# KunPanel native WAF
load_module waf/ndk_http_module.so;
load_module waf/ngx_http_lua_module.so;
load_module waf/ngx_http_headers_more_filter_module.so;
# End KunPanel native WAF
`
	must(ApplyNativeWAF(wafMain, []byte(NativeWAFSnippetMarker)))
	if !strings.Contains(current(), "access_by_lua_file") {
		t.Fatal("WAF hook not installed")
	}
	must(ApplyNativeWAF("# original main config\n", nil))
	if strings.Contains(current(), "access_by_lua_file") {
		t.Fatal("WAF hook not removed")
	}
	must(EnsureSiteReportLogs())
	must(EnsureNativeSiteProtection())
	must(RefreshSiteConf(a.ID))
	saved := current()
	must(Toggle(a.ID, false))
	if _, err := os.Stat(siteConfigPath(a)); !os.IsNotExist(err) {
		t.Fatalf("disabled site still included by Nginx: %v", err)
	}
	// Even a refresh or another setting change while disabled must preserve it.
	must(RefreshSiteConf(a.ID))
	must(Toggle(a.ID, true))
	if current() != saved {
		t.Fatal("stop/start replaced the site's configuration")
	}
	t.Setenv("REJECT_CONFIG", "1")
	if _, err := SaveSiteConf(a.ID, original, SiteConfRevision(saved)); err == nil || errors.Is(err, ErrSiteConfChanged) {
		t.Fatalf("expected rejection during reload: %v", err)
	}
	if current() != saved {
		t.Fatal("editor save failed to roll back")
	}
	if err := SetSiteExtras(a.ID, false, false, nil, false, 0, true, false); err == nil {
		t.Fatal("expected failed Nginx configuration check")
	}
	if current() != saved {
		t.Fatal("failed reload did not restore the exact handwritten file")
	}
}
