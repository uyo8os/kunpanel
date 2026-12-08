package websites

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"kunpanel/internal/appstore"
)

func TestCreateDeploymentDraft(t *testing.T) {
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
	writeDeploymentFixture(t, dir, strings.TrimPrefix(ManagedNginxBinary(), dir+string(filepath.Separator)))
	if err := appstore.RegisterNativePHP("8.5", "8.5.13"); err != nil {
		t.Fatal(err)
	}
	database := SiteDatabase{Instance: "mysql", Name: "v2board"}
	site, err := Create(CreateOpts{Domain: "deploy.test", SiteType: "php", PhpKey: "php85", DeployProfile: "v2board", Database: &database})
	if err != nil {
		t.Fatal(err)
	}
	if site.Enabled || !site.DeploymentPending || site.RunDir != "public" {
		t.Fatalf("unexpected draft: %+v", site)
	}
	if got, err := GetSite(site.ID); err != nil || got.Database == nil || *got.Database != database {
		t.Fatalf("missing database reference after reload: %+v, %v", got, err)
	}
	for _, path := range []string{filepath.Join(confDir(), site.ID+".conf"), filepath.Join(site.Root, "index.php"), filepath.Join(site.Root, "index.html")} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("draft should not create %s: %v", path, err)
		}
	}
	if rewrite, err := GetRewrite(site.ID); err != nil || rewrite != v2boardRewrite {
		t.Fatalf("rewrite preset missing: %v", err)
	}
	if err := Toggle(site.ID, true); err == nil || !strings.Contains(err.Error(), "public") {
		t.Fatalf("enabled an unfinished deployment: %v", err)
	}
	if got, err := GetSite(site.ID); err != nil || got.Enabled || !got.DeploymentPending {
		t.Fatalf("failed publish mutated the draft: %+v, %v", got, err)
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

func TestDeploymentOwnershipDoesNotFollowLinks(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("chown requires root")
	}
	root, outside := t.TempDir(), t.TempDir()
	writeDeploymentFixture(t, root, "storage/file")
	writeDeploymentFixture(t, outside, "private")
	if err := os.Symlink(outside, filepath.Join(root, "config")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "private"), filepath.Join(root, "storage", "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(outside, "private"), filepath.Join(root, "storage", "hardlink")); err != nil {
		t.Fatal(err)
	}
	worker, err := nativePHPWorkerIdentity("nobody")
	if err != nil {
		t.Fatal(err)
	}
	dirs, err := repairDeploymentPermissions(root, "nobody")
	if err != nil || len(dirs) != 1 || dirs[0] != "storage" {
		t.Fatalf("repaired %v, err=%v", dirs, err)
	}
	for path, expectedUID := range map[string]int{filepath.Join(root, "storage", "file"): worker.uid, filepath.Join(outside, "private"): 0} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if int(info.Sys().(*syscall.Stat_t).Uid) != expectedUID || info.Mode().Perm() != 0o644 {
			t.Errorf("unexpected owner or mode for %s: %v", path, info)
		}
	}
}
