package plugins

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestApacheWafRulesUseConfiguredAddressesAndMode(t *testing.T) {
	settings := WafSettings{
		IpWhite:     []string{"192.0.2.4", `^192\.0\.2\.5$`},
		IpBlack:     []string{"2001:db8:1::/64"},
		RuleGroups:  map[string]bool{"sensitive": false},
		Http10Block: true,
		CustomRules: []CustomRule{{Pattern: "synthetic", Label: "team's rule"}},
	}
	rules := GenerateApacheWafConf(settings)
	for _, fragment := range []string{
		`"@ipMatch 192.0.2.4"`,
		`"@rx (?i)^192\.0\.2\.5$"`,
		`"@ipMatch 2001:db8:1::/64"`, "ctl:ruleEngine=Off",
		"msg:'IP blacklisted'", "status:403,msg:'http 1.0'",
		"SecRequestBodyAccess On", "team’s rule",
	} {
		if !strings.Contains(rules, fragment) {
			t.Errorf("missing Apache rule fragment %q", fragment)
		}
	}
	if strings.Contains(rules, "sensitive file") {
		t.Fatal("disabled sensitive file protection was still written")
	}
	if apacheWafEngine("alert", true) != "DetectionOnly" || apacheWafEngine("monitor", true) != "DetectionOnly" ||
		apacheWafEngine("block", true) != "On" || apacheWafEngine("block", false) != "Off" {
		t.Fatal("Apache rule mode did not follow WAF settings")
	}
}

func TestApacheWafRuleUpdateRollsBack(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a POSIX Apache control fixture")
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("requires a POSIX shell")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "kunwaf.conf")
	if err := os.WriteFile(path, []byte("previous"), 0o644); err != nil {
		t.Fatal(err)
	}
	fake := `#!/bin/sh
if [ "$1" = "$FAIL_STEP" ]; then exit 1; fi
exit 0
`
	if err := os.WriteFile(filepath.Join(dir, "apache2ctl"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, failStep := range []string{"-t", "-k", ""} {
		cmd := exec.Command(sh, "-c", apacheWafApplyScript, "sh", dir)
		cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "FAIL_STEP="+failStep)
		cmd.Stdin = strings.NewReader("candidate")
		out, err := cmd.CombinedOutput()
		if (err != nil) != (failStep != "") {
			t.Fatalf("update with failure at %q: %s (%v)", failStep, out, err)
		}
		want := "previous"
		if failStep == "" {
			want = "candidate"
		}
		if data, err := os.ReadFile(path); err != nil || string(data) != want {
			t.Fatalf("configuration after %q = %q, %v, want %q", failStep, data, err, want)
		}
	}
}
