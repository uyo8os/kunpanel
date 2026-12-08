package websites

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kunpanel/internal/nativephp"
)

func TestNativePHPSiteCommandMatchesBoundRuntime(t *testing.T) {
	t.Setenv("KP_DATA_DIR", t.TempDir())
	root := filepath.Join(rootsDir(), "site's files")
	site := Site{Type: "php", PHPMode: "native", Root: root, FpmPass: "unix:" + nativephp.Socket("8.5")}
	settings := SiteSettingsFor(site)
	if settings.PHPUser != "nobody" || settings.PHPCLI != nativephp.Binary("8.5") {
		t.Fatalf("unexpected PHP runtime settings: %+v", settings)
	}
	for _, want := range []string{`runuser -u 'nobody'`, `site'"'"'s files'`, `COMPOSER_HOME`, `sh -i`} {
		if !strings.Contains(settings.PHPLogin, want) {
			t.Errorf("site command does not contain %q: %s", want, settings.PHPLogin)
		}
	}
	config := nativephp.ConfigPath("8.5")
	if err := os.MkdirAll(filepath.Dir(config), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, []byte("[www]\nuser = "+nativephp.SharedWorkerUser+"\nlisten.owner = nobody\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if got := SiteSettingsFor(site); got.PHPUser != nativephp.SharedWorkerUser || !strings.Contains(got.PHPLogin, nativephp.SharedWorkerUser) {
		t.Fatalf("site did not use the configured pool account: %+v", got)
	}
	site.FpmPass = "unix:" + filepath.Join(root, "8.5", "php-fpm.sock")
	if got := SiteSettingsFor(site); got.PHPLogin != "" {
		t.Fatalf("exposed a command for an unmanaged socket: %s", got.PHPLogin)
	}
}

func TestRewriteReplacesGeneratedSiteRoot(t *testing.T) {
	t.Setenv("KP_DATA_DIR", t.TempDir())
	site := Site{ID: "site_rewrite", Domain: "example.test", Type: "static", Enabled: true, Port: 80, Root: filepath.Join(rootsDir(), "example.test")}
	if err := os.MkdirAll(filepath.Dir(RewritePath(site.ID)), 0755); err != nil {
		t.Fatal(err)
	}
	for _, content := range []string{
		"location /downloads {}\nlocation / { try_files $uri $uri/ /index.php$is_args$query_string; }",
		"# location / { ignored; }\nlocation = / { return 200; }",
		"",
	} {
		if err := os.WriteFile(RewritePath(site.ID), []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
		config, err := renderSiteConf(site, ReloadMode{Mode: "container"})
		if err != nil {
			t.Fatal(err)
		}
		gotDefault := strings.Contains(config, "try_files $uri $uri/ =404;")
		if wantDefault := !strings.Contains(content, "/index.php"); gotDefault != wantDefault {
			t.Fatalf("default location present=%t, want %t:\n%s", gotDefault, wantDefault, config)
		}
		if content != "" && !strings.Contains(config, content) {
			t.Fatalf("rewrite snippet missing: %s", config)
		}
	}
}

func TestSiteDirectoryAndIndex(t *testing.T) {
	t.Setenv("KP_DATA_DIR", t.TempDir())
	root := filepath.Join(rootsDir(), "example.test")
	public := filepath.Join(root, "public")
	if err := os.MkdirAll(public, 0o755); err != nil {
		t.Fatal(err)
	}
	site := Site{ID: "site_test", Domain: "example.test", Type: "static", Enabled: true, Port: 80}
	if err := setSiteDirectory(&site, root, "/public/"); err != nil {
		t.Fatal(err)
	}
	if got := SiteSettingsFor(site); got.RunDir != "public" || got.DocumentRoot != public || got.DefaultIndex != "index.html index.htm" {
		t.Fatalf("unexpected site settings: %+v", got)
	}
	if err := setSiteDirectory(&site, root, "../"); err == nil {
		t.Fatal("accepted a run directory above the site root")
	}
	index, err := normalizeSiteIndex(" home_page.html\r\nindex.htm ")
	if err != nil || index != "home_page.html index.htm" {
		t.Fatalf("index=%q err=%v", index, err)
	}
	if _, err := normalizeSiteIndex("home.html; include /tmp/test"); err == nil {
		t.Fatal("accepted invalid default document names")
	}
	site.IndexFiles = index
	content, err := renderSiteConf(site, ReloadMode{Mode: "container"})
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{
		"root /var/www/example.test/public;",
		"root /var/www/example.test;",
		"index home_page.html index.htm;",
	} {
		if !strings.Contains(content, expected) {
			t.Errorf("config missing %q:\n%s", expected, content)
		}
	}
	t.Run("symlink escape", func(t *testing.T) {
		outside := t.TempDir()
		if err := os.Symlink(outside, filepath.Join(root, "linked")); err != nil {
			t.Skip(err)
		}
		if err := setSiteDirectory(&site, root, "linked"); err == nil {
			t.Fatal("accepted a run directory outside the site root")
		}
	})
}
