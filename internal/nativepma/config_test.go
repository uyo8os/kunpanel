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
