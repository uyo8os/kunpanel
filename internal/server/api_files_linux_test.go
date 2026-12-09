package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"

	"kunpanel/internal/nativephp"
	"kunpanel/internal/websites"
)

func TestGlobalFileSaveUsesSiteAccount(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("changing test-file ownership needs root")
	}
	dir := t.TempDir()
	t.Setenv("KP_DATA_DIR", dir)
	for _, parent := range []string{filepath.Dir(dir), dir} {
		if err := os.Chmod(parent, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	root := filepath.Join(dir, "websites", "roots", "example.test")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	site := websites.Site{
		ID: "site_test", Domain: "example.test", Alias: "example.test", Root: root,
		Type: "php", PhpKey: "php85", PHPMode: "native", FpmPass: "unix:" + nativephp.Socket("8.5"),
	}
	payload, err := json.Marshal([]websites.Site{site})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "websites", "sites.json"), payload, 0o600); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "index.php")
	payload, err = json.Marshal(map[string]string{"path": file, "content": "<?php echo 1;"})
	if err != nil {
		t.Fatal(err)
	}
	res := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/files/save", bytes.NewReader(payload))
	new(Server).handleFileSave(res, req)
	info, err := os.Stat(file)
	if res.Code != http.StatusOK || err != nil {
		t.Fatalf("saving under the global file entry failed: %d %s %v", res.Code, res.Body.String(), err)
	}
	account, err := user.Lookup("nobody")
	if err != nil {
		t.Fatal(err)
	}
	stat := info.Sys().(*syscall.Stat_t)
	if strconv.FormatUint(uint64(stat.Uid), 10) != account.Uid || strconv.FormatUint(uint64(stat.Gid), 10) != account.Gid {
		t.Fatalf("new website file belongs to %d:%d, wanted %s:%s", stat.Uid, stat.Gid, account.Uid, account.Gid)
	}
}
