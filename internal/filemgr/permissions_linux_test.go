//go:build linux

package filemgr

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestDirectoryPermissionsAndRecursiveLinkHandling(t *testing.T) {
	root := t.TempDir()
	site := filepath.Join(root, "site")
	child := filepath.Join(site, "storage")
	if err := os.MkdirAll(child, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile := func(path string) {
		t.Helper()
		if err := os.WriteFile(path, []byte("fixture"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	file, outside := filepath.Join(child, "cache"), filepath.Join(root, "outside")
	writeFile(file)
	writeFile(outside)
	if err := os.Symlink(outside, filepath.Join(site, "external")); err != nil {
		t.Fatal(err)
	}
	apply := func(req FilePermissionChange) FilePermissionResult {
		t.Helper()
		result, err := ChangePermissions(t.Context(), req)
		if err != nil || result.Failed != 0 {
			t.Fatalf("permission change failed: %v %+v", err, result)
		}
		return result
	}
	assertMode := func(path string, mode os.FileMode) {
		t.Helper()
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != mode {
			t.Fatalf("%s has wrong permissions, wanted %03o: %v %v", path, mode, info, err)
		}
	}
	apply(FilePermissionChange{Paths: []string{site}, Mode: "g+w"})
	assertMode(site, 0o775)
	assertMode(child, 0o755)
	result := apply(FilePermissionChange{Paths: []string{site}, Mode: "775", Recursive: true})
	if result.Updated != 2 || result.Skipped != 1 {
		t.Fatalf("unexpected recursive result: %+v", result)
	}
	assertMode(child, 0o775)
	assertMode(file, 0o775)
	assertMode(outside, 0o600)
	apply(FilePermissionChange{Paths: []string{file}, Mode: "000"})
	assertMode(file, 0)
	entries, _, err := List(child)
	if err != nil || len(entries) != 1 || entries[0].Permissions != "000" || entries[0].Owner == "" || entries[0].Group == "" {
		t.Fatalf("missing permission or ownership metadata: %+v %v", entries, err)
	}
}

func TestFileGroupAndOwnerCanBeChangedIndependently(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("changing test-file ownership requires root")
	}
	path := filepath.Join(t.TempDir(), "owned")
	if err := os.WriteFile(path, nil, 0o640); err != nil {
		t.Fatal(err)
	}
	for _, fixture := range []struct {
		owner, group string
		uid, gid     uint32
	}{{"", "12345", 0, 12345}, {"12346", "", 12346, 12345}} {
		result, err := ChangePermissions(t.Context(), FilePermissionChange{
			Paths: []string{path}, Owner: fixture.owner, Group: fixture.group,
		})
		if err != nil || result.Updated != 1 || result.Failed != 0 {
			t.Fatalf("change failed: %+v %v", result, err)
		}
		info, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
		uid, gid, ok := fileOwnerIDs(info)
		if !ok || uid != fixture.uid || gid != fixture.gid || info.Mode().Perm() != 0o640 {
			t.Fatalf("unexpected owner %s and group %s", strconv.FormatUint(uint64(uid), 10), strconv.FormatUint(uint64(gid), 10))
		}
	}
}
