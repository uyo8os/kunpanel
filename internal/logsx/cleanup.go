package logsx

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"kunpanel/internal/config"
)

type CleanupOptions struct {
	Directory string `json:"directory"`
	Keyword   string `json:"keyword"`
	Recursive bool   `json:"recursive"`
}

type CleanupItem struct {
	ID       string `json:"id"`
	Group    string `json:"group"`
	Path     string `json:"path"`
	Bytes    int64  `json:"bytes"`
	Archived bool   `json:"archived"`
}

type CleanupResult struct {
	Cleared int      `json:"cleared"`
	Bytes   int64    `json:"bytes"`
	Skipped int      `json:"skipped"`
	Errors  []string `json:"errors"`
}

type logAction uint8

const (
	keepLog logAction = iota
	emptyLog
	removeArchive
)

type logSource struct {
	group, directory string
	recursive        bool
	classify         func(string) logAction
}

type candidate struct {
	CleanupItem
	info os.FileInfo
}

var (
	// Serialize cleanup requests from multiple panel sessions.
	cleanupMu     sync.Mutex
	taskLogMu     sync.Mutex
	rotated       = regexp.MustCompile(`(?i)\.log(?:\.(?:[0-9]+|[0-9]{8}_[0-9]{6}|old)(?:\.(?:gz|xz|zst))?|\.(?:gz|xz|zst))$`)
	webArchive    = regexp.MustCompile(`^nginx_[0-9]{8}_[0-9]{6}\.tar\.gz$`)
	wafHourly     = regexp.MustCompile(`^waf-([0-9]{10})(?:-[0-9]{13}-[0-9a-f]{32}\.log|\.log(?:\.old)?)$`)
	systemArchive = regexp.MustCompile(`^(?:syslog|messages|kern\.log|dpkg\.log)\.[0-9]+(?:\.(?:gz|xz|zst))?$`)
)

func LockTaskLogs() func() {
	taskLogMu.Lock()
	return taskLogMu.Unlock
}

func onlyLogs(names ...string) func(string) logAction {
	return func(name string) logAction {
		if slices.Contains(names, name) {
			return emptyLog
		}
		return keepLog
	}
}

func classifyLog(name string) logAction {
	if strings.HasSuffix(strings.ToLower(name), ".log") {
		return emptyLog
	}
	if rotated.MatchString(name) {
		return removeArchive
	}
	return keepLog
}

func builtinLogSources(data string, hostNginx bool, dockerLogs []string) []logSource {
	sources := []logSource{
		{"面板日志", filepath.Join(data, "logs"), false, onlyLogs("login.log", "operation.log")},
		{"网站日志", filepath.Join(data, "websites", "logs"), false, classifyLog},
		{"网站日志归档", filepath.Join(data, "websites", "logs", "archive"), false, func(name string) logAction {
			if webArchive.MatchString(name) {
				return removeArchive
			}
			return keepLog
		}},
		{"计划任务日志", filepath.Join(data, "cron"), false, classifyLog},
		{"MySQL 错误日志", filepath.Join(data, "native", "mysql", "logs"), false, onlyLogs("mysql.log")},
		{"Pure-FTPd 传输日志", filepath.Join(data, "native", "pure-ftpd"), false, onlyLogs("transfers.log")},
		{"WAF 日志", filepath.Join(data, "plugins", "waf", "logs"), false, classifyWAFLog},
		{"WAF 日志", filepath.Join(data, "plugins", "waf", "native-logs"), false, classifyWAFLog},
	}
	if php, err := os.ReadDir(filepath.Join(data, "native", "php")); err == nil {
		for _, branch := range php {
			if branch.IsDir() {
				sources = append(sources, logSource{"PHP-FPM 日志", filepath.Join(data, "native", "php", branch.Name()), false, onlyLogs("php-fpm.log")})
			}
		}
	}
	if hostNginx {
		sources = append(sources, logSource{"网站日志", "/var/log/nginx", false, classifyLog})
	}
	sources = append(sources, logSource{"系统轮转日志", "/var/log", false, func(name string) logAction {
		if systemArchive.MatchString(name) {
			return removeArchive
		}
		return keepLog
	}})
	for _, file := range dockerLogs {
		sources = append(sources, logSource{"Docker 容器日志", filepath.Dir(file), false, onlyLogs(filepath.Base(file))})
	}
	return sources
}

