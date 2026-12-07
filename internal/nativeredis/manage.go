package nativeredis

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"kunpanel/internal/util"
)

type Setting struct {
	Key     string `json:"key"`
	Label   string `json:"label"`
	Value   string `json:"value"`
	Default string `json:"default"`
}

var performanceSettings = []Setting{
	{Key: "maxmemory", Label: "内存上限", Default: "0"},
	{Key: "maxmemory-policy", Label: "内存淘汰策略", Default: "noeviction"},
	{Key: "maxmemory-samples", Label: "淘汰采样数", Default: "5"},
	{Key: "maxclients", Label: "最大客户端数", Default: "10000"},
	{Key: "timeout", Label: "空闲连接超时（秒）", Default: "0"},
	{Key: "tcp-keepalive", Label: "TCP Keepalive（秒）", Default: "300"},
	{Key: "slowlog-log-slower-than", Label: "慢日志阈值（微秒）", Default: "10000"},
	{Key: "slowlog-max-len", Label: "慢日志条数", Default: "128"},
}

var persistenceSettings = []Setting{
	{Key: "appendfsync", Label: "AOF 刷盘策略", Default: "everysec"},
	{Key: "save", Label: "RDB 保存规则", Default: "3600 1 300 100 60 10000"},
	{Key: "rdbcompression", Label: "压缩 RDB 快照", Default: "yes"},
}

func ConfigPath() string { return filepath.Join(Prefix(), "redis.conf") }

func ReadConfig() (string, error) {
	info, err := os.Lstat(ConfigPath())
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > 128<<10 {
		return "", fmt.Errorf("无法读取 Redis 配置文件")
	}
	b, err := os.ReadFile(ConfigPath())
	return string(b), err
}

func parseSettings(text string) (map[string]string, error) {
	out := make(map[string]string)
	for i, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(strings.Join(strings.Fields(line), " "), " ")
		key = strings.ToLower(key)
		if !ok {
			return nil, fmt.Errorf("第 %d 行缺少 Redis 配置值", i+1)
		}
		if old, exists := out[key]; exists {
			if key == "save" && old != `""` && value != `""` {
				out[key] = old + " " + value
				continue
			}
			return nil, fmt.Errorf("Redis 配置项 %s 重复", key)
		}
		out[key] = value
	}
	return out, nil
}

func settingsFor(group string) []Setting {
	if group == "persistence" {
		return slices.Clone(persistenceSettings)
	}
	return slices.Clone(performanceSettings)
}

func Settings(group string) ([]Setting, error) {
	text, err := ReadConfig()
	if err != nil {
		return nil, err
	}
	values, err := parseSettings(text)
	if err != nil {
		return nil, err
	}
	fields := settingsFor(group)
	for i := range fields {
		fields[i].Value = values[fields[i].Key]
	}
	return fields, nil
}

func validateSettings(text, target string, port int) (map[string]string, error) {
	if len(text) > 128<<10 || strings.ContainsRune(text, 0) {
		return nil, fmt.Errorf("配置过大或含非法字符")
	}
	got, err := parseSettings(text)
	if err != nil {
		return nil, err
	}
	base, _ := parseSettings(configText(target, port))
	for key, want := range base {
		if key != "appendfsync" && key != "port" && got[key] != want {
			return nil, fmt.Errorf("%s 由面板管理，请保留原配置", key)
		}
	}
	if got["port"] != strconv.Itoa(port) {
		return nil, fmt.Errorf("请输入有效的 Redis 端口")
	}
	for key := range got {
		if _, ok := base[key]; ok {
			continue
		}
		if slices.ContainsFunc(performanceSettings, func(field Setting) bool { return field.Key == key }) ||
			slices.ContainsFunc(persistenceSettings, func(field Setting) bool { return field.Key == key }) {
			continue
		}
		if key == "loglevel" || key == "databases" || key == "activerehashing" {
			continue
		}
		return nil, fmt.Errorf("Redis 配置项 %s 不在面板支持的调整范围内", key)
	}
	if raw := got["databases"]; raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 1024 {
			return nil, fmt.Errorf("databases 须在 1–1024 范围内")
		}
	}
	return got, nil
}

func replaceSettings(text string, changes map[string]string) string {
	lines := strings.Split(strings.TrimRight(text, "\r\n"), "\n")
	var keys []string
	for key := range changes {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		var next []string
		found := false
		for _, line := range lines {
			fields := strings.Fields(line)
			if len(fields) == 0 || !strings.EqualFold(fields[0], key) {
				next = append(next, line)
				continue
			}
			if !found && changes[key] != "" {
				next = append(next, key+" "+changes[key])
			}
			found = true
		}
		if !found && changes[key] != "" {
			next = append(next, key+" "+changes[key])
		}
		lines = next
	}
	return strings.Join(lines, "\n") + "\n"
}

