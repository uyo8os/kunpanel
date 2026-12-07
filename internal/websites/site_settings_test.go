package websites

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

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
