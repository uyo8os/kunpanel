package websites

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"kunpanel/internal/appstore"
	"kunpanel/internal/config"
	"kunpanel/internal/nativenginx"
	"kunpanel/internal/nativephp"
	"kunpanel/internal/util"
)

type SiteSettings struct {
	Root          string   `json:"root"`
	RunDir        string   `json:"run_dir"`
	DocumentRoot  string   `json:"document_root"`
	IndexFiles    string   `json:"index_files"`
	DefaultIndex  string   `json:"default_index"`
	HasRunDir     bool     `json:"has_run_dir"`
	RunDirs       []string `json:"run_dirs,omitempty"`
	HasIndex      bool     `json:"has_index"`
	PHPUser       string   `json:"php_user,omitempty"`
	PHPCLI        string   `json:"php_cli,omitempty"`
	PHPLogin      string   `json:"php_login,omitempty"`
	HasPHPBasedir bool     `json:"has_php_basedir"`
	PHPBasedir    bool     `json:"php_open_basedir"`
}

func SiteSettingsFor(s Site) SiteSettings {
	settings := SiteSettings{
		Root: s.Root, RunDir: s.RunDir, DocumentRoot: siteDocumentRoot(s),
		IndexFiles: s.IndexFiles, HasRunDir: s.Type != "proxy",
	}
	if settings.HasRunDir {
		entries, _ := os.ReadDir(s.Root)
		for _, entry := range entries {
			if entry.IsDir() {
				settings.RunDirs = append(settings.RunDirs, entry.Name())
			}
		}
	}
	switch {
	case s.Type == "static":
		settings.DefaultIndex = "index.html index.htm"
	case s.Type == "phpfpm":
		settings.DefaultIndex = "index.html index.htm index.php"
	case s.Type == "php" && s.PHPMode == "native":
		settings.DefaultIndex = "index.php index.html index.htm"
		settings.HasPHPBasedir, settings.PHPBasedir = true, s.PHPOpenBasedir
		if minor, err := sitePHPMinor(s); err == nil {
			if username, err := nativephp.WorkerUser(minor); err == nil {
				settings.PHPUser = username
				settings.PHPCLI = nativephp.Binary(minor)
				settings.PHPLogin = sitePHPLogin(s.Root, username, filepath.Dir(settings.PHPCLI))
			}
		}
	}
	settings.HasIndex = settings.DefaultIndex != ""
	return settings
}

func sitePHPLogin(root, user, binDir string) string {
	quote := func(value string) string {
		return "'" + strings.ReplaceAll(value, "'", `'"'"'`) + "'"
	}
	// The runtime user has no writable home. Give Composer a private directory
	// for this session and keep it outside the website's document root.
	script := `cd "$1" || exit 1; composer_dir=$(mktemp -d) || exit 1; ` +
		`trap 'rm -rf -- "$composer_dir"' EXIT; export COMPOSER_HOME="$composer_dir"; sh -i`
	return "runuser -u " + quote(user) + ` -- env PATH=` + quote(binDir) + `:"$PATH" sh -c ` + quote(script) + " sh " + quote(root)
}

func siteDocumentRoot(s Site) string {
	if s.Type == "proxy" {
		return s.Root
	}
	return filepath.Join(s.Root, s.RunDir)
}

func sitePathArgument(path string) string {
	if strings.ContainsAny(path, " \t\r\n;#{}\\\"'") {
		return strconv.Quote(path)
	}
	return path
}

func phpDirectoryUpstream(base, dir string) string {
	if dir == "" {
		return base
	}
	segments := strings.Split(filepath.ToSlash(dir), "/")
	for i, segment := range segments {
		segments[i] = url.PathEscape(segment)
	}
	return strings.TrimSuffix(base, "/") + "/" + strings.Join(segments, "/") + "/"
}

func siteLogName(domain string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, domain)
}

// SiteLogPath resolves explicit logs only within the gateway's log directory.
func SiteLogPath(site Site, logType string) (string, error) {
	mode := DetectNginx()
	dir := siteNginxLogDir(mode)
	fallback := filepath.Join(dir, reportLogName(site, "", logType))
	explicit := false
	if content, err := os.ReadFile(filepath.Join(confDir(), site.ID+".conf")); err == nil {
		if configured, found, parseErr := nativenginx.SiteLogFile(string(content), site.Domain, logType); parseErr == nil && found {
			if configured == "" {
				return "", nil
			}
			if !filepath.IsAbs(configured) || filepath.Dir(filepath.Clean(configured)) != dir {
				return "", fmt.Errorf("该站点的日志未写入面板管理的日志目录")
			}
			fallback = filepath.Clean(configured)
			explicit = true
		}
	}
	if mode.Mode == "container" {
		dir = filepath.Join(baseDir(), "logs")
		fallback = filepath.Join(dir, filepath.Base(fallback))
	}
	if !explicit {
		if _, err := os.Stat(fallback); os.IsNotExist(err) {
			legacy := filepath.Join(dir, siteLogName(site.Domain)+"."+logType+".log")
			if _, err := os.Stat(legacy); err == nil {
				fallback = legacy
			}
		}
	}
	return fallback, nil
}

