package procmgr

import (
	"crypto/sha256"
	"errors"
	"fmt"
)

func SiteGuardName(site, label string) (string, error) {
	if len(label) > 30 || !guardName.MatchString(label) {
		return "", fmt.Errorf("队列名称须为 1 到 30 个字母、数字、下划线或连字符，并以字母或数字开头")
	}
	id := sha256.Sum256([]byte(site))
	return fmt.Sprintf("site-%x-%s", id[:6], label), nil
}

func (g *Guardian) HasSite(site string) (bool, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	configs, err := g.configs(site)
	return len(configs) > 0, err
}

// RebindSite updates the runtime for the next start without interrupting a
// running worker. Queue settings, boot links and service names are preserved.
func (g *Guardian) RebindSite(site, user, directory, phpBinDir string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	configs, err := g.configs(site)
	if err != nil {
		return err
	}
	type change struct {
		name string
		old  guardFiles
		next guardFiles
	}
	var changes []change
	for _, entry := range configs {
		cfg := entry.GuardConfig
		if cfg.User == user && cfg.Directory == directory && cfg.PHPBinDir == phpBinDir {
			continue
		}
		_, primary, err := g.read(cfg.Name)
		if err != nil {
			return err
		}
		worker, err := g.previousWorker(cfg.Name, cfg.ProcessCount, false)
		if err != nil {
			return err
		}
		cfg.User, cfg.Directory, cfg.PHPBinDir = user, directory, phpBinDir
		if err := cfg.validate(); err != nil {
			return err
		}
		next := guardFiles{primary: guardUnitText(cfg, false)}
		if worker != nil {
			next.worker = guardUnitText(cfg, true)
		}
		changes = append(changes, change{cfg.Name, guardFiles{primary: primary, worker: worker}, next})
	}
	if len(changes) == 0 {
		return nil
	}
	rollback := func(applied []change, cause error) error {
		for _, entry := range applied {
			cause = errors.Join(cause, g.publish(entry.name, entry.old, entry.old.worker != nil))
		}
		_, reloadErr := g.run("daemon-reload")
		return errors.Join(cause, reloadErr)
	}
	for i, entry := range changes {
		if err := g.publish(entry.name, entry.next, entry.next.worker != nil); err != nil {
			return rollback(changes[:i+1], err)
		}
	}
	if _, err := g.run("daemon-reload"); err != nil {
		return rollback(changes, err)
	}
	return nil
}
