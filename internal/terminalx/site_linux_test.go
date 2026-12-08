//go:build linux

package terminalx

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestSiteShellUsesSiteAccountAndPHP(t *testing.T) {
	if !SiteTerminalAvailable() {
		t.Skip("requires root to drop privileges")
	}
	account, err := user.Lookup("nobody")
	if err != nil {
		t.Skip(err)
	}
	root := t.TempDir()
	for _, path := range []string{filepath.Dir(root), root} {
		if err := os.Chmod(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	bin := filepath.Join(root, "PHP branch", "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	php := filepath.Join(bin, "php")
	if err := os.WriteFile(php, []byte("#!/bin/sh\nprintf 'site PHP\\n'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KP_TERMINAL_TEST_SECRET", "should-not-be-inherited")
	cmd, err := siteShell(root, account.Username, php)
	if err != nil {
		t.Fatal(err)
	}
	cmd.Args = []string{"/bin/sh", "-c", `pwd; id -u; command -v php; php; printf '%s\n' "${KP_TERMINAL_TEST_SECRET-unset}"`}
	out, err := cmd.CombinedOutput()
	if want := strings.Join([]string{root, account.Uid, php, "site PHP", "unset", ""}, "\n"); err != nil || string(out) != want {
		t.Fatalf("unexpected execution environment: %q, %v", out, err)
	}
	if _, err := siteShell(root, "root", php); err == nil {
		t.Fatal("root accepted as a website user")
	}

	t.Setenv("KP_DATA_DIR", t.TempDir())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		HandleSite(w, r, "site_test", root, account.Username, php)
	}))
	defer server.Close()
	conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	if err := conn.WriteJSON(wsMessage{T: "i", D: base64.StdEncoding.EncodeToString([]byte("php; exit\r"))}); err != nil {
		t.Fatal(err)
	}
	var output strings.Builder
	for !strings.Contains(output.String(), "site PHP\r\n") {
		var message wsMessage
		if err := conn.ReadJSON(&message); err != nil {
			t.Fatalf("PTY exited without using the site's PHP: %q, %v", output.String(), err)
		}
		chunk, err := base64.StdEncoding.DecodeString(message.D)
		if err != nil {
			t.Fatal(err)
		}
		output.Write(chunk)
	}
}