func ApplySettings(group string, changes map[string]string, log io.Writer) error {
	fields := settingsFor(group)
	for key, value := range changes {
		if !slices.ContainsFunc(fields, func(f Setting) bool { return f.Key == key }) || strings.ContainsAny(value, "\x00\r\n") {
			return fmt.Errorf("不支持的 Redis 参数 %s", key)
		}
		if key == "appendfsync" && strings.TrimSpace(value) == "" {
			value = "everysec"
		}
		changes[key] = strings.TrimSpace(value)
	}
	old, err := ReadConfig()
	if err != nil {
		return err
	}
	return SaveConfig(replaceSettings(old, changes), log)
}

func probeConfig(text string, log io.Writer) error {
	worker, err := ensureUser(workerUser, log)
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(root(), ".cfg-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := os.Chown(tmp, 0, worker.gid); err != nil {
		return err
	}
	if err := os.Chmod(tmp, 0o750); err != nil {
		return err
	}
	data := filepath.Join(tmp, "data")
	if err := privateDir(data, worker); err != nil {
		return err
	}
	path := filepath.Join(tmp, "redis.conf")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		return err
	}
	socket := filepath.Join(data, "probe.sock")
	if len(socket) >= 108 {
		return fmt.Errorf("面板数据目录过长，无法校验 Redis 配置")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "runuser", "-u", workerUser, "--", filepath.Join(Prefix(), "bin", "redis-server"), path,
		"--port", "0", "--unixsocket", socket, "--dir", data, "--supervised", "no", "--appendonly", "no", "--save", "", "--aclfile", "")
	cmd.Env = util.ChildEnv()
	cmd.Stdout, cmd.Stderr = log, log
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	defer func() { cancel(); <-done }()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for ctx.Err() == nil {
		c, err := dialRedis(ctx, socket)
		if err == nil {
			reply, err := c.call("PING")
			if err == nil && reply == "PONG" {
				_, _ = c.call("SHUTDOWN", "NOSAVE")
				_ = c.Close()
				return nil
			}
			_ = c.Close()
		}
		select {
		case <-done:
			return fmt.Errorf("候选 Redis 未启动，请查看任务日志")
		case <-ctx.Done():
		case <-ticker.C:
		}
	}
	return fmt.Errorf("候选 Redis 配置未通过启动检查")
}

func SaveConfig(text string, log io.Writer) error {
	if !ownUnit() {
		return fmt.Errorf("原生 Redis 未安装")
	}
	target, err := current()
	if err != nil {
		return err
	}
	old, err := ReadConfig()
	if err != nil {
		return err
	}
	values, err := parseSettings(text)
	if err != nil {
		return err
	}
	port, err := strconv.Atoi(values["port"])
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("Redis 端口无效")
	}
	if _, err := validateSettings(text, target, port); err != nil {
		return err
	}
	if old == text {
		return nil
	}
	oldPort, err := Port()
	if err != nil {
		return err
	}
	if port != oldPort {
		if err := checkPort(port); err != nil {
			return err
		}
	}
	previous, err := parseSettings(old)
	if err != nil {
		return err
	}
	oldDBs, newDBs := databaseCount(previous), databaseCount(values)
	if newDBs < oldDBs {
		return fmt.Errorf("不能缩减逻辑库数量，避免丢弃已有库的数据")
	}
	if err := probeConfig(text, log); err != nil {
		return err
	}
	running := Status() == "running"
	if running {
		if err := stopForMaintenance(); err != nil {
			return err
		}
	}
	start := func() error {
		if running {
			return control("start")
		}
		return nil
	}
	if err := util.AtomicWriteString(ConfigPath(), text, 0o644); err != nil {
		return errors.Join(err, start())
	}
	if err := start(); err != nil {
		if stopErr := stopForMaintenance(); stopErr != nil {
			return errors.Join(err, stopErr)
		}
		if restoreErr := util.AtomicWriteString(ConfigPath(), old, 0o644); restoreErr != nil {
			return errors.Join(err, restoreErr)
		}
		return errors.Join(fmt.Errorf("应用失败，已恢复原配置: %w", err), start())
	}
	fmt.Fprintln(log, "Redis 配置已保存")
	return nil
}

func databaseCount(values map[string]string) int {
	n, err := strconv.Atoi(values["databases"])
	if err != nil || n < 1 || n > 1024 {
		return 16
	}
	return n
}
