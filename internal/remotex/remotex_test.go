package remotex

import (
	"net"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pkg/sftp"
)

func TestSFTPRetention(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	client.SetDeadline(time.Now().Add(10 * time.Second))
	session := sftp.NewRequestServer(server, sftp.InMemHandler())
	go session.Serve()
	sc, err := sftp.NewClientPipe(client, client)
	if err != nil {
		t.Fatal(err)
	}
	defer sc.Close()
	const dir = "/daily"
	if err := sc.Mkdir(dir); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"backup1", "backup2", "backup3", "backup4", "backup5", "other"} {
		file, err := sc.Create(dir + "/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
	}
	conn := &sftpConn{Client: sc}
	checks := 0
	err = pruneSFTP(conn, dir, func(names []string) ([]string, error) {
		checks++
		slices.Sort(names)
		names = slices.DeleteFunc(names, func(name string) bool { return !strings.HasPrefix(name, "backup") })
		return names[:max(0, len(names)-3)], nil
	})
	if err != nil {
		t.Fatal(err)
	}
	names, err := listSFTP(conn, dir)
	slices.Sort(names)
	if err != nil || checks != 2 || !slices.Equal(names, []string{"backup3", "backup4", "backup5", "other"}) {
		t.Fatalf("retention checks=%d, files=%v, err=%v", checks, names, err)
	}
}

func TestRemoteBackupConfigCompatibility(t *testing.T) {
	t.Setenv("KP_DATA_DIR", t.TempDir())
	const legacy = `{"host":"backup.test","port":22,"user":"backup","password":"test-password","host_key_fingerprint":"SHA256:test-key"}`
	if err := os.WriteFile(cfgPath(), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	c := Get()
	if c.Protocol != SFTP || c.Port != 22 || c.Password != "" || !c.PasswordSet {
		t.Fatalf("legacy configuration did not load safely: %+v", c)
	}
	c.Dir, c.HostKeyFingerprint = "/daily", ""
	if err := Save(c); err != nil {
		t.Fatal(err)
	}
	if full := LoadPlain(); full.Password != "test-password" || full.HostKeyFingerprint != "SHA256:test-key" {
		t.Fatal("saving a directory change discarded SSH credentials")
	}
	c.Protocol, c.Port = FTP, 0
	if err := Save(c); err != nil {
		t.Fatal(err)
	}
	if saved := Get(); saved.Protocol != FTP || saved.Port != 21 || saved.PasswordSet || saved.HostKeyFingerprint != "" {
		t.Fatal("changing to FTP reused credentials from the SFTP destination")
	}
}

func TestFTPRemoteURLs(t *testing.T) {
	for _, tc := range []struct{ dir, name, want string }{
		{".", "", "ftp://[::1]:21/"},
		{"/", "", "ftp://[::1]:21/%2F/"},
		{"/backups/daily run", "a;b.tar.gz", "ftp://[::1]:21/%2Fbackups/daily%20run/a%3Bb.tar.gz"},
		{"daily/run#1", "", "ftp://[::1]:21/daily/run%231/"},
		{"../daily", "", "ftp://[::1]:21/../daily/"},
	} {
		if got := ftpURL(Config{Host: "::1", Port: 21, Dir: tc.dir}, tc.name); got != tc.want {
			t.Errorf("directory %q: got %s, want %s", tc.dir, got, tc.want)
		}
	}
}

func TestFTPSRejectsUntrustedPinFormats(t *testing.T) {
	c := Config{Protocol: FTPS, Host: "backup.test", User: "backup", TLSPublicKeyPin: "/path/to/file"}
	if err := c.validate(); err == nil {
		t.Fatal("allowed a filename as a TLS public key pin")
	}
	c.TLSPublicKeyPin = "sha256//AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	if err := c.validate(); err != nil {
		t.Fatal(err)
	}
}