func classifyWAFLog(name string) logAction {
	switch name {
	case "waf.log":
		return emptyLog
	case "waf.log.old":
		return removeArchive
	default:
		if _, ok := WAFLogHour(name); ok {
			return removeArchive
		}
		return keepLog
	}
}

// WAFLogHour recognizes live UTC logs, timestamped rotations and legacy .old files.
func WAFLogHour(name string) (time.Time, bool) {
	match := wafHourly.FindStringSubmatch(name)
	if match == nil {
		return time.Time{}, false
	}
	hour, err := time.Parse("2006010215", match[1])
	return hour, err == nil
}

func containsPath(dir, file string) bool {
	rel, err := filepath.Rel(dir, file)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func protectedPath(dir string) bool {
	for _, restricted := range []string{"/etc", "/dev", "/proc", "/sys", "/run", "/boot", "/root",
		"/var/log/audit", "/var/log/journal", "/var/log/private", "/var/lib"} {
		if containsPath(restricted, dir) {
			return true
		}
	}
	return false
}

func customLogSource(options CleanupOptions, data string) (logSource, error) {
	dir := filepath.Clean(strings.TrimSpace(options.Directory))
	if !filepath.IsAbs(dir) || filepath.Dir(dir) == dir || protectedPath(dir) {
		return logSource{}, fmt.Errorf("请填写具体的应用日志目录绝对路径")
	}
	if slices.Contains([]string{"/var", "/var/log", "/opt", "/home", "/srv", "/mnt", "/tmp"}, dir) || containsPath(dir, data) {
		return logSource{}, fmt.Errorf("请选择具体的日志子目录")
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil || resolved != dir {
		return logSource{}, fmt.Errorf("日志目录不可访问，请填写实际路径")
	}
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() {
		return logSource{}, fmt.Errorf("所选路径须为日志目录")
	}
	keyword := strings.ToLower(strings.TrimSpace(options.Keyword))
	return logSource{"自定义日志", dir, options.Recursive, func(name string) logAction {
		base := strings.ToLower(filepath.Base(name))
		for _, prefix := range []string{"auth.log", "secure", "audit.log", "faillog", "fail2ban", "wtmp", "btmp", "mysql-bin", "binlog", "relay-log"} {
			if base == prefix || strings.HasPrefix(base, prefix+".") {
				return keepLog
			}
		}
		if protectedPath(filepath.Join(dir, filepath.Dir(name))) || !strings.Contains(base, keyword) {
			return keepLog
		}
		return classifyLog(base)
	}}, nil
}

func candidateID(path string, st os.FileInfo, archived bool) string {
	version := fileIdentity(st)
	if archived {
		version += fmt.Sprintf(":%d:%d", st.Size(), st.ModTime().UnixNano())
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(path+"\x00"+version)))
}

func readSource(source logSource, byPath map[string]candidate) {
	// Resolve the configured data root once, and reject symlinks below it.
	physical, err := filepath.EvalSymlinks(source.directory)
	if err != nil || physical != source.directory {
		return
	}
	root, err := os.OpenRoot(source.directory)
	if err != nil {
		return
	}
	defer root.Close()
	_ = fs.WalkDir(root.FS(), ".", func(rel string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			if rel != "." && !source.recursive {
				return fs.SkipDir
			}
			return nil
		}
		action := source.classify(filepath.FromSlash(rel))
		if action == keepLog || !entry.Type().IsRegular() {
			return nil
		}
		name := filepath.FromSlash(rel)
		fullPath := filepath.Join(source.directory, name)
		if _, exists := byPath[fullPath]; exists {
			return nil
		}
		info, err := root.Lstat(name)
		if err != nil || !canClean(info) || info.Size() == 0 {
			return nil
		}
		archived := action == removeArchive
		byPath[fullPath] = candidate{
			CleanupItem: CleanupItem{ID: candidateID(fullPath, info, archived), Group: source.group, Path: fullPath, Bytes: info.Size(), Archived: archived},
			info:        info,
		}
		return nil
	})
}

