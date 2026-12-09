package nativemysql

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRetainedInstanceUsesSavedVersionAndPort(t *testing.T) {
	t.Setenv("KP_DATA_DIR", t.TempDir())
	if info, err := Retained(); err != nil || info != nil {
		t.Fatalf("empty data directory was reported as retained: %+v, %v", info, err)
	}

	const version, port = "8.4.5", 3308
	target := filepath.Join(root(), "versions", version)
	if err := os.MkdirAll(filepath.Join(target, "data"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, Prefix()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ConfigPath(), []byte(configContents("8.4", port)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := credentials(credentialPath(), "example-password"); err != nil {
		t.Fatal(err)
	}
	info, err := Retained()
	if err != nil || info == nil || info.Version != version || info.Port != port || info.RestoreError != "" {
		t.Fatalf("lost the retained MySQL version or port: %+v, %v", info, err)
	}

	if err := os.Remove(credentialPath()); err != nil {
		t.Fatal(err)
	}
	if info, err := Retained(); err != nil || info == nil || info.RestoreError == "" {
		t.Fatalf("missing credential should leave the archive option available: %+v, %v", info, err)
	}
}

func TestArchiveRetained(t *testing.T) {
	for _, external := range []bool{false, true} {
		name := "managed"
		if external {
			name = "external"
		}
		t.Run(name, func(t *testing.T) {
			t.Setenv("KP_DATA_DIR", t.TempDir())
			const version = "8.4.5"
			target := versionDir(version)
			if err := os.MkdirAll(target, 0o755); err != nil {
				t.Fatal(err)
			}
			data := filepath.Join(target, "data")
			if external {
				if err := os.Symlink(t.TempDir(), data); err != nil {
					t.Fatal(err)
				}
			} else if err := os.Mkdir(data, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(data, "old-db"), []byte("old data"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, Prefix()); err != nil {
				t.Fatal(err)
			}
			if err := credentials(credentialPath(), "old-password"); err != nil {
				t.Fatal(err)
			}
			archive, err := archiveRetained()
			if err != nil {
				t.Fatal(err)
			}
			if _, err := os.Lstat(root()); !os.IsNotExist(err) {
				t.Fatalf("expected empty install path after archiving, got %v", err)
			}

			// Reinstalling the same version must not redirect the archive.
			if err := os.MkdirAll(filepath.Join(target, "data"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := setCurrent(target); err != nil {
				t.Fatal(err)
			}
			if err := credentials(credentialPath(), "new-password"); err != nil {
				t.Fatal(err)
			}
			assertData := func(path string) {
				t.Helper()
				content, err := os.ReadFile(filepath.Join(path, "old-db"))
				if err != nil || string(content) != "old data" {
					t.Fatalf("old data should be available at %s: %q, %v", path, content, err)
				}
			}
			assertData(filepath.Join(archive, "current", "data"))
			if _, err := os.Stat(filepath.Join(DataDir(), "old-db")); !os.IsNotExist(err) {
				t.Fatalf("new instance should have an empty data directory, got %v", err)
			}

			if err := restoreInstallArchive(archive); err != nil {
				t.Fatal(err)
			}
			assertData(DataDir())
			if Version() != version {
				t.Fatalf("rolled back instance version = %q", Version())
			}
			if password, err := readRootPassword(); err != nil || password != "old-password" {
				t.Fatalf("rolled back instance did not recover its credentials: %v", err)
			}
		})
	}
}
