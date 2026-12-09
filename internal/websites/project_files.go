package websites

import (
	"fmt"
	"net/url"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"

	"kunpanel/internal/nativephp"
)

// ProjectFileUser is the owner of new files in a panel-managed website.
func ProjectFileUser(site Site) (string, error) {
	if site.Type == "php" && site.PHPMode == "native" {
		return sitePHPUser(site)
	}
	if site.Type == "static" && runtime.GOOS == "linux" {
		account, err := user.Lookup(nativephp.SharedWorkerUser)
		if err == nil && account.Uid != "0" && account.Gid != "0" {
			return account.Username, nil
		}
	}
	return "", fmt.Errorf("此网站未配置面板网站运行账号")
}

// ProjectSiteAtPath locates the most specific managed website even when the
// administrator reached its directory through the global file manager.
func ProjectSiteAtPath(path string) (Site, bool) {
	if !filepath.IsAbs(path) || runtime.GOOS != "linux" {
		return Site{}, false
	}
	sites, _ := List()
	var match Site
	for _, site := range sites {
		if site.Root == "" || len(site.Root) <= len(match.Root) || !pathWithin(site.Root, path) {
			continue
		}
		match = site
	}
	if match.Type == "php" && match.PHPMode == "native" {
		return match, true
	}
	_, err := ProjectFileUser(match)
	return match, match.ID != "" && err == nil
}

type ProjectGitSource struct {
	URL string `json:"url"`
	Ref string `json:"ref"`
}

func (s *ProjectGitSource) Validate() error {
	s.URL = strings.TrimSpace(s.URL)
	s.Ref = strings.TrimSpace(s.Ref)
	u, err := url.Parse(s.URL)
	if err != nil || len(s.URL) > 2048 || u.Scheme != "https" || u.Hostname() == "" || u.Path == "" ||
		u.Path == "/" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.ContainsAny(s.URL, "\r\n\t\\") {
		return fmt.Errorf("请输入不含凭据或查询参数的 HTTPS Git 仓库地址")
	}
	if len(s.Ref) > 256 || strings.HasPrefix(s.Ref, "-") || strings.ContainsAny(s.Ref, " \t\r\n\x00") {
		return fmt.Errorf("请输入有效的分支或标签名称")
	}
	return nil
}
