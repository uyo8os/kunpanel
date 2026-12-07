package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"kunpanel/internal/authx"
	"kunpanel/internal/config"
)

func TestMySQLRootPasswordRead(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("KP_DATA_DIR", dir)
	const mysqlPassword = `MySQL \ " 密码`
	write := func(path, contents string) {
		t.Helper()
		path = filepath.Join(dir, path)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("apps/instances.json", `[{"key":"mysql-native","install_mode":"native"}]`)
	write("native/mysql/client.cnf", fmt.Sprintf("[client]\nuser=root\npassword=%q\n", mysqlPassword))
	const mysqlURL = "/api/v1/db/mysql-native/root-password"

	cfg := &config.Config{Username: "admin", JWTSecret: "test-only-secret"}
	previous := config.M
	config.M = &config.Manager{Cfg: cfg}
	t.Cleanup(func() { config.M = previous })
	token := authx.NewToken(cfg.JWTSecret, cfg.Username, time.Minute)
	s := &Server{mux: http.NewServeMux()}
	s.registerAPI()

	get := func(path string, signedIn bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", path, nil)
		if signedIn {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res := httptest.NewRecorder()
		s.mux.ServeHTTP(res, req)
		return res
	}
	check := func(path, want string) {
		t.Helper()
		res := get(path, true)
		var body struct {
			Data struct {
				Password string `json:"password"`
			} `json:"data"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if res.Code != http.StatusOK || res.Header().Get("Cache-Control") != "no-store" || body.Data.Password != want {
			t.Fatalf("%s returned status %d, unexpected cache header or password", path, res.Code)
		}
	}
	check(mysqlURL, mysqlPassword)
	write("native/mysql/client.cnf", "[client]\nuser=root\npassword=\"new-password\"\n")
	check(mysqlURL, "new-password")
	if res := get(mysqlURL, false); res.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated request returned %d", res.Code)
	}
	if res := get("/api/v1/db/postgresql-native/root-password", true); res.Code != http.StatusBadRequest {
		t.Fatalf("non-MySQL request returned %d", res.Code)
	}
}