func cleanupCandidates(options CleanupOptions, hostNginx bool, dockerLogs []string) (map[string]candidate, error) {
	data, err := filepath.Abs(config.DataDir())
	if err != nil {
		return nil, err
	}
	if resolved, err := filepath.EvalSymlinks(data); err == nil {
		data = resolved
	}
	sources := builtinLogSources(data, hostNginx, dockerLogs)
	if strings.TrimSpace(options.Directory) != "" {
		source, err := customLogSource(options, data)
		if err != nil {
			return nil, err
		}
		sources = append(sources, source)
	}
	byPath := make(map[string]candidate)
	for _, source := range sources {
		readSource(source, byPath)
	}
	byID := make(map[string]candidate, len(byPath))
	for _, item := range byPath {
		byID[item.ID] = item
	}
	return byID, nil
}

func ScanCleanup(options CleanupOptions, hostNginx bool, dockerLogs []string) ([]CleanupItem, error) {
	candidates, err := cleanupCandidates(options, hostNginx, dockerLogs)
	if err != nil {
		return nil, err
	}
	items := make([]CleanupItem, 0, len(candidates))
	for _, c := range candidates {
		items = append(items, c.CleanupItem)
	}
	slices.SortFunc(items, func(a, b CleanupItem) int {
		if group := strings.Compare(a.Group, b.Group); group != 0 {
			return group
		}
		return strings.Compare(a.Path, b.Path)
	})
	return items, nil
}

func ApplyCleanup(options CleanupOptions, hostNginx bool, dockerLogs []string, ids []string) (CleanupResult, error) {
	cleanupMu.Lock()
	defer cleanupMu.Unlock()
	candidates, err := cleanupCandidates(options, hostNginx, dockerLogs)
	if err != nil {
		return CleanupResult{}, err
	}
	var result CleanupResult
	for _, id := range ids {
		item, ok := candidates[id]
		delete(candidates, id)
		if !ok {
			result.Skipped++
			continue
		}
		size, err := cleanCandidate(item)
		switch {
		case errors.Is(err, fs.ErrNotExist), errors.Is(err, errLogChanged):
			result.Skipped++
		case err != nil:
			result.Errors = append(result.Errors, fmt.Sprintf("%s: %v", item.Path, err))
		default:
			result.Cleared++
			result.Bytes += size
		}
	}
	return result, nil
}

var errLogChanged = errors.New("日志已变化")

func cleanCandidate(item candidate) (int64, error) {
	if item.Group == "面板日志" {
		mu.Lock()
		defer mu.Unlock()
	}
	if item.Group == "计划任务日志" {
		unlock := LockTaskLogs()
		defer unlock()
	}
	parent, name := filepath.Dir(item.Path), filepath.Base(item.Path)
	resolved, err := filepath.EvalSymlinks(parent)
	if err != nil || resolved != parent {
		return 0, errLogChanged
	}
	dir, err := os.OpenRoot(parent)
	if err != nil {
		return 0, err
	}
	defer dir.Close()
	st, err := dir.Lstat(name)
	if err != nil {
		return 0, err
	}
	if !canClean(st) || !os.SameFile(item.info, st) || st.Size() == 0 {
		return 0, errLogChanged
	}
	if item.Archived {
		if st.Size() != item.info.Size() || !st.ModTime().Equal(item.info.ModTime()) {
			return 0, errLogChanged
		}
		return st.Size(), dir.Remove(name)
	}
	f, err := openLogForCleanup(dir, name)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil {
		return 0, err
	}
	if !canClean(actual) || !os.SameFile(st, actual) || actual.Size() == 0 {
		return 0, errLogChanged
	}
	return actual.Size(), f.Truncate(0)
}
