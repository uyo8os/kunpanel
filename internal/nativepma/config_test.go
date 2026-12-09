package nativepma

import (
	"os"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

func TestAccessPasswordReadAndRotate(t *testing.T) {
	t.Setenv("KP_DATA_DIR", t.TempDir())
	if err := os.MkdirAll(root(), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(entry string) {
		t.Helper()
		if err := os.WriteFile(accessFile(), []byte(entry), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	write(AccessUser + ":legacy-hash\n")
	if got, err := AccessPassword(); err != nil || got != "" {
		t.Fatal("legacy credential should remain usable without a saved password")
	}
	if _, err := os.Stat(accessPasswordKey()); !os.IsNotExist(err) {
		t.Fatal("reading a legacy entry should not create an encryption key")
	}
	var lastHash, oldComment string
	for _, password := range []string{"initial-password", "rotated <&> 密码"} {
		entry, err := accessPasswordEntry(password)
		if err != nil {
			t.Fatal(err)
		}
		fields := strings.SplitN(strings.TrimSuffix(entry, "\n"), ":", 3)
		if len(fields) != 3 || fields[0] != AccessUser || strings.Contains(entry, password) {
			t.Fatal("expected an htpasswd entry with a bcrypt hash and encrypted comment")
		}
		if err := bcrypt.CompareHashAndPassword([]byte(fields[1]), []byte(password)); err != nil {
			t.Fatal("bcrypt authentication failed", err)
		}
		write(entry)
		if got, err := AccessPassword(); err != nil || got != password {
			t.Fatal("saved password did not match the active credential", err)
		}
		lastHash = fields[1]
		if oldComment == "" {
			oldComment = fields[2]
		}
	}
	write(AccessUser + ":" + lastHash + ":" + oldComment + "\n")
	if _, err := AccessPassword(); err == nil {
		t.Fatal("accepted ciphertext for an earlier password hash")
	}
}

func TestDatabaseSelectionRetainsServerIdentifiers(t *testing.T) {
	t.Setenv("KP_DATA_DIR", t.TempDir())
	s := Settings{Host: "panel.example.test", Port: 8082, PHP: "8.4"}
	native := Database{Key: "mysql-native", Name: "Native MySQL", Port: 3308}
	maria := Database{Key: "mariadb", Name: "MariaDB", Port: 3307}
	for _, dbs := range [][]Database{{native, maria}, {maria}} {
		contents := phpConfig(s, dbs, make([]byte, 32))
		for _, want := range []string{
			"$cfg['Servers'][3]['port'] = 3307;",
			"$cfg['Servers'][3]['auth_type'] = 'cookie';",
			"$cfg['AllowArbitraryServer'] = false;",
		} {
			if !strings.Contains(contents, want) {
				t.Fatalf("generated config missing %q", want)
			}
		}
		if len(dbs) == 1 && !strings.Contains(contents, "$cfg['ServerDefault'] = 3;") {
			t.Fatal("MariaDB was not selected as the default after removing MySQL")
		}
	}
}

func TestNginxRoutesJavaScriptMessagesToPHP(t *testing.T) {
	t.Setenv("KP_DATA_DIR", t.TempDir())
	conf := nginxConfig(Settings{Host: "panel.example.test", Port: 8082})
	_, after, found := strings.Cut(conf, "location = /js/messages.php {")
	if !found {
		t.Fatal("missing exact location for phpMyAdmin JavaScript messages")
	}
	location, _, found := strings.Cut(after, "\n    }")
	if !found {
		t.Fatal("unclosed location for phpMyAdmin JavaScript messages")
	}
	for _, want := range []string{
		"try_files $uri =404;",
		"fastcgi_param SCRIPT_FILENAME $document_root/js/messages.php;",
		"fastcgi_pass ",
	} {
		if !strings.Contains(location, want) {
			t.Errorf("message script location missing %q", want)
		}
	}
}

func TestPanelAndPublicListeners(t *testing.T) {
	t.Setenv("KP_DATA_DIR", t.TempDir())
	s := Settings{Host: "panel.example.test", Port: 8082, PanelOnly: true}
	private := nginxConfig(s)
	for _, directive := range []string{"listen ", "unix:", "KUNPANEL_PMA_ACCOUNT $http_x_kunpanel_pma_account", "location = /js/messages.php"} {
		if !strings.Contains(private, directive) {
			t.Fatalf("private vhost missing %q", directive)
		}
	}
	if strings.Count(private, "listen ") != 1 || strings.Contains(private, "auth_basic") || strings.Contains(private, ":8082") {
		t.Fatal("panel-only mode includes a public listener or public authentication")
	}
	s.PanelOnly = false
	both := nginxConfig(s)
	public := strings.TrimPrefix(both, private)
	if public == both || !strings.Contains(public, "listen 0.0.0.0:8082 ssl;") || !strings.Contains(public, "auth_basic_user_file ") ||
		strings.Contains(public, "KUNPANEL_PMA_ACCOUNT") || !strings.Contains(public, "location = /js/messages.php") {
		t.Fatal("public HTTPS listener is missing or accepts panel credentials")
	}
}
