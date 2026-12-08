package websites

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDeploymentChecksProjectFiles(t *testing.T) {
	root := t.TempDir()
	site := Site{Root: root, RunDir: "public", DeployProfile: "v2board"}
	if err := validateDeploymentFiles(site); err == nil || !strings.Contains(err.Error(), "public") {
		t.Fatalf("missing web root was not reported: %v", err)
	}
	writeDeploymentFixture(t, root, "public/index.php")
	if err := validateDeploymentFiles(site); err == nil || !strings.Contains(err.Error(), "vendor/autoload.php") {
		t.Fatalf("missing dependency was not reported: %v", err)
	}
	writeDeploymentFixture(t, root, "vendor/autoload.php")
	if err := validateDeploymentFiles(site); err == nil || !strings.Contains(err.Error(), ".env") {
		t.Fatalf("missing environment was not reported: %v", err)
	}
	writeDeploymentFixture(t, root, ".env")
	if err := validateDeploymentFiles(site); err != nil {
		t.Fatal(err)
	}
	for _, runDir := range []string{"", "../outside", filepath.Join(root, "public")} {
		site.RunDir = runDir
		if err := validateDeploymentFiles(site); err == nil {
			t.Errorf("accepted unsafe run directory %q", runDir)
		}
	}
}

func writeDeploymentFixture(t *testing.T, root, name string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("fixture"), 0o644); err != nil {
		t.Fatal(err)
	}
}
