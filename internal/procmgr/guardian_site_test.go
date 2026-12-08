//go:build linux

package procmgr

import (
	"bytes"
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"testing"
)

func TestRebindSiteQueuesPreservesSettings(t *testing.T) {
	if _, err := user.Lookup("nobody"); err != nil {
		t.Skip(err)
	}
	const site = "site_1"
	name, err := SiteGuardName(site, "horizon")
	if err != nil {
		t.Fatal(err)
	}
	if other, _ := SiteGuardName("site_2", "horizon"); other == name {
		t.Fatal("queue names collide across websites")
	}
	reloads, failReload := 0, false
	g := &Guardian{dir: t.TempDir(), run: func(args ...string) (string, error) {
		if !slices.Equal(args, []string{"daemon-reload"}) {
			t.Fatalf("rebind tried to control a service: %v", args)
		}
		reloads++
		if failReload {
			failReload = false
			return "", errors.New("daemon reload failed")
		}
		return "", nil
	}}
	config := GuardConfig{Name: name, SiteID: site, Label: "horizon", User: "nobody", Directory: t.TempDir(),
		PHPBinDir: "/opt/php/8.4/bin", Command: "exec php artisan horizon", ProcessCount: 2, RestartOnFailure: true}
	primary := guardUnitText(config, false)
	worker := guardUnitText(config, true)
	if err := g.publish(name, guardFiles{primary: primary, worker: worker}, true); err != nil {
		t.Fatal(err)
	}
	if err := g.Action(name, "start", "site_2"); !errors.Is(err, errUnmanaged) {
		t.Fatalf("wrong website acted on queue: %v", err)
	}
	if err := g.Delete(name, "site_2"); !errors.Is(err, errUnmanaged) {
		t.Fatalf("wrong website removed queue: %v", err)
	}
	newRoot := t.TempDir()
	newBin := filepath.Join(newRoot, "PHP 8.5", "bin")
	failReload = true
	if err := g.RebindSite(site, "nobody", newRoot, newBin); err == nil {
		t.Fatal("reload error was lost")
	}
	for path, want := range map[string][]byte{g.path(name): primary, g.workerPath(name): worker} {
		if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, want) {
			t.Fatalf("queue was not restored after reload error: %v", err)
		}
	}
	if err := g.RebindSite(site, "nobody", newRoot, newBin); err != nil {
		t.Fatal(err)
	}
	config.Directory, config.PHPBinDir = newRoot, newBin
	if got, _, err := g.read(name); err != nil || got != config || reloads != 3 {
		t.Fatalf("queue settings changed or new binding was lost: %+v, %v, reloads=%d", got, err, reloads)
	}
	got, workerText, err := readGuardUnit(name, g.workerPath(name), workerMarker)
	if err != nil || got != config || !bytes.Contains(workerText, []byte(newBin)) || !bytes.Contains(workerText, []byte("NoNewPrivileges=yes")) || !bytes.Contains(workerText, []byte("Restart=always")) {
		t.Fatalf("worker template has the wrong runtime: %+v, %v", got, err)
	}
}
