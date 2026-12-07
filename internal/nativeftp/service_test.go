package nativeftp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSettingsRoundTrip(t *testing.T) {
	t.Setenv("KP_DATA_DIR", t.TempDir())
	want := Defaults()
	want.Port = 2121
	want.PassiveIP = "192.0.2.10"
	if err := os.MkdirAll(filepath.Dir(ConfigPath()), 0o755); err != nil {
		t.Fatal(err)
	}
	generated := configText(root(), want)
	if err := os.WriteFile(ConfigPath(), []byte(generated), 0o600); err != nil {
		t.Fatal(err)
	}
	got, content, err := ReadSettings()
	if err != nil || got != want || content != generated {
		t.Fatalf("configuration did not round-trip: %+v %v", got, err)
	}
	for _, directive := range []string{"ChrootEveryone yes", "NoAnonymous yes", "TLS 3", "PureDB "} {
		if !strings.Contains(content, directive) {
			t.Errorf("missing %s", directive)
		}
	}
	got.Port = got.PassiveFirst
	if err := got.Validate(); err == nil {
		t.Fatal("accepted overlapping control and passive ports")
	}
	got = want
	got.PassiveLast = got.PassiveFirst + 1
	if err := got.Validate(); err == nil {
		t.Fatal("accepted too few passive ports for the requested connection limit")
	}
}
