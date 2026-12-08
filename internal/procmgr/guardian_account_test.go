package procmgr

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSupervisorAccountValidation(t *testing.T) {
	passwd := "root:x:0:0:root:/root:/bin/sh\n" +
		SupervisorUser + ":x:991:992:" + supervisorComment + ":" + supervisorHome + ":/usr/sbin/nologin\n"
	group := SupervisorUser + ":x:992:\n"
	shadow := SupervisorUser + ":!:20000::::::\n"
	for _, tc := range []struct {
		name, passwd, group, shadow, gids string
		ready, conflict                   bool
	}{
		{"managed", passwd, group, shadow, "992\n", true, false},
		{"missing", "root:x:0:0:root:/root:/bin/sh\n", group, shadow, "", false, false},
		{"root UID", strings.Replace(passwd, ":991:", ":0:", 1), group, shadow, "992", false, true},
		{"shared UID", passwd + "other:x:991:993::/:/bin/false\n", group, shadow, "992", false, true},
		{"unmanaged", strings.Replace(passwd, supervisorComment, "preexisting user", 1), group, shadow, "992", false, true},
		{"login shell", strings.Replace(passwd, "/usr/sbin/nologin", "/bin/sh", 1), group, shadow, "992", false, true},
		{"shared group", passwd, group + "other:x:992:\n", shadow, "992", false, true},
		{"unlocked", passwd, group, strings.Replace(shadow, ":!:", ":passwordhash:", 1), "992", false, true},
		{"supplementary groups", passwd, group, shadow, "992 27", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for file, contents := range map[string]string{"passwd": tc.passwd, "group": tc.group, "shadow": tc.shadow} {
				if err := os.WriteFile(filepath.Join(dir, file), []byte(contents), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			run := func(_ time.Duration, program string, args ...string) (string, error) {
				if program != "id" || len(args) != 2 || args[1] != SupervisorUser {
					t.Fatalf("unexpected identity lookup: %s %v", program, args)
				}
				if args[0] == "-u" {
					return "991\n", nil
				}
				return tc.gids, nil
			}
			ready, err := verifySupervisorAccount(dir, run)
			if ready != tc.ready || (err != nil) != tc.conflict {
				t.Fatalf("ready=%t, error=%v", ready, err)
			}
		})
	}
}

func TestSupervisorUnitsRestrictPrivilegeGain(t *testing.T) {
	cfg := GuardConfig{Name: "worker", User: SupervisorUser, ProcessCount: 2}
	for _, worker := range []bool{false, true} {
		unit := string(guardUnitText(cfg, worker))
		if !strings.Contains(unit, "Group="+SupervisorUser+"\nNoNewPrivileges=yes\n") {
			t.Fatal("dedicated account unit missing privilege restrictions")
		}
	}
}
