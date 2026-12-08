package nativephp

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCLISwitchAndRestoreSystemLink(t *testing.T) {
	t.Setenv("KP_DATA_DIR", t.TempDir())
	path := filepath.Join(t.TempDir(), "php")
	if err := os.Symlink("../etc/alternatives/php", path); err != nil {
		t.Fatal(err)
	}
	for _, minor := range []string{"8.5", "8.4"} {
		if err := setCLILink(path, minor); err != nil {
			t.Fatal(err)
		}
		if got := cliSelectedMinor(path); got != minor {
			t.Fatalf("selected CLI=%q, want %q", got, minor)
		}
	}
	if err := setCLILink(path, ""); err != nil {
		t.Fatal(err)
	}
	if got, err := os.Readlink(path); err != nil || got != "../etc/alternatives/php" {
		t.Fatalf("restored CLI target=%q, err=%v", got, err)
	}
	if _, err := os.Lstat(path + ".kunpanel-original"); !os.IsNotExist(err) {
		t.Fatalf("backup still exists: %v", err)
	}
}

func TestCLIRestoreOriginalExecutableAndEmptyPath(t *testing.T) {
	t.Setenv("KP_DATA_DIR", t.TempDir())
	path := filepath.Join(t.TempDir(), "php")
	if err := setCLILink(path, "8.5"); err != nil {
		t.Fatal(err)
	}
	if err := setCLILink(path, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("managed link not removed: %v", err)
	}
	if err := os.WriteFile(path, []byte("system php"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := setCLILink(path, "8.5"); err != nil {
		t.Fatal(err)
	}
	if err := setCLILink(path, ""); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "system php" {
		t.Fatalf("restored executable=%q, err=%v", data, err)
	}
}
