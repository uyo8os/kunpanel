package procmgr

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"kunpanel/internal/system"
	"kunpanel/internal/util"
)

const guardPrefix = "kunpanel-guard-"
const guardMarker = "# Managed by KunPanel process guardian\n# "

var (
	guardName    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,47}$`)
	guardUser    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]{0,63}\$?$`)
	errUnmanaged = errors.New("守护进程不存在或不由面板管理")
)

type GuardConfig struct {
	Name             string `json:"name"`
	User             string `json:"user"`
	Directory        string `json:"directory"`
	Command          string `json:"command"`
	Note             string `json:"note"`
	RestartOnFailure bool   `json:"restart_on_failure"`
}

type GuardSettings struct {
	GuardConfig
	AutoStart bool `json:"auto_start"`
	StartNow  bool `json:"start_now"`
}

type GuardStatus struct {
	State     string `json:"state"`
	SubState  string `json:"sub_state"`
	PID       int    `json:"pid"`
	Restarts  int    `json:"restarts"`
	AutoStart bool   `json:"auto_start"`
}

type Guard struct {
	GuardConfig
	GuardStatus
}

type Guardian struct {
	mu  sync.RWMutex
	dir string
	run func(...string) (string, error)
}

var Guards = &Guardian{dir: "/etc/systemd/system", run: func(args ...string) (string, error) {
	return util.RunWithTimeout(40*time.Second, "systemctl", args...)
}}

func GuardAvailable() bool { return system.SystemdAvailable() && os.Geteuid() == 0 }

func guardUnit(name string) string { return guardPrefix + name + ".service" }

func (g *Guardian) path(name string) string { return filepath.Join(g.dir, guardUnit(name)) }

func (c *GuardConfig) validate() error {
	if !guardName.MatchString(c.Name) {
		return fmt.Errorf("名称须为 1 到 48 个英文字母、数字、下划线或连字符，并以字母或数字开头")
	}
	if !guardUser.MatchString(c.User) {
		return fmt.Errorf("请输入有效的运行用户")
	}
	if _, err := user.Lookup(c.User); err != nil {
		return fmt.Errorf("找不到运行用户 %s", c.User)
	}
	if !filepath.IsAbs(c.Directory) || !utf8.ValidString(c.Directory) || strings.IndexFunc(c.Directory, unicode.IsControl) >= 0 || len(c.Directory) > 4096 {
		return fmt.Errorf("请输入有效的绝对运行目录")
	}
	c.Directory = filepath.Clean(c.Directory)
	if st, err := os.Stat(c.Directory); err != nil || !st.IsDir() {
		return fmt.Errorf("运行目录不存在或不可用")
	}
	if strings.TrimSpace(c.Command) == "" || len(c.Command) > 4096 || !utf8.ValidString(c.Command) || strings.IndexFunc(c.Command, unicode.IsControl) >= 0 {
		return fmt.Errorf("请输入一行有效的启动命令")
	}
	if len(c.Note) > 512 || !utf8.ValidString(c.Note) || strings.IndexFunc(c.Note, unicode.IsControl) >= 0 {
		return fmt.Errorf("备注须为 512 字节以内的单行文字")
	}
	if _, err := util.RunWithTimeout(5*time.Second, "/bin/sh", "-n", "-c", c.Command); err != nil {
		return fmt.Errorf("启动命令语法无效: %w", err)
	}
	return nil
}

func guardUnitText(c GuardConfig) []byte {
	meta, _ := json.Marshal(c)
	restart := "no"
	if c.RestartOnFailure {
		restart = "on-failure"
	}
	arg := func(value string) string {
		return strconv.Quote(strings.ReplaceAll(value, "%", "%%"))
	}
	// The shell and its arguments run under User=. The ':' prefix leaves shell
	// variables intact, and passing the directory as an argument preserves spaces.
	exec := "ExecStart=:/bin/sh -c " + arg(`cd "$1" && exec /bin/sh -c "$2"`) + " sh " + arg(c.Directory) + " " + arg(c.Command)
	return fmt.Appendf(nil, `%s%s
[Unit]
Description=KunPanel process guardian (%s)
After=network.target
StartLimitIntervalSec=60
StartLimitBurst=5

[Service]
Type=exec
User=%s
%s
Restart=%s
RestartSec=3s
TimeoutStopSec=15s
KillMode=control-group
StandardOutput=journal
StandardError=journal

[Install]
WantedBy=multi-user.target
`, guardMarker, meta, c.Name, c.User, exec, restart)
}

func (g *Guardian) read(name string) (GuardConfig, []byte, error) {
	var cfg GuardConfig
	if !guardName.MatchString(name) {
		return cfg, nil, errUnmanaged
	}
	f, err := util.OpenRegularFile(g.path(name))
	if err != nil {
		return cfg, nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 64<<10))
	if err != nil {
		return cfg, nil, err
	}
	meta, ok := strings.CutPrefix(string(data), guardMarker)
	if !ok {
		return cfg, nil, errUnmanaged
	}
	meta, _, _ = strings.Cut(meta, "\n")
	if json.Unmarshal([]byte(meta), &cfg) != nil || cfg.Name != name {
		return cfg, nil, fmt.Errorf("进程 %s 的面板配置无效", name)
	}
	return cfg, data, nil
}

