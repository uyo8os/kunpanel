package procmgr

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGuardUnitKeepsShellArgumentsAndRunUser(t *testing.T) {
	cfg := GuardConfig{
		Name: "queue-worker", User: "www-data", Directory: "/srv/app new%name",
		Command: `printf '%s\n' "$HOME"; exec /usr/bin/python3 worker.py`,
		Note:    "队列任务", RestartOnFailure: true, ProcessCount: 1,
	}
	unit := guardUnitText(cfg, false)
	for _, want := range []string{
		"User=www-data\n", "Restart=on-failure\n", "KillMode=control-group\n",
		`ExecStart=:/bin/sh -c "cd \"$1\" && exec /bin/sh -c \"$2\"" sh "/srv/app new%%name" "printf '%%s\\n' \"$HOME\"; exec /usr/bin/python3 worker.py"`,
	} {
		if !bytes.Contains(unit, []byte(want)) {
			t.Fatalf("unit is missing %q", want)
		}
	}
	g := &Guardian{dir: t.TempDir()}
	if err := os.WriteFile(g.path(cfg.Name), unit, 0o600); err != nil {
		t.Fatal(err)
	}
	got, _, err := g.read(cfg.Name)
	if err != nil || got != cfg {
		t.Fatalf("guard configuration did not round trip: %v", err)
	}
}

func TestGuardLegacyCountAndMultiInstanceUnits(t *testing.T) {
	g := &Guardian{dir: t.TempDir()}
	const name = "worker"
	legacy := guardMarker + `{"name":"worker","user":"nobody","directory":"/","command":"sleep 60"}` + "\n"
	if err := os.WriteFile(g.path(name), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := g.read(name)
	if err != nil || cfg.ProcessCount != 1 {
		t.Fatalf("legacy guard count = %d: %v", cfg.ProcessCount, err)
	}
	cfg.ProcessCount = 3
	primary := guardUnitText(cfg, false)
	worker := guardUnitText(cfg, true)
	wants := "Wants=kunpanel-guard-worker@2.service kunpanel-guard-worker@3.service\n"
	if !bytes.Contains(primary, []byte(wants)) || !bytes.Contains(primary, []byte("WantedBy=multi-user.target")) {
		t.Fatal("primary unit did not include all workers at boot")
	}
	if bytes.Contains(worker, []byte("Wants=")) || bytes.Contains(worker, []byte("[Install]")) {
		t.Fatal("worker template must be started through the primary or its instance name")
	}
}

func TestGuardRejectsUnmanagedServices(t *testing.T) {
	g := &Guardian{dir: t.TempDir(), run: func(args ...string) (string, error) {
		t.Fatalf("unmanaged unit reached systemctl: %v", args)
		return "", nil
	}}
	for _, name := range []string{"other", "../sshd"} {
		if name == "other" {
			if err := os.WriteFile(g.path(name), []byte("[Service]\nExecStart=/bin/true\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if g.Action(name, "stop") == nil || g.Delete(name) == nil {
			t.Fatalf("accepted unmanaged service %s", name)
		}
	}
	stats, err := g.List()
	if err != nil || len(stats) != 0 {
		t.Fatalf("unmanaged unit listed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(g.dir, guardUnit("other"))); err != nil {
		t.Fatal(err)
	}
	if _, _, err := g.read("other"); err == nil || !strings.Contains(err.Error(), "不由面板管理") {
		t.Fatalf("unexpected unmanaged unit error: %v", err)
	}
}
