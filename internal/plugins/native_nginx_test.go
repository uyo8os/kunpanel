package plugins

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kunpanel/internal/nativenginx"
	"kunpanel/internal/websites"
)

func TestNativeNginxDoesNotRestoreContainerWAF(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("KP_DATA_DIR", dir)
	binary := nativenginx.Binary()
	if err := os.MkdirAll(filepath.Dir(binary), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binary, []byte("fixture"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(wafDir(), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wafDir(), "waf.lua"), []byte("legacy"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := syncWafLua(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(wafConfSnippet()); !os.IsNotExist(err) {
		t.Fatalf("WAF configuration created: %v", err)
	}
	if err := InstallWaf(io.Discard); err == nil {
		t.Fatal("native Nginx accepted container WAF")
	}
}

func TestSyncNativeWafSnippetUpdatesServerHeader(t *testing.T) {
	t.Setenv("KP_DATA_DIR", t.TempDir())
	path := wafConfSnippet()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	prefix := websites.NativeWAFSnippetMarker + "map \"\" " + nativenginx.SiteWAFVariable + " { default \"\"; }\n"
	const suffix = "client_body_timeout 20s;\n"
	old := prefix + "more_set_headers \"Server: KunWAF\";\n" + suffix
	if err := os.WriteFile(path, []byte(old), 0o640); err != nil {
		t.Fatal(err)
	}
	restore, err := syncNativeWafSnippet()
	if err != nil || restore == nil {
		t.Fatalf("updating old WAF response header: %v", err)
	}
	want := prefix + "more_set_headers \"Server: WAF\";\n" + suffix
	if got, err := os.ReadFile(path); err != nil || !strings.HasPrefix(string(got), want) || !strings.Contains(string(got), "unix:") || strings.Contains(string(got), "/usr/local/kunwaf/") {
		t.Fatalf("unexpected WAF snippet: %q, %v", got, err)
	}
	if again, err := syncNativeWafSnippet(); err != nil || again != nil {
		t.Fatalf("syncing the current snippet should make no changes: %v", err)
	}
	if err := restore(); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != old {
		t.Fatalf("rollback did not restore the original snippet: %q, %v", got, err)
	}
}

func TestWafFilesAreRestoredWhenReloadFails(t *testing.T) {
	dir := t.TempDir()
	existing := filepath.Join(dir, "engine.lua")
	added := filepath.Join(dir, "snippet.conf")
	if err := os.WriteFile(existing, []byte("old engine"), 0o644); err != nil {
		t.Fatal(err)
	}
	reloadErr := errors.New("reload failed")
	err := syncWafFiles(func() error { return reloadErr }, func() (func() error, error) {
		return replaceWafFile(existing, []byte("new engine"))
	}, func() (func() error, error) {
		return replaceWafFile(added, []byte("new snippet"))
	})
	if !errors.Is(err, reloadErr) {
		t.Fatalf("reload error was lost: %v", err)
	}
	if got, err := os.ReadFile(existing); err != nil || string(got) != "old engine" {
		t.Fatalf("engine was not restored: %q, %v", got, err)
	}
	if _, err := os.Stat(added); !os.IsNotExist(err) {
		t.Fatalf("new snippet was not removed: %v", err)
	}
}
