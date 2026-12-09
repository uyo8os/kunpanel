package websites

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kunpanel/internal/appstore"
)

func TestCreateAndToggleNativePHPSite(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("native site ownership requires root")
	}
	dir := t.TempDir()
	t.Setenv("KP_DATA_DIR", dir)
	for path := dir; path != "/tmp" && path != "/"; path = filepath.Dir(path) {
		if err := os.Chmod(path, 0o755); err != nil {
			t.Fatal(err)
		}
		if path == filepath.Dir(dir) {
			break
		}
	}
	if err := os.WriteFile(storeFileFixture(t), []byte("[]"), 0o644); err != nil {
		t.Fatal(err)
	}
	oldList := list
	t.Cleanup(func() { list = oldList })
	InvalidateNginxCache()
	t.Cleanup(InvalidateNginxCache)
	binary := ManagedNginxBinary()
	if err := os.MkdirAll(filepath.Dir(binary), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binary, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := appstore.RegisterNativePHP("8.5", "8.5.13"); err != nil {
		t.Fatal(err)
	}
	database := SiteDatabase{Instance: "mysql", Name: "project"}
	site, err := Create(CreateOpts{Domain: "php.test\napi.php.test:8081", SiteType: "php", PhpKey: "php85", Database: &database})
	if err != nil {
		t.Fatal(err)
	}
	if !site.Enabled || site.PHPMode != "native" || site.RunDir != "" {
		t.Fatalf("unexpected PHP site: %+v", site)
	}
	config, err := GetSiteConf(site.ID)
	if err != nil || !strings.Contains(config, "listen 8081;") || !strings.Contains(config, "server_name php.test api.php.test;") {
		t.Fatalf("domain bindings missing from the site: %v\n%s", err, config)
	}
	if _, err := Create(CreateOpts{Domain: "other.test api.php.test", Port: 8081, SiteType: "static"}); err == nil {
		t.Fatal("created an overlapping alias on an existing site listener")
	}
	empty, err := Create(CreateOpts{Domain: "empty.test", SiteType: "php", PhpKey: "php85", SkipHomepage: true})
	if err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(empty.Root); err != nil || len(entries) != 0 {
		t.Fatalf("site meant for import was not empty: %v %v", entries, err)
	}
	if got, err := GetSite(site.ID); err != nil || got.Database == nil || *got.Database != database {
		t.Fatalf("missing database reference after reload: %+v, %v", got, err)
	}
	for _, path := range []string{filepath.Join(confDir(), site.ID+".conf"), filepath.Join(site.Root, "index.php"), filepath.Join(site.Root, "index.html")} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("missing %s: %v", path, err)
		}
	}
	if rewrite, err := GetRewrite(site.ID); err != nil || rewrite != "" {
		t.Fatalf("unexpected generated rewrite %q: %v", rewrite, err)
	}
	webDir := filepath.Join(site.Root, "web")
	if err := os.Mkdir(webDir, 0o755); err != nil {
		t.Fatal(err)
	}
	settings, err := UpdateSiteDirectory(site.ID, site.Root, "web", nil)
	if err != nil || settings.RunDir != "web" || settings.DocumentRoot != webDir {
		t.Fatalf("ordinary site directory was not saved: %+v, %v", settings, err)
	}
	const rewrite = "location / { try_files $uri $uri/ /index.php$is_args$query_string; }"
	if err := SetRewrite(site.ID, rewrite); err != nil {
		t.Fatal(err)
	}
	if err := Toggle(site.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := Toggle(site.ID, true); err != nil {
		t.Fatal(err)
	}
	if config, err := GetSiteConf(site.ID); err != nil || !strings.Contains(config, rewrite) {
		t.Fatalf("custom rewrite missing from enabled site: %v", err)
	}
}

func storeFileFixture(t *testing.T) string {
	t.Helper()
	path := storeFile()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestToggleRestoresSiteOnNginxFailure(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("KP_DATA_DIR", dir)
	oldList := list
	t.Cleanup(func() { list = oldList })
	InvalidateNginxCache()
	t.Cleanup(InvalidateNginxCache)
	if err := os.WriteFile(storeFileFixture(t), []byte(`[{"id":"site_test","type":"static","enabled":true}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	binary := ManagedNginxBinary()
	if err := os.MkdirAll(filepath.Dir(binary), 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(confDir(), "site_test.conf")
	if err := os.MkdirAll(confDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	const custom = "# custom site configuration\n"
	if err := os.WriteFile(path, []byte(custom), 0o644); err != nil {
		t.Fatal(err)
	}
	// The restored config can be reloaded, but the attempted change fails.
	t.Setenv("TEST_SITE_CONF", path)
	const fakeNginx = "#!/bin/sh\nif [ ! -f \"$TEST_SITE_CONF\" ]; then echo 'site config missing'; exit 1; fi\n"
	if err := os.WriteFile(binary, []byte(fakeNginx), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Toggle("site_test", false); err == nil || !strings.Contains(err.Error(), "site config missing") {
		t.Fatalf("expected nginx config test failure, got %v", err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != custom {
		t.Fatalf("site configuration was not restored: %q, %v", data, err)
	}
	if site, err := GetSite("site_test"); err != nil || !site.Enabled {
		t.Fatalf("failed toggle changed site state: %+v, %v", site, err)
	}
}
