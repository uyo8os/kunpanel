package remotex

import (
	"os"
	"testing"
)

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