var indexName = regexp.MustCompile(`^[a-zA-Z0-9_.-]+$`)

func normalizeSiteIndex(index string) (string, error) {
	files := strings.Fields(index)
	for _, name := range files {
		if name == "." || name == ".." || !indexName.MatchString(name) {
			return "", fmt.Errorf("默认文档须为文件名，可使用字母、数字、点、下划线和连字符")
		}
	}
	index = strings.Join(files, " ")
	if len(index) > 200 {
		return "", fmt.Errorf("默认文档列表过长")
	}
	return index, nil
}

func pathWithin(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func existingSiteDir(path string) (string, error) {
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("目录不可访问: %s (%w)", path, err)
	}
	if !dirExists(real) {
		return "", fmt.Errorf("路径不是目录: %s", path)
	}
	return real, nil
}

func setSiteDirectory(s *Site, root, runDir string) error {
	root = strings.TrimSpace(root)
	runDir = strings.Trim(strings.TrimSpace(runDir), "/")
	if !filepath.IsAbs(root) || strings.ContainsAny(root+runDir, "\r\n\x00$") ||
		filepath.Separator == '/' && strings.ContainsRune(root+runDir, '\\') {
		return fmt.Errorf("请输入有效的网站目录绝对路径和运行子目录")
	}
	if len(root) > 4096 || len(runDir) > 1024 {
		return fmt.Errorf("目录路径过长")
	}
	root = filepath.Clean(root)
	real, err := existingSiteDir(root)
	if err != nil {
		return err
	}
	for _, path := range []string{root, real} {
		if err := validateWebRoot(path); err != nil {
			return err
		}
		for _, protected := range []string{"/bin", "/sbin", "/lib", "/lib64", "/run", "/root"} {
			if pathWithin(protected, path) {
				return fmt.Errorf("网站目录不能位于系统目录中")
			}
		}
	}
	if data, err := filepath.EvalSymlinks(config.DataDir()); err == nil {
		roots, _ := filepath.EvalSymlinks(rootsDir())
		if pathWithin(real, data) || pathWithin(data, real) && (roots == "" || !pathWithin(roots, real)) {
			return fmt.Errorf("网站目录不能包含面板数据目录或指向其内部配置目录")
		}
	}
	if s.Type == "proxy" && runDir != "" {
		return fmt.Errorf("反向代理站点的运行目录由上游服务管理")
	}
	if runDir != "" {
		runDir = filepath.Clean(runDir)
		if filepath.IsAbs(runDir) || !pathWithin(".", runDir) {
			return fmt.Errorf("运行目录须位于网站目录内")
		}
		if runDir == "." {
			runDir = ""
		}
	}
	document := filepath.Join(root, runDir)
	live, err := existingSiteDir(document)
	if err != nil {
		return err
	}
	if !pathWithin(real, live) {
		return fmt.Errorf("运行目录不能链接到网站目录之外")
	}
	if s.PHPMode == "native" {
		username, err := sitePHPUser(*s)
		if err != nil {
			return err
		}
		if err := checkExistingNativePHPSiteDirectory(document, username); err != nil {
			return err
		}
	}
	s.Root, s.RunDir = root, runDir
	return nil
}

func UpdateSiteDirectory(id, root, runDir string, phpBasedir *bool) (SiteSettings, error) {
	return updateSiteSettings(id, func(site *Site) error {
		old := site.Root
		if err := setSiteDirectory(site, root, runDir); err != nil {
			return err
		}
		if phpBasedir != nil {
			if site.Type != "php" || site.PHPMode != "native" {
				return fmt.Errorf("PHP 防跨站设置适用于原生 PHP 站点")
			}
			site.PHPOpenBasedir = *phpBasedir
		}
		if site.Type == "php" && site.PHPMode == "native" && site.PHPOpenBasedir {
			if _, err := nativePHPBasedir(site.Root); err != nil {
				return err
			}
		}
		if site.Root == old {
			return nil
		}
		if site.Type == "php" && site.PHPMode != "native" {
			site.ProxyTo = PhpUpstreamFor(site.PhpKey, dockerPHPPath(site.Root))
		}
		return nil
	})
}

