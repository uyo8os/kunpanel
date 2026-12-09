package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os/user"
	"slices"
	"testing"

	"kunpanel/internal/cronx"
)

func TestCronShellOptionsPersist(t *testing.T) {
	if err := cronx.CheckShellUserSupport(); err != nil {
		t.Skip(err)
	}
	if _, err := user.Lookup("nobody"); err != nil {
		t.Skip("nobody is unavailable")
	}
	t.Setenv("KP_DATA_DIR", t.TempDir())
	s := &Server{}
	send := func(handler http.HandlerFunc, method string, body any) *httptest.ResponseRecorder {
		t.Helper()
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		res := httptest.NewRecorder()
		handler(res, httptest.NewRequest(method, "/api/v1/crons", bytes.NewReader(data)))
		if res.Code != http.StatusOK {
			t.Fatalf("%s failed: %d %s", method, res.Code, res.Body.String())
		}
		return res
	}
	usersReply := send(s.handleCronUsers, http.MethodGet, nil)
	var accounts struct {
		Data []string `json:"data"`
	}
	if err := json.Unmarshal(usersReply.Body.Bytes(), &accounts); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(accounts.Data, "nobody") {
		t.Fatalf("local execution accounts did not include nobody: %v", accounts.Data)
	}
	directory := t.TempDir()
	req := map[string]any{"name": "site script", "type": "shell", "spec": "* * * * *", "command": "id -un",
		"run_user": "nobody", "work_dir": directory, "enabled": true}
	added := send(s.handleCronAdd, http.MethodPost, req)
	var resp struct {
		Data cronx.Job `json:"data"`
	}
	if err := json.Unmarshal(added.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	assertOptions := func(account, dir string) {
		t.Helper()
		job, exists := cronx.Get(resp.Data.ID)
		if !exists || job.RunUser != account || job.WorkDir != dir {
			t.Fatalf("got user %q and directory %q, want %q and %q", job.RunUser, job.WorkDir, account, dir)
		}
	}
	assertOptions("nobody", directory)

	req["id"] = resp.Data.ID
	delete(req, "run_user")
	delete(req, "work_dir")
	req["name"] = "edited site script"
	send(s.handleCronUpdate, http.MethodPut, req)
	assertOptions("nobody", directory)

	req["run_user"], req["work_dir"] = "root", ""
	send(s.handleCronUpdate, http.MethodPut, req)
	assertOptions("root", "")

	req["run_user"] = ""
	send(s.handleCronUpdate, http.MethodPut, req)
	assertOptions("", "")
}
