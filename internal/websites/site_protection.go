package websites

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"kunpanel/internal/nativenginx"
	"kunpanel/internal/util"
)

// EnsureNativeSiteProtection adds the rule to existing vhosts in place.
func EnsureNativeSiteProtection() error {
	if !nativenginx.Installed() {
		return nil
	}
	mu.Lock()
	defer mu.Unlock()
	load()
	type change struct {
		path    string
		content []byte
		mode    os.FileMode
	}
	var originals []change
	rollback := func(cause error) error {
		for _, old := range originals {
			cause = errors.Join(cause, util.AtomicWrite(old.path, old.content, old.mode))
		}
		return cause
	}
	for _, site := range list {
		if !site.Enabled || site.Type == "proxy" {
			continue
		}
		path := filepath.Join(confDir(), site.ID+".conf")
		stat, err := os.Lstat(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return rollback(err)
		}
		if !stat.Mode().IsRegular() {
			return rollback(fmt.Errorf("站点配置不是普通文件：%s", site.Alias))
		}
		old, err := os.ReadFile(path)
		if err != nil {
			return rollback(err)
		}
		next, err := nativenginx.ProtectSiteFiles(string(old))
		if err != nil {
			return rollback(fmt.Errorf("%s 的站点保护更新失败：%w", site.Alias, err))
		}
		if next == string(old) {
			continue
		}
		if err := util.AtomicWriteString(path, next, stat.Mode().Perm()); err != nil {
			return rollback(err)
		}
		originals = append(originals, change{path, old, stat.Mode().Perm()})
	}
	if len(originals) == 0 {
		return nil
	}
	if nativenginx.Status() == "running" {
		if err := Reload(); err != nil {
			return errors.Join(rollback(err), Reload())
		}
	} else if _, err := util.RunWithTimeout(20*time.Second, ManagedNginxBinary(), "-p", managedNginxPrefix()+string(filepath.Separator), "-c", managedNginxConfig(), "-t"); err != nil {
		return rollback(err)
	}
	return nil
}
