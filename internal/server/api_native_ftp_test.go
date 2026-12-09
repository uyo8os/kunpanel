package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"kunpanel/internal/nativeftp"
)

func TestFTPTransferLogFiltersTheAccountField(t *testing.T) {
	t.Setenv("KP_DATA_DIR", t.TempDir())
	path := nativeftp.TransfersPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	const own = "100 session web_user 127.0.0.1 U 100 1 project index.php"
	body := own + "\n101 session web_user2 127.0.0.1 D 20 1 web_user download.php\n"
	body += strings.Repeat("102 session other 127.0.0.1 D 20 1 unrelated.txt\n", 210)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	content, err := ftpTransferLog("web_user")
	if err != nil || content != own {
		t.Fatalf("incorrect per-account filtering: %q %v", content, err)
	}
}
