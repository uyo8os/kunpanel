package websites

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"kunpanel/internal/filemgr"
)

func TestSiteBackupKeepsRootLayoutAndRetention(t *testing.T) {
	if _, err := exec.LookPath("tar"); err != nil {
		t.Skip("tar is unavailable")
	}
	t.Setenv("KP_DATA_DIR", t.TempDir())
	root := filepath.Join(t.TempDir(), "old-site")
	if err := os.MkdirAll(filepath.Join(root, "public"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "public", "index.html"), []byte("fixture"), 0o644); err != nil {
		t.Fatal(err)
	}
	source := Site{ID: "site_source", Alias: "source.example", Root: root}
	first, err := CreateSiteBackup(t.Context(), source, 1)
	if err != nil {
		t.Fatal(err)
	}
	second, err := CreateSiteBackup(t.Context(), source, 1)
	if err != nil {
		t.Fatal(err)
	}
	items, err := ListSiteBackups(source.ID)
	if err != nil || len(items) != 1 || items[0].File != filepath.Base(second) || first == second {
		t.Fatalf("unexpected retention: %v, %v", items, err)
	}
	target := Site{Root: filepath.Join(t.TempDir(), "public"), RunDir: "public"}
	assertSiteBackupContent(t, second, target, nil, ".")
	legacy := filepath.Join(t.TempDir(), "legacy.tar.gz")
	if out, err := exec.Command("tar", "-czf", legacy, "-C", filepath.Dir(root), filepath.Base(root)).CombinedOutput(); err != nil {
		t.Fatalf("creating old backup fixture: %v %s", err, out)
	}
	unwrap := true
	assertSiteBackupContent(t, legacy, target, &unwrap, "old-site")
}

func assertSiteBackupContent(t *testing.T, path string, site Site, unwrap *bool, want string) {
	t.Helper()
	archive, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	info, err := archive.Stat()
	if err != nil {
		t.Fatal(err)
	}
	extracted, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer extracted.Close()
	if err := filemgr.RestoreStaged(archive, info.Size(), filepath.Base(path), extracted); err != nil {
		t.Fatal(err)
	}
	content, err := SiteBackupContent(archive, extracted, site, unwrap)
	if err != nil || content != want {
		t.Fatalf("content=%q, want=%q, error=%v", content, want, err)
	}
	if data, err := extracted.ReadFile(filepath.Join(content, "public", "index.html")); err != nil || string(data) != "fixture" {
		t.Fatalf("site files were not restored to the expected layout: %v", err)
	}
}
