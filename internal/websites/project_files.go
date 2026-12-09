package websites

import (
	"fmt"
	"net/url"
	"strings"
)

// ProjectFileUser is the owner of files deployed through a native PHP site.
func ProjectFileUser(site Site) (string, error) {
	if site.Type != "php" || site.PHPMode != "native" {
		return "", fmt.Errorf("站点文件权限管理适用于原生 PHP 站点")
	}
	return sitePHPUser(site)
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