func (g *Guardian) states(units ...string) (map[string]GuardStatus, error) {
	states := make(map[string]GuardStatus)
	if len(units) == 0 {
		return states, nil
	}
	raw, err := g.run(append([]string{"show", "--no-pager", "--property=Id,ActiveState,SubState,MainPID,UnitFileState,NRestarts", "--"}, units...)...)
	if err != nil {
		return nil, err
	}
	for block := range strings.SplitSeq(strings.TrimSpace(raw), "\n\n") {
		var status GuardStatus
		var id string
		for line := range strings.SplitSeq(block, "\n") {
			key, value, _ := strings.Cut(line, "=")
			switch key {
			case "Id":
				id = value
			case "ActiveState":
				status.State = value
			case "SubState":
				status.SubState = value
			case "MainPID":
				status.PID, _ = strconv.Atoi(value)
			case "NRestarts":
				status.Restarts, _ = strconv.Atoi(value)
			case "UnitFileState":
				status.AutoStart = value == "enabled"
			}
		}
		if id != "" {
			states[id] = status
		}
	}
	return states, nil
}

func (g *Guardian) List() ([]Guard, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	files, err := os.ReadDir(g.dir)
	if err != nil {
		return nil, err
	}
	list := make([]Guard, 0)
	var units []string
	for _, f := range files {
		name, ok := strings.CutPrefix(f.Name(), guardPrefix)
		name, suffix := strings.CutSuffix(name, ".service")
		if !ok || !suffix || !f.Type().IsRegular() {
			continue
		}
		cfg, _, err := g.read(name)
		if errors.Is(err, errUnmanaged) || errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		list = append(list, Guard{GuardConfig: cfg})
		units = append(units, f.Name())
	}
	states, err := g.states(units...)
	if err != nil {
		return nil, err
	}
	for i := range list {
		list[i].GuardStatus = states[guardUnit(list[i].Name)]
	}
	return list, nil
}

func (g *Guardian) boot(unit string, enabled bool) error {
	verb := "disable"
	if enabled {
		verb = "enable"
	}
	_, err := g.run(verb, "--no-reload", "--", unit)
	return err
}

// Save publishes the unit and its boot setting before optionally starting it.
// A start failure leaves the saved unit available for inspection and correction.
func (g *Guardian) Save(settings GuardSettings, editing bool) (warning string, err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err := settings.GuardConfig.validate(); err != nil {
		return "", err
	}
	name := settings.Name
	path, unit := g.path(name), guardUnit(name)
	var previous []byte
	var prior GuardStatus
	if editing {
		if _, previous, err = g.read(name); err != nil {
			return "", err
		}
		states, err := g.states(unit)
		if err != nil {
			return "", err
		}
		prior = states[unit]
	} else if _, err := os.Lstat(path); !os.IsNotExist(err) {
		if err == nil {
			err = fmt.Errorf("同名服务已存在")
		}
		return "", err
	} else {
		out, err := g.run("show", "--property=LoadState", "--", unit)
		if strings.TrimSpace(out) != "LoadState=not-found" {
			if err != nil {
				return "", err
			}
			return "", fmt.Errorf("同名 systemd 单元已存在")
		}
	}
	if err := util.AtomicWrite(path, guardUnitText(settings.GuardConfig), 0o600); err != nil {
		return "", err
	}
	defer system.InvalidateServicesCache()
	changedBoot := prior.AutoStart != settings.AutoStart
	if changedBoot {
		err = g.boot(unit, settings.AutoStart)
	}
	if err == nil {
		_, err = g.run("daemon-reload")
	}
	if err != nil {
		var revert, restoreBoot error
		if editing {
			revert = util.AtomicWrite(path, previous, 0o600)
			if changedBoot {
				restoreBoot = g.boot(unit, prior.AutoStart)
			}
		} else {
			if changedBoot {
				restoreBoot = g.boot(unit, false)
			}
			revert = os.Remove(path)
		}
		_, reload := g.run("daemon-reload")
		return "", errors.Join(err, revert, restoreBoot, reload)
	}
	verb := ""
	if editing && (prior.State == "active" || prior.State == "activating" || prior.State == "reloading") {
		verb = "restart"
	} else if !editing && settings.StartNow {
		verb = "start"
	}
	if verb != "" {
		if _, err := g.run(verb, "--", unit); err != nil {
			return "配置已保存，进程启动失败：" + err.Error(), nil
		}
	}
	return "", nil
}

func (g *Guardian) Action(name, verb string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, _, err := g.read(name); err != nil {
		return err
	}
	switch verb {
	case "start", "stop", "restart":
		_, err := g.run(verb, "--", guardUnit(name))
		system.InvalidateServicesCache()
		return err
	default:
		return fmt.Errorf("不支持的守护进程操作")
	}
}

func (g *Guardian) Delete(name string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	_, previous, err := g.read(name)
	if err != nil {
		return err
	}
	unit, path := guardUnit(name), g.path(name)
	states, err := g.states(unit)
	if err != nil {
		return err
	}
	prior := states[unit]
	if _, err := g.run("stop", "--", unit); err != nil {
		return err
	}
	err = g.boot(unit, false)
	if err == nil {
		err = os.Remove(path)
	}
	if err == nil {
		_, err = g.run("daemon-reload")
	}
	system.InvalidateServicesCache()
	if err == nil {
		return nil
	}
	restore := util.AtomicWrite(path, previous, 0o600)
	var restoreBoot, start error
	if prior.AutoStart {
		restoreBoot = g.boot(unit, true)
	}
	_, reload := g.run("daemon-reload")
	if prior.State == "active" || prior.State == "activating" || prior.State == "reloading" {
		_, start = g.run("start", "--", unit)
	}
	return errors.Join(err, restore, restoreBoot, reload, start)
}

func (g *Guardian) Logs(name string) (string, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	if _, _, err := g.read(name); err != nil {
		return "", err
	}
	raw, err := util.RunWithTimeout(10*time.Second, "journalctl", "--no-pager", "--output=short-iso", "--lines=200", "--unit", guardUnit(name))
	if len(raw) > 128<<10 {
		raw = raw[len(raw)-(128<<10):]
	}
	return raw, err
}
