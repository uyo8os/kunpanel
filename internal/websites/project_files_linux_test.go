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

	"kunpanel/internal/nativephp"
)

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