func dockerPHPPath(root string) string {
	relative := filepath.Base(root)
	if underRootsDir(root) {
		relative, _ = filepath.Rel(rootsDir(), root)
	}
	parts := strings.Split(filepath.ToSlash(relative), "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

func UpdateSiteIndex(id, index string) (SiteSettings, error) {
	return updateSiteSettings(id, func(site *Site) error {
		if !SiteSettingsFor(*site).HasIndex {
			return fmt.Errorf("默认文档由此站点的上游服务设置")
		}
		value, err := normalizeSiteIndex(index)
		if err == nil {
			site.IndexFiles = value
		}
		return err
	})
}

func UpdateSiteWAF(id string, enabled bool) error {
	_, err := updateSiteSettings(id, func(site *Site) error {
		site.WAFEnabled = &enabled
		return nil
	})
	return err
}

func ensureDirectoryMounts(site Site, mode ReloadMode) error {
	if mode.Mode == "container" && (!underRootsDir(site.Root) || site.Type == "phpfpm") {
		if err := appstore.EnsureWebrootMount(strings.TrimPrefix(mode.Target, "kun-"), site.Root, io.Discard); err != nil {
			return fmt.Errorf("网关挂载网站目录失败: %w", err)
		}
	}
	if site.Type != "php" || site.PHPMode == "native" || underRootsDir(site.Root) {
		return nil
	}
	key := normalizePHPKey(site.PhpKey)
	if key == "" {
		key = "php"
	}
	if err := appstore.EnsureComposeMount(key, site.Root, "/var/www/html/"+filepath.Base(site.Root), io.Discard); err != nil {
		return fmt.Errorf("PHP 运行时挂载网站目录失败: %w", err)
	}
	return nil
}

func updateSiteSettings(id string, change func(*Site) error) (SiteSettings, error) {
	mu.Lock()
	defer mu.Unlock()
	load()
	for i, old := range list {
		if old.ID != id {
			continue
		}
		next, mode := old, DetectNginx()
		if err := change(&next); err != nil {
			return SiteSettings{}, err
		}
		if reflect.DeepEqual(next, old) {
			return SiteSettingsFor(old), nil
		}
		var restore func() error
		configBefore := old
		configBefore.Remark = next.Remark
		runtimeChanged := old.Root != next.Root || old.PhpKey != next.PhpKey || old.FpmPass != next.FpmPass
		if old.Enabled && !reflect.DeepEqual(configBefore, next) {
			rollback, err := applySiteSettingsConfig(old, next, mode)
			if err != nil {
				return SiteSettings{}, err
			}
			restore = rollback
		} else if !old.Enabled && runtimeChanged {
			if err := ensureDirectoryMounts(next, mode); err != nil {
				return SiteSettings{}, err
			}
		}
		list[i] = next
		if err := save(); err != nil {
			list[i] = old
			if restore != nil {
				err = errors.Join(err, restore())
			}
			return SiteSettings{}, err
		}
		if runtimeChanged && next.Type == "php" && next.PHPMode == "native" {
			if err := rebindSiteQueues(next); err != nil {
				list[i] = old
				err = errors.Join(err, save())
				if restore != nil {
					err = errors.Join(err, restore())
				}
				return SiteSettings{}, err
			}
		}
		return SiteSettingsFor(next), nil
	}
	return SiteSettings{}, fmt.Errorf("站点不存在")
}

func applySiteSettingsConfig(old, next Site, mode ReloadMode) (func() error, error) {
	path := filepath.Join(confDir(), old.ID+".conf")
	stat, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !stat.Mode().IsRegular() {
		return nil, fmt.Errorf("站点配置不是普通文件")
	}
	active, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	before, err := renderSiteConf(old, mode)
	if err != nil {
		return nil, err
	}
	after, err := renderSiteConf(next, mode)
	if err != nil {
		return nil, err
	}
	live := string(active)
	if mode.Target == ManagedNginxBinary() && old.Type != "proxy" {
		live, err = nativenginx.ProtectSiteFiles(live)
		if err != nil {
			return nil, err
		}
	}
	content, err := nativenginx.ApplySiteSettings(live, before, after)
	if err != nil {
		return nil, err
	}
	if old.Root != next.Root || old.PhpKey != next.PhpKey {
		if err := ensureDirectoryMounts(next, mode); err != nil {
			return nil, err
		}
	}
	if content == string(active) {
		return nil, nil
	}
	if err := util.AtomicWriteString(path, content, stat.Mode().Perm()); err != nil {
		return nil, err
	}
	restore := func() error {
		if err := util.AtomicWrite(path, active, stat.Mode().Perm()); err != nil {
			return err
		}
		return Reload()
	}
	if err := Reload(); err != nil {
		return nil, errors.Join(err, restore())
	}
	return restore, nil
}
