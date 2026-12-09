package server

import (
	"mime"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"kunpanel/internal/dbmgr"
)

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
