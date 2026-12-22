package server

import (
	"archive/zip"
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

func TestExtractZipInCurrentDirectory(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("KP_DATA_DIR", dir)
	if err := os.Mkdir(filepath.Join(dir, "dist"), 0755); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(dir, "dist.zip")
	extract := func(entries ...string) *httptest.ResponseRecorder {
		t.Helper()
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for _, path := range entries {
			w, err := zw.Create(path)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := w.Write([]byte(path)); err != nil {
				t.Fatal(err)
			}
		}
		if err := zw.Close(); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, buf.Bytes(), 0644); err != nil {
			t.Fatal(err)
		}
		body, _ := json.Marshal(fileOpReq{Src: name})
		req := httptest.NewRequest(http.MethodPost, "/api/v1/files/extract", bytes.NewReader(body))
		res := httptest.NewRecorder()
		new(Server).handleFileExtract(res, req)
		if data, err := os.ReadFile(name); err != nil || !bytes.Equal(data, buf.Bytes()) {
			t.Fatalf("archive changed: %v", err)
		}
		return res
	}
	entries := []string{"index.html", "dist/assets/app.js", "dist/中文.css"}
	if res := extract(entries...); res.Code != http.StatusOK || !bytes.Contains(res.Body.Bytes(), []byte(`"dest":"`+dir+`"`)) {
		t.Fatalf("extract failed: %s", res.Body.String())
	}
	for _, path := range entries {
		if data, err := os.ReadFile(filepath.Join(dir, path)); err != nil || string(data) != path {
			t.Fatalf("%s: %q, %v", path, data, err)
		}
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"dist/中文.css", "dist.zip", "link/file", "../outside"} {
		if res := extract("a.txt", path); res.Code == http.StatusOK {
			t.Fatalf("accepted conflict or unsafe entry %s", path)
		}
	}
	for _, pattern := range []string{"dist_extracted", "a.txt", ".kunpanel-stage-*"} {
		if matches, err := filepath.Glob(filepath.Join(dir, pattern)); err != nil || len(matches) != 0 {
			t.Fatalf("unexpected files: %v, %v", matches, err)
		}
	}
}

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
