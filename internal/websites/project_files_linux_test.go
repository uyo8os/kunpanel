//go:build linux

package websites

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"kunpanel/internal/appstore"
	"kunpanel/internal/filemgr"
	"kunpanel/internal/nativenginx"
	"kunpanel/internal/nativephp"
)

func TestSiteBasicChangesAndReloadRollbackPreserveConfig(t *testing.T) {
	site, _ := testProjectSite(t)
	site.Domain, site.Alias, site.Port, site.Enabled = "before.test", "before.test", 80, true
	data, err := json.Marshal([]Site{site})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(storeFile(), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := appstore.RegisterNativePHP("8.4", "8.4.10"); err != nil {
		t.Fatal(err)
	}
	InvalidateNginxCache()
	t.Cleanup(InvalidateNginxCache)
	binary := ManagedNginxBinary()
	if err := os.MkdirAll(filepath.Dir(binary), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(confDir(), 0o755); err != nil {
		t.Fatal(err)
	}
	confPath := filepath.Join(confDir(), site.ID+".conf")
	t.Setenv("TEST_SITE_CONF", confPath)
	const fakeNginx = "#!/bin/sh\nif grep -q 'server_name rejected.test' \"$TEST_SITE_CONF\"; then echo rejected; exit 1; fi\nexit 0\n"
	if err := os.WriteFile(binary, []byte(fakeNginx), 0o755); err != nil {
		t.Fatal(err)
	}
	conf, err := renderSiteConf(site, ReloadMode{Mode: "host", Target: binary})
	if err != nil {
		t.Fatal(err)
	}
	const custom = "    location /custom/ { alias /srv/assets/; } # keep comments\n"
	conf = strings.Replace(conf, "    server_name before.test;\n", "    server_name before.test;\n"+custom, 1)
	legacy := strings.Replace(conf, nativenginx.SiteFileProtection(), "", 1)
	if err := os.WriteFile(confPath, []byte(legacy), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := EnsureNativeSiteProtection(); err != nil {
		t.Fatal(err)
	}
	if migrated, err := os.ReadFile(confPath); err != nil || string(migrated) != conf {
		t.Fatalf("backfill changed more than the protection rules: %v", err)
	}
	if err := UpdateDomains(site.ID, "after.test"); err != nil {
		t.Fatal(err)
	}
	if err := UpdateSiteDetails(site.ID, "", "remark", 81, "", "php84"); err != nil {
		t.Fatal(err)
	}
	updated, err := os.ReadFile(confPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"server_name after.test;", "listen 81;", nativephp.Socket("8.4"), custom} {
		if !strings.Contains(string(updated), want) {
			t.Fatalf("missing %s in %s", want, updated)
		}
	}
	if err := UpdateDomains(site.ID, "rejected.test"); err == nil || !strings.Contains(err.Error(), "rejected") {
		t.Fatalf("expected rejected configuration: %v", err)
	}
	if current, err := os.ReadFile(confPath); err != nil || !bytes.Equal(current, updated) {
		t.Fatalf("rollback did not preserve exact configuration: %v", err)
	}
	if current, err := GetSite(site.ID); err != nil || current.Domain != "after.test" || current.Port != 81 || current.PhpKey != "php84" {
		t.Fatalf("rollback changed persisted site: %+v, %v", current, err)
	}
}

func TestProjectEditorAndBackupKeepPermissions(t *testing.T) {
	site, worker := testProjectSite(t)
	public := filepath.Join(site.Root, "public")
	private := filepath.Join(public, "draft")
	if err := MkdirProject(site, private); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{public, private} {
		assertProjectOwner(t, dir, worker)
	}
	file := filepath.Join(private, "settings.ini")
	if err := SaveProjectFile(site, file, strings.NewReader("initial")); err != nil {
		t.Fatal(err)
	}
	assertProjectOwner(t, file, worker)
	if err := os.Chmod(file, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(private, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := filemgr.Write(file, "global update"); err != nil {
		t.Fatal(err)
	}
	if err := SaveProjectFile(site, file, strings.NewReader("site update")); err != nil {
		t.Fatal(err)
	}
	assertProjectOwner(t, file, worker)
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("editor changed the file mode: %v, %v", info, err)
	}
	versions := filemgr.History(file)
	if len(versions) == 0 {
		t.Fatal("site edit did not save history")
	}
	if err := filemgr.RestoreHistory(file, versions[0].TS); err != nil {
		t.Fatal(err)
	}
	assertProjectOwner(t, file, worker)
	backup := filepath.Join(t.TempDir(), "project.tar.gz")
	if err := filemgr.Compress(backup, []string{site.Root}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	archive, err := os.Open(backup)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	if err := RestoreProjectBackup(site, archive, backup, nil); err != nil {
		t.Fatal(err)
	}
	assertProjectOwner(t, site.Root, worker)
	for path, mode := range map[string]os.FileMode{private: 0o700, file: 0o600} {
		assertProjectOwner(t, path, worker)
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != mode {
			t.Fatalf("restore changed the mode of %s: %v, %v", path, info, err)
		}
	}
}

func testProjectSite(t *testing.T) (Site, phpWorkerIdentity) {
	t.Helper()
	if os.Geteuid() != 0 {
		t.Skip("project ownership requires root")
	}
	base := t.TempDir()
	t.Setenv("KP_DATA_DIR", base)
	for _, path := range []string{filepath.Dir(base), base} {
		if err := os.Chmod(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	site := Site{ID: "site_project", Type: "php", PHPMode: "native", PhpKey: "php85", FpmPass: "unix:" + nativephp.Socket("8.5"),
		Root: filepath.Join(rootsDir(), "project"), RunDir: "public"}
	if err := os.MkdirAll(site.Root, 0o755); err != nil {
		t.Fatal(err)
	}
	worker, err := nativePHPWorkerIdentity("nobody")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(site.Root, worker.uid, worker.gid); err != nil {
		t.Fatal(err)
	}
	fixture, err := json.Marshal([]Site{site})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(storeFileFixture(t), fixture, 0o600); err != nil {
		t.Fatal(err)
	}
	old := list
	t.Cleanup(func() { list = old })
	return site, worker
}

func assertProjectOwner(t *testing.T, file string, worker phpWorkerIdentity) {
	t.Helper()
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	stat := info.Sys().(*syscall.Stat_t)
	if stat.Uid != uint32(worker.uid) || stat.Gid != uint32(worker.gid) {
		t.Fatalf("%s owner: %d:%d, want %d:%d", file, stat.Uid, stat.Gid, worker.uid, worker.gid)
	}
}

func projectArchive(t *testing.T, name string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	gz := gzip.NewWriter(&buffer)
	archive := tar.NewWriter(gz)
	const data = "<?php echo 'project';"
	if err := archive.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(archive, data); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func TestProjectUploadAndExtractionOwnOnlyPublishedFiles(t *testing.T) {
	site, worker := testProjectSite(t)
	data := projectArchive(t, "public/index.php")
	if err := UploadProjectFile(site, site.Root, "app.tgz", bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(site.Root, "app.tgz")
	assertProjectOwner(t, archive, worker)
	dest := filepath.Join(site.Root, "unpacked")
	if err := ExtractProjectFile(site, archive, dest); err != nil {
		t.Fatal(err)
	}
	index := filepath.Join(dest, "public", "index.php")
	for _, file := range []string{dest, filepath.Dir(index), index} {
		assertProjectOwner(t, file, worker)
	}
	if st, err := os.Stat(index); err != nil || st.Mode().Perm()&0o100 == 0 {
		t.Fatalf("did not preserve the executable bit: %v", err)
	}
	if err := ExtractProjectFile(site, archive, dest); err == nil {
		t.Fatal("overwrote an existing extraction")
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(site.Root, "outside")); err != nil {
		t.Fatal(err)
	}
	if err := UploadProjectFile(site, filepath.Join(site.Root, "outside"), "new.txt", strings.NewReader("unrelated")); err == nil {
		t.Fatal("upload followed a directory symlink outside the project")
	}
	if err := os.Symlink(archive, filepath.Join(site.Root, "link.tgz")); err != nil {
		t.Fatal(err)
	}
	if err := UploadProjectFile(site, site.Root, "link.tgz", strings.NewReader("replacement")); err == nil {
		t.Fatal("upload followed an existing file symlink")
	}
	badData := projectArchive(t, "../invalid-path.txt")
	if err := UploadProjectFile(site, site.Root, "bad.tgz", bytes.NewReader(badData)); err != nil {
		t.Fatal(err)
	}
	badDest := filepath.Join(site.Root, "incomplete")
	if err := ExtractProjectFile(site, filepath.Join(site.Root, "bad.tgz"), badDest); err == nil {
		t.Fatal("accepted an invalid archive path")
	}
	if _, err := os.Stat(badDest); !os.IsNotExist(err) {
		t.Fatalf("a failed extraction left a published directory: %v", err)
	}
}

func TestProjectExtractInPlace(t *testing.T) {
	site, worker := testProjectSite(t)
	for _, dir := range []string{site.Root, filepath.Join(site.Root, "hostpanel")} {
		existing := filepath.Join(dir, "public")
		if err := os.MkdirAll(existing, 0755); err != nil {
			t.Fatal(err)
		}
		before, err := os.Stat(existing)
		if err != nil {
			t.Fatal(err)
		}
		src := filepath.Join(dir, "site.tar.gz")
		if err := os.WriteFile(src, projectArchive(t, "public/assets/app.js"), 0644); err != nil {
			t.Fatal(err)
		}
		if err := ExtractProjectFile(site, src, dir); err != nil {
			t.Fatal(err)
		}
		after, err := os.Stat(existing)
		if err != nil || !os.SameFile(before, after) || after.Sys().(*syscall.Stat_t).Uid != before.Sys().(*syscall.Stat_t).Uid {
			t.Fatal("existing directory replaced or ownership changed")
		}
		assertProjectOwner(t, filepath.Join(existing, "assets"), worker)
		assertProjectOwner(t, filepath.Join(existing, "assets", "app.js"), worker)
	}
}

func TestProjectArchiveImportUnwrapsIntoEmptyRoot(t *testing.T) {
	site, worker := testProjectSite(t)
	data := projectArchive(t, "source-main/public/index.php")
	if err := ImportArchiveProject(site, bytes.NewReader(data), int64(len(data)), "site.tar.gz", true); err != nil {
		t.Fatal(err)
	}
	assertProjectOwner(t, site.Root, worker)
	assertProjectOwner(t, filepath.Join(site.Root, "public", "index.php"), worker)
	if err := ImportArchiveProject(site, bytes.NewReader(data), int64(len(data)), "site.tar.gz", true); err == nil {
		t.Fatal("allowed project import to overwrite existing files")
	}
}

func TestProjectGitImportUsesWorkerAndProtectsConcurrentUpload(t *testing.T) {
	site, worker := testProjectSite(t)
	bin := filepath.Join(filepath.Dir(filepath.Dir(site.Root)), "test-git-bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	git := filepath.Join(bin, "git")
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	source := ProjectGitSource{URL: "https://example.test/project.git", Ref: "stable"}
	const fixture = `#!/bin/sh
set -eu
printf 'git uid=%s\n' "$(id -u)"
printf '%s\n' "$@"
mkdir -p payload/public payload/.git
printf 'test' > payload/public/index.php
`
	if err := os.WriteFile(git, []byte(fixture+"printf 'keep' > ../project/other.txt\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	if err := ImportGitProject(site, source, &log); err == nil || !strings.Contains(err.Error(), "目标已存在") {
		t.Fatalf("did not protect the file written during import: %v, %s", err, log.String())
	}
	concurrent := filepath.Join(site.Root, "other.txt")
	if contents, err := os.ReadFile(concurrent); err != nil || string(contents) != "keep" {
		t.Fatalf("concurrent file changed: %q, %v", contents, err)
	}
	if err := os.Remove(concurrent); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(git, []byte(fixture), 0o755); err != nil {
		t.Fatal(err)
	}
	log.Reset()
	if err := ImportGitProject(site, source, &log); err != nil {
		t.Fatalf("import failed: %v, %s", err, log.String())
	}
	if !strings.Contains(log.String(), "--branch=stable") || strings.Contains(log.String(), "git uid=0\n") {
		t.Fatalf("unexpected Git launch: %s", log.String())
	}
	assertProjectOwner(t, filepath.Join(site.Root, "public", "index.php"), worker)
	if _, err := os.Stat(filepath.Join(site.Root, ".git")); !os.IsNotExist(err) {
		t.Fatalf("Git metadata was published: %v", err)
	}
}
