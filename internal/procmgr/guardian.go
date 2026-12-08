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
	"slices"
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
const workerMarker = "# Managed by KunPanel process guardian template\n# "
const MaxGuardProcesses = 32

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
	ProcessCount     int    `json:"process_count"`
	SiteID           string `json:"site_id,omitempty"`
	PHPBinDir        string `json:"php_bin_dir,omitempty"`
	Label            string `json:"label,omitempty"`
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
	fragment  string
	loadState string
}

type GuardInstance struct {
	Index int `json:"index"`
	GuardStatus
}

type Guard struct {
	GuardConfig
	GuardStatus
	Instances []GuardInstance `json:"instances"`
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

func guardTemplate(name string) string { return guardPrefix + name + "@.service" }

func guardUnits(name string, count int) []string {
	units := []string{guardUnit(name)}
	for i := 2; i <= count; i++ {
		units = append(units, guardPrefix+name+"@"+strconv.Itoa(i)+".service")
	}
	return units
}

func (g *Guardian) path(name string) string { return filepath.Join(g.dir, guardUnit(name)) }

func GuardUsers() ([]string, error) {
	data, err := os.ReadFile("/etc/passwd")
	if err != nil {
		return nil, err
	}
	names := make([]string, 0)
	for line := range strings.SplitSeq(string(data), "\n") {
		name, _, ok := strings.Cut(line, ":")
		if ok && guardUser.MatchString(name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return slices.Compact(names), nil
}

func (c *GuardConfig) validate() error {
	if !guardName.MatchString(c.Name) {
		return fmt.Errorf("名称须为 1 到 48 个英文字母、数字、下划线或连字符，并以字母或数字开头")
	}
	if c.ProcessCount < 1 || c.ProcessCount > MaxGuardProcesses {
		return fmt.Errorf("进程数量须为 1 到 %d 之间的整数", MaxGuardProcesses)
	}
	if !guardUser.MatchString(c.User) {
		return fmt.Errorf("请输入有效的运行用户")
	}
	account, err := user.Lookup(c.User)
	if err != nil {
		return fmt.Errorf("找不到运行用户 %s", c.User)
	}
	if c.SiteID != "" {
		if account.Uid == "0" || account.Gid == "0" {
			return fmt.Errorf("站点队列需要非特权的 PHP 运行用户")
		}
		if !filepath.IsAbs(c.PHPBinDir) || strings.Contains(c.PHPBinDir, ":") || strings.IndexFunc(c.PHPBinDir, unicode.IsControl) >= 0 {
			return fmt.Errorf("站点 PHP CLI 路径无效")
		}
	}
	if c.User == SupervisorUser {
		ready, err := SupervisorAccountReady()
		if err != nil {
			return err
		}
		if !ready {
			return fmt.Errorf("进程守护专用账号 %s 不可用", SupervisorUser)
		}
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

func guardUnitText(c GuardConfig, worker bool) []byte {
	meta, _ := json.Marshal(c)
	restart := "no"
	if c.RestartOnFailure {
		restart = "on-failure"
		// Artisan's horizon:terminate and queue:restart exit successfully.
		// A manual systemctl stop still keeps the unit stopped.
		if c.SiteID != "" {
			restart = "always"
		}
	}
	arg := func(value string) string {
		return strconv.Quote(strings.ReplaceAll(value, "%", "%%"))
	}
	// The shell and its arguments run under User=. The ':' prefix leaves shell
	// variables intact, and passing the directory as an argument preserves spaces.
	exec := "ExecStart=:/bin/sh -c " + arg(`cd "$1" && exec /bin/sh -c "$2"`) + " sh " + arg(c.Directory) + " " + arg(c.Command)
	if c.SiteID != "" {
		script := `export PATH="$3:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"; cd "$1" && exec /bin/sh -c "$2"`
		exec = "ExecStart=:/bin/sh -c " + arg(script) + " sh " + arg(c.Directory) + " " + arg(c.Command) + " " + arg(c.PHPBinDir)
	}
	marker, wants, install := guardMarker, "", "\n[Install]\nWantedBy=multi-user.target\n"
	if worker {
		marker, install = workerMarker, ""
	} else if c.ProcessCount > 1 {
		wants = "Wants=" + strings.Join(guardUnits(c.Name, c.ProcessCount)[1:], " ") + "\n"
	}
	hardening := ""
	if c.User == SupervisorUser {
		hardening = "Group=" + SupervisorUser + "\nNoNewPrivileges=yes\n"
	} else if c.SiteID != "" {
		hardening = "NoNewPrivileges=yes\n"
	}
	return fmt.Appendf(nil, `%s%s
[Unit]
Description=KunPanel process guardian (%s)
After=network.target
%sStartLimitIntervalSec=60
StartLimitBurst=5

[Service]
Type=exec
User=%s
%s%s
Restart=%s
RestartSec=3s
TimeoutStopSec=15s
KillMode=control-group
StandardOutput=journal
StandardError=journal
%s`, marker, meta, c.Name, wants, c.User, hardening, exec, restart, install)
}

func (g *Guardian) read(name string) (GuardConfig, []byte, error) {
	if !guardName.MatchString(name) {
		return GuardConfig{}, nil, errUnmanaged
	}
	return readGuardUnit(name, g.path(name), guardMarker)
}

func readGuardUnit(name, path, marker string) (GuardConfig, []byte, error) {
	var cfg GuardConfig
	f, err := util.OpenRegularFile(path)
	if err != nil {
		return cfg, nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 64<<10))
	if err != nil {
		return cfg, nil, err
	}
	meta, ok := strings.CutPrefix(string(data), marker)
	if !ok {
		return cfg, nil, errUnmanaged
	}
	meta, _, _ = strings.Cut(meta, "\n")
	if json.Unmarshal([]byte(meta), &cfg) != nil || cfg.Name != name || cfg.ProcessCount < 0 || cfg.ProcessCount > MaxGuardProcesses {
		return cfg, nil, fmt.Errorf("进程 %s 的面板配置无效", name)
	}
	cfg.ProcessCount = max(1, cfg.ProcessCount)
	return cfg, data, nil
}

func (g *Guardian) states(units ...string) (map[string]GuardStatus, error) {
	states := make(map[string]GuardStatus)
	if len(units) == 0 {
		return states, nil
	}
	raw, err := g.run(append([]string{"show", "--no-pager", "--property=Id,ActiveState,SubState,MainPID,UnitFileState,NRestarts,FragmentPath,LoadState", "--"}, units...)...)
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
			case "FragmentPath":
				status.fragment = value
			case "LoadState":
				status.loadState = value
			}
		}
		if id != "" {
			states[id] = status
		}
	}
	return states, nil
}

func (g *Guardian) List() ([]Guard, error) {
	return g.ListForSite("")
}

func (g *Guardian) ListForSite(site string) ([]Guard, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	list, err := g.configs(site)
	if err != nil {
		return nil, err
	}
	var units []string
	for _, cfg := range list {
		units = append(units, guardUnits(cfg.Name, cfg.ProcessCount)...)
	}
	states, err := g.states(units...)
	if err != nil {
		return nil, err
	}
	for i := range list {
		entry := &list[i]
		entry.GuardStatus = states[guardUnit(entry.Name)]
		for index, unit := range guardUnits(entry.Name, entry.ProcessCount) {
			status := states[unit]
			entry.Instances = append(entry.Instances, GuardInstance{Index: index + 1, GuardStatus: status})
		}
	}
	return list, nil
}

func (g *Guardian) configs(site string) ([]Guard, error) {
	files, err := os.ReadDir(g.dir)
	if os.IsNotExist(err) {
		return []Guard{}, nil
	}
	if err != nil {
		return nil, err
	}
	list := make([]Guard, 0)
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
		if site == "" || cfg.SiteID == site {
			list = append(list, Guard{GuardConfig: cfg})
		}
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

type guardFiles struct {
	primary []byte
	worker  []byte
}

func (g *Guardian) workerPath(name string) string {
	return filepath.Join(g.dir, guardTemplate(name))
}

func (g *Guardian) previousWorker(name string, count int, needed bool) ([]byte, error) {
	path := g.workerPath(name)
	if count > 1 {
		_, data, err := readGuardUnit(name, path, workerMarker)
		return data, err
	}
	if needed {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			if err == nil {
				err = fmt.Errorf("同名 systemd 模板已存在")
			}
			return nil, err
		}
	}
	return nil, nil
}

func writeGuardFile(path string, data []byte) error {
	if data != nil {
		return util.AtomicWrite(path, data, 0o600)
	}
	err := os.Remove(path)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func (g *Guardian) publish(name string, files guardFiles, manageWorker bool) error {
	if files.worker != nil {
		if err := writeGuardFile(g.workerPath(name), files.worker); err != nil {
			return err
		}
	}
	if err := writeGuardFile(g.path(name), files.primary); err != nil {
		return err
	}
	if manageWorker && files.worker == nil {
		return writeGuardFile(g.workerPath(name), nil)
	}
	return nil
}

// Verify the loaded fragments before operating on any service. An explicit
// systemd instance definition can otherwise shadow the panel's template.
func (g *Guardian) ownedStates(name string, units []string, existing int) (map[string]GuardStatus, error) {
	states, err := g.states(units...)
	if err != nil {
		return nil, err
	}
	for i, unit := range units {
		state, ok := states[unit]
		want := g.workerPath(name)
		if i == 0 {
			want = g.path(name)
		}
		if ok && (state.fragment == want || i >= existing && state.loadState == "not-found") {
			continue
		}
		return nil, fmt.Errorf("systemd 单元 %s 未加载面板配置或已被占用", unit)
	}
	return states, nil
}

func (g *Guardian) control(verb string, units []string) error {
	if len(units) == 0 {
		return nil
	}
	_, err := g.run(append([]string{verb, "--"}, units...)...)
	return err
}

func runningUnits(units []string, states map[string]GuardStatus) []string {
	var running []string
	for _, unit := range units {
		switch states[unit].State {
		case "active", "activating", "reloading":
			running = append(running, unit)
		}
	}
	return running
}

// Save publishes the unit and its boot setting before optionally starting it.
// A start failure leaves the saved units available for inspection and correction.
func (g *Guardian) Save(settings GuardSettings, editing bool) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	name, unit := settings.Name, guardUnit(settings.Name)
	var previous guardFiles
	var oldCount int
	if editing {
		old, data, err := g.read(name)
		if err != nil {
			return "", err
		}
		if old.SiteID != settings.SiteID {
			return "", fmt.Errorf("请在所属网站的队列守护中编辑此进程")
		}
		settings.Label = old.Label
		previous.primary, oldCount = data, old.ProcessCount
	}
	if settings.ProcessCount == 0 {
		settings.ProcessCount = max(1, oldCount)
	}
	if err := settings.GuardConfig.validate(); err != nil {
		return "", err
	}
	if !editing {
		if _, err := os.Lstat(g.path(name)); !os.IsNotExist(err) {
			if err == nil {
				err = fmt.Errorf("同名服务已存在")
			}
			return "", err
		}
	}
	count := settings.ProcessCount
	var err error
	previous.worker, err = g.previousWorker(name, oldCount, count > 1)
	if err != nil {
		return "", err
	}
	all := guardUnits(name, max(oldCount, count))
	units := all[:count]
	states, err := g.ownedStates(name, all, oldCount)
	if err != nil {
		return "", err
	}
	retired := all[count:]
	wasRunning := runningUnits(retired, states)
	if err := g.control("stop", retired); err != nil {
		return "", errors.Join(err, g.control("start", wasRunning))
	}
	defer system.InvalidateServicesCache()
	next := guardFiles{primary: guardUnitText(settings.GuardConfig, false)}
	if count > 1 {
		next.worker = guardUnitText(settings.GuardConfig, true)
	}
	manageWorker := oldCount > 1 || count > 1
	priorBoot := states[unit].AutoStart
	bootChanged := false
	err = g.publish(name, next, manageWorker)
	if err == nil && priorBoot != settings.AutoStart {
		bootChanged = true
		err = g.boot(unit, settings.AutoStart)
	}
	if err == nil {
		_, err = g.run("daemon-reload")
	}
	if err != nil {
		var restoreBoot error
		if bootChanged && !editing {
			restoreBoot = g.boot(unit, false)
		}
		restore := g.publish(name, previous, manageWorker)
		if bootChanged && editing {
			restoreBoot = g.boot(unit, priorBoot)
		}
		_, reload := g.run("daemon-reload")
		return "", errors.Join(err, restore, restoreBoot, reload, g.control("start", wasRunning))
	}
	var verb string
	if editing && len(runningUnits(all[:oldCount], states)) != 0 {
		verb = "restart"
	} else if !editing && settings.StartNow {
		verb = "start"
	}
	if verb != "" {
		if err := g.control(verb, units); err != nil {
			return "配置已保存，部分或全部进程启动失败：" + err.Error(), nil
		}
	}
	return "", nil
}

func (g *Guardian) Action(name, verb string, site ...string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	cfg, _, err := g.read(name)
	if err != nil {
		return err
	}
	if len(site) > 0 && site[0] != cfg.SiteID {
		return errUnmanaged
	}
	switch verb {
	case "start", "stop", "restart":
		units := guardUnits(name, cfg.ProcessCount)
		if _, err := g.ownedStates(name, units, len(units)); err != nil {
			return err
		}
		defer system.InvalidateServicesCache()
		return g.control(verb, units)
	default:
		return fmt.Errorf("不支持的守护进程操作")
	}
}

func (g *Guardian) Delete(name string, site ...string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	cfg, data, err := g.read(name)
	if err != nil {
		return err
	}
	if len(site) > 0 && site[0] != cfg.SiteID {
		return errUnmanaged
	}
	worker, err := g.previousWorker(name, cfg.ProcessCount, false)
	if err != nil {
		return err
	}
	units := guardUnits(name, cfg.ProcessCount)
	states, err := g.ownedStates(name, units, len(units))
	if err != nil {
		return err
	}
	wasRunning := runningUnits(units, states)
	if err := g.control("stop", units); err != nil {
		return errors.Join(err, g.control("start", wasRunning))
	}
	defer system.InvalidateServicesCache()
	unit := units[0]
	err = g.boot(unit, false)
	if err == nil {
		err = g.publish(name, guardFiles{}, cfg.ProcessCount > 1)
	}
	if err == nil {
		_, err = g.run("daemon-reload")
	}
	if err == nil {
		return nil
	}
	restore := g.publish(name, guardFiles{primary: data, worker: worker}, cfg.ProcessCount > 1)
	var restoreBoot error
	if states[unit].AutoStart {
		restoreBoot = g.boot(unit, true)
	}
	_, reload := g.run("daemon-reload")
	return errors.Join(err, restore, restoreBoot, reload, g.control("start", wasRunning))
}

func (g *Guardian) Logs(name string, instance int, site ...string) (string, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	cfg, _, err := g.read(name)
	if err != nil {
		return "", err
	}
	if len(site) > 0 && site[0] != cfg.SiteID {
		return "", errUnmanaged
	}
	units := guardUnits(name, cfg.ProcessCount)
	if instance < 0 || instance > len(units) {
		return "", fmt.Errorf("进程编号无效")
	}
	if instance != 0 {
		units = units[instance-1 : instance]
	}
	args := []string{"--no-pager", "--output=short-iso", "--lines=200"}
	for _, unit := range units {
		args = append(args, "--unit", unit)
	}
	raw, err := util.RunWithTimeout(10*time.Second, "journalctl", args...)
	if len(raw) > 128<<10 {
		raw = raw[len(raw)-(128<<10):]
	}
	return raw, err
}
