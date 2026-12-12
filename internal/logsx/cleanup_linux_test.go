package logsx

import (
	"os"
	"path/filepath"
	"testing"
)

func TestScannedCleanupRespectsSelection(t *testing.T) {
	data := t.TempDir()
	t.Setenv("KP_DATA_DIR", data)
	write := func(path string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("fixture\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	logDir := filepath.Join(data, "websites", "logs")
	live := filepath.Join(logDir, "example.test.access.log")
	rotatedLive := filepath.Join(logDir, "example.test.error.log")
	archive := filepath.Join(logDir, "archive", "nginx_20261201_123456.tar.gz")
	wafArchive := filepath.Join(data, "plugins", "waf", "native-logs", "waf-2026120112-1796128400000-0123456789abcdef0123456789abcdef.log")
	unrelatedWAF := filepath.Join(filepath.Dir(wafArchive), "waf-2026120112-1796128400000-other.log")
	dataArchive := filepath.Join(logDir, "archive", "backup.tar.gz")
	unrelated := filepath.Join(t.TempDir(), "do-not-clear")
	customDir := filepath.Join(t.TempDir(), "app", "logs")
	custom := filepath.Join(customDir, "nested", "api.log")
	filtered := filepath.Join(customDir, "worker.log")
	audit := filepath.Join(customDir, "auth.log")
	for _, path := range []string{live, rotatedLive, archive, wafArchive, unrelatedWAF, dataArchive, unrelated, custom, filtered, audit} {
		write(path)
	}
	symlink := filepath.Join(logDir, "linked.log")
	hardlink := filepath.Join(logDir, "shared.log")
	if err := os.Symlink(unrelated, symlink); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(unrelated, hardlink); err != nil {
		t.Fatal(err)
	}
	options := CleanupOptions{Directory: customDir, Keyword: "api", Recursive: true}
	items, err := ScanCleanup(options, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	byPath := make(map[string]CleanupItem)
	for _, item := range items {
		byPath[item.Path] = item
	}
	for _, path := range []string{live, rotatedLive, archive, custom} {
		if byPath[path].ID == "" {
			t.Errorf("did not discover %s", path)
		}
	}
	if !byPath[wafArchive].Archived {
		t.Fatal("WAF rotation was not recognized as an archive")
	}
	for _, path := range []string{dataArchive, unrelatedWAF, symlink, hardlink, filtered, audit} {
		if byPath[path].ID != "" {
			t.Errorf("offered protected or excluded file %s", path)
		}
	}
	if err := os.Rename(rotatedLive, rotatedLive+".rotating"); err != nil {
		t.Fatal(err)
	}
	write(rotatedLive)
	writer, err := os.OpenFile(live, os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	if _, err := writer.WriteString("new entry\n"); err != nil {
		t.Fatal(err)
	}
	selected := []string{byPath[live].ID, byPath[rotatedLive].ID, byPath[archive].ID, byPath[wafArchive].ID, byPath[custom].ID}
	result, err := ApplyCleanup(options, false, nil, selected)
	if err != nil || result.Cleared != 4 || result.Skipped != 1 || len(result.Errors) != 0 {
		t.Fatalf("cleanup result %+v, error %v", result, err)
	}
	for _, path := range []string{archive, wafArchive} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("archive %s still present: %v", path, err)
		}
	}
	if _, err := writer.WriteString("after cleanup\n"); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(live); err != nil || string(got) != "after cleanup\n" {
		t.Fatalf("open log writer no longer works: %q %v", got, err)
	}
	if st, err := os.Stat(custom); err != nil || st.Size() != 0 {
		t.Fatalf("selected custom log was not cleared: %v %v", st, err)
	}
	for _, path := range []string{rotatedLive, dataArchive, unrelatedWAF, unrelated, audit, filtered} {
		if contents, err := os.ReadFile(path); err != nil || string(contents) != "fixture\n" {
			t.Errorf("unselected file was modified: %s", path)
		}
	}
}
