package websites

import (
	"fmt"
	"os"
	"path/filepath"

	"kunpanel/internal/nativephp"
	"kunpanel/internal/procmgr"
)

type SiteRuntime struct {
	Directory string `json:"directory"`
	User      string `json:"user"`
	PHP       string `json:"php"`
}

func NativeSiteRuntime(site Site) (SiteRuntime, error) {
	if site.Type != "php" || site.PHPMode != "native" {
		return SiteRuntime{}, fmt.Errorf("站点终端和队列守护需要原生 PHP 站点")
	}
	minor, err := sitePHPMinor(site)
	if err != nil {
		return SiteRuntime{}, err
	}
	username, err := nativephp.WorkerUser(minor)
	if err != nil {
		return SiteRuntime{}, err
	}
	if info, err := os.Stat(site.Root); err != nil || !info.IsDir() {
		return SiteRuntime{}, fmt.Errorf("网站目录不可用：%s", site.Root)
	}
	if err := checkExistingNativePHPSiteDirectory(site.Root, username); err != nil {
		return SiteRuntime{}, err
	}
	php := nativephp.Binary(minor)
	if info, err := os.Stat(php); err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		return SiteRuntime{}, fmt.Errorf("PHP %s CLI 不可用，请检查应用安装", minor)
	}
	return SiteRuntime{Directory: site.Root, User: username, PHP: php}, nil
}

// WithSiteRuntime keeps the binding stable while a queue definition is saved.
func WithSiteRuntime(id string, use func(SiteRuntime) error) error {
	mu.Lock()
	defer mu.Unlock()
	load()
	for _, site := range list {
		if site.ID == id {
			runtime, err := NativeSiteRuntime(site)
			if err != nil {
				return err
			}
			return use(runtime)
		}
	}
	return fmt.Errorf("站点不存在")
}

func checkSiteHasNoQueues(site Site) error {
	if site.Type != "php" || site.PHPMode != "native" {
		return nil
	}
	linked, err := procmgr.Guards.HasSite(site.ID)
	if err != nil {
		return err
	}
	if linked {
		return fmt.Errorf("站点 %s 仍有队列守护，请先到网站设置删除关联进程", site.Alias)
	}
	return nil
}

func rebindSiteQueues(site Site) error {
	linked, err := procmgr.Guards.HasSite(site.ID)
	if err != nil || !linked {
		return err
	}
	runtime, err := NativeSiteRuntime(site)
	if err != nil {
		return err
	}
	return procmgr.Guards.RebindSite(site.ID, runtime.User, runtime.Directory, filepath.Dir(runtime.PHP))
}
