package websites

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"kunpanel/internal/nativenginx"
)

func TestNativeWAFConfigFailureRestoresOriginalFiles(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("KP_DATA_DIR", dir)
	InvalidateNginxCache()
	t.Cleanup(InvalidateNginxCache)
	write := func(path, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(nativenginx.Binary(), "invalid executable")
	write(nativenginx.ConfigPath(), "# original nginx config\n")
	write(storeFile(), `[{"id":"site_fixture","enabled":false}]`)
	siteConf := filepath.Join(confDir(), "site_fixture.conf")
	write(siteConf, "# original site config\n")

	if err := ApplyNativeWAF("# new nginx config\n", []byte(NativeWAFSnippetMarker)); err == nil {
		t.Fatal("invalid gateway executable passed configuration verification")
	}
	for path, original := range map[string]string{nativenginx.ConfigPath(): "# original nginx config", siteConf: "# original site config"} {
		got, err := os.ReadFile(path)
		if err != nil || strings.TrimSpace(string(got)) != original {
			t.Fatalf("configuration %s was not restored: %v", path, err)
		}
	}
	if _, err := os.Stat(filepath.Join(confDir(), "kunwaf.conf")); !os.IsNotExist(err) {
		t.Fatalf("failed activation left a WAF snippet: %v", err)
	}
}

func TestSiteWAFPersistsAndRollsBack(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("uses a Linux Nginx fixture")
	}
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
	write(storeFile(), `[{"id":"site_a","domain":"a.test alias.test","type":"static","root":"/srv/a","port":80,"enabled":true,
		"subs":[{"sub_domain":"sub.a.test","dir":"sub"}]},
		{"id":"site_b","domain":"a.test","type":"static","root":"/srv/b","port":81,"enabled":true}]`, 0o600)
	write(nativenginx.ConfigPath(), `# KunPanel native WAF
load_module waf/ndk_http_module.so;
load_module waf/ngx_http_lua_module.so;
load_module waf/ngx_http_headers_more_filter_module.so;
# End KunPanel native WAF
`, 0o644)
	write(nativenginx.Binary(), `#!/bin/sh
if [ "$REJECT_SITE_WAF" = "1" ] && grep -Fq 'set $kunpanel_site_waf "1:site_a:";' "$TEST_SITE_CONF"; then
  echo 'rejected WAF change'
  exit 1
fi
exit 0
`, 0o755)
	a, err := GetSite("site_a")
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := renderSiteConf(a, ReloadMode{Mode: "host", Target: nativenginx.Binary()})
	if err != nil {
		t.Fatal(err)
	}
	aPath := filepath.Join(confDir(), "site_a.conf")
	oldConfig := strings.ReplaceAll(candidate, "    set $kunpanel_site_waf \"i:site_a:\";\n", "")
	write(aPath, oldConfig+"# custom site notes\n", 0o644)
	t.Setenv("TEST_SITE_CONF", aPath)
	bPath := filepath.Join(confDir(), "site_b.conf")
	write(bPath, "# separate website\n", 0o644)

	disabledRule := false
	policy := &SiteWAFPolicy{RuleGroups: map[string]bool{"sql": false}, UploadEnabled: &disabledRule}
	if err := UpdateSiteWAFPolicy(a.ID, policy); err != nil {
		t.Fatal(err)
	}
	a, err = GetSite(a.ID)
	if err != nil || a.WAFPolicy == nil || a.WAFPolicy.UploadEnabled == nil || *a.WAFPolicy.UploadEnabled || a.WAFEnabled != nil {
		t.Fatalf("failed to save separate site policy while inheriting the switch: %+v, %v", a, err)
	}
	configured, err := os.ReadFile(aPath)
	if err != nil || strings.Count(string(configured), `set $kunpanel_site_waf "i:site_a:`) != 2 {
		t.Fatalf("expected scoped policies for the site's main and subdomain blocks: %v\n%s", err, configured)
	}
	if err := UpdateSiteWAFPolicy(a.ID, nil); err != nil {
		t.Fatal(err)
	}
	inherited, err := os.ReadFile(aPath)
	if err != nil || strings.Count(string(inherited), `set $kunpanel_site_waf "i:site_a:";`) != 2 ||
		strings.Count(string(inherited), "access_by_lua_file") != 2 || !strings.Contains(string(inherited), "# custom site notes") {
		t.Fatalf("resetting overrides changed inherited hooks or custom config: %v\n%s", err, inherited)
	}

	if err := UpdateSiteWAF(a.ID, false); err != nil {
		t.Fatal(err)
	}
	disabled, err := os.ReadFile(aPath)
	if err != nil || strings.Count(string(disabled), "set "+nativenginx.SiteWAFVariable+" 0;") != 2 ||
		!strings.Contains(string(disabled), "# custom site notes") {
		t.Fatalf("expected main and subdomain settings with custom content preserved: %v\n%s", err, disabled)
	}
	if separate, err := os.ReadFile(bPath); err != nil || string(separate) != "# separate website\n" {
		t.Fatalf("another website's configuration changed: %v\n%s", err, separate)
	}
	t.Setenv("REJECT_SITE_WAF", "1")
	if err := UpdateSiteWAF(a.ID, true); err == nil || !strings.Contains(err.Error(), "rejected WAF change") {
		t.Fatalf("expected a reload failure: %v", err)
	}
	if current, err := os.ReadFile(aPath); err != nil || string(current) != string(disabled) {
		t.Fatalf("changed config after failed reload: %v\n%s", err, current)
	}
	if old, err := GetSite(a.ID); err != nil || old.WAFEnabled == nil || *old.WAFEnabled {
		t.Fatalf("changed saved switch after failed reload: %+v, %v", old.WAFEnabled, err)
	}
}
