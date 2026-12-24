package server

import (
	"encoding/json"
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"kunpanel/internal/dbmgr"
)

func TestDbBackupListFiltersByExactDatabase(t *testing.T) {
	t.Setenv("KP_DATA_DIR", t.TempDir())
	const key = "mysql-native"
	const latest = key + "_example_20261224_150652.664376432.sql.gz"
	const earlier = key + "_example_20261224_140652.sql.gz"
	dir := filepath.Join(os.Getenv("KP_DATA_DIR"), "backups", "db")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{latest, earlier, key + "_example_test_20261224_120000.sql.gz"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("dump"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/db/"+key+"/backups?database=example", nil)
	req.SetPathValue("key", key)
	res := httptest.NewRecorder()
	(&Server{}).handleDbBackupList(res, req)
	var result struct {
		Data []dbmgr.BackupInfo
	}
	if err := json.Unmarshal(res.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Data) != 2 || result.Data[0].File != latest || result.Data[1].File != earlier {
		t.Fatalf("unexpected backup list: %s", res.Body)
	}
}

func TestDbBackupDownloadPreservesFilename(t *testing.T) {
	t.Setenv("KP_DATA_DIR", t.TempDir())
	const key = "mysql-native"
	const name = key + "_example_20261209_023858.888224575.sql.gz"
	const contents = "backup test contents"
	path, err := dbmgr.BackupPath(key, name)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/db/"+key+"/backups/download?file="+url.QueryEscape(name), nil)
	req.SetPathValue("key", key)
	res := httptest.NewRecorder()
	(&Server{}).handleDbBackupDownload(res, req)
	if res.Code != http.StatusOK || res.Body.String() != contents {
		t.Fatalf("unexpected backup response status %d and body %q", res.Code, res.Body.String())
	}
	disposition := res.Header().Get("Content-Disposition")
	kind, params, err := mime.ParseMediaType(disposition)
	if err != nil || kind != "attachment" || params["filename"] != name {
		t.Fatalf("Content-Disposition = %q, want attachment with filename %q", disposition, name)
	}
}
