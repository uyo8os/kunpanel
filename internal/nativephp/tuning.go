package nativephp

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var phpLimitSize = regexp.MustCompile(`^[0-9]{1,12}[KMG]?$`)

type RuntimeLimits struct {
	UploadMax string `json:"upload_max_filesize"`
	PostMax   string `json:"post_max_size"`
	Memory    string `json:"memory_limit"`
	Execution string `json:"max_execution_time"`
}

type PoolSettings struct {
	Mode        string `json:"mode"`
	MaxChildren int    `json:"max_children"`
	Start       int    `json:"start_servers"`
	MinSpare    int    `json:"min_spare_servers"`
	MaxSpare    int    `json:"max_spare_servers"`
}

func ErrorLogPath(minor string) string { return filepath.Join(root(minor), "php-fpm.log") }

func (p RuntimeLimits) values() map[string]string {
	return map[string]string{
		"upload_max_filesize": p.UploadMax, "post_max_size": p.PostMax,
		"memory_limit": p.Memory, "max_execution_time": p.Execution,
	}
}

var limitKeys = []string{"upload_max_filesize", "post_max_size", "memory_limit", "max_execution_time"}

func Limits(minor string) (RuntimeLimits, error) {
	if !Installed(minor) {
		return RuntimeLimits{}, fmt.Errorf("原生 PHP-FPM 未安装")
	}
	out, err := commandOutput(30*time.Second, FpmBinary(minor), "-i")
	if err != nil {
		return RuntimeLimits{}, fmt.Errorf("读取 PHP-FPM 生效配置失败: %w", err)
	}
	values := make(map[string]string)
	for line := range strings.SplitSeq(out, "\n") {
		name, rest, found := strings.Cut(strings.TrimSpace(line), " => ")
		if found {
			value, _, _ := strings.Cut(rest, " => ")
			values[name] = strings.TrimSpace(value)
		}
	}
	for _, key := range limitKeys {
		if values[key] == "" {
			return RuntimeLimits{}, fmt.Errorf("PHP-FPM 未返回 %s 的值", key)
		}
	}
	return RuntimeLimits{values["upload_max_filesize"], values["post_max_size"],
		values["memory_limit"], values["max_execution_time"]}, nil
}

func normalizedPHPSize(value string, unlimited bool) (string, uint64, error) {
	value = strings.ToUpper(strings.TrimSpace(value))
	if unlimited && value == "-1" {
		return value, 0, nil
	}
	if !phpLimitSize.MatchString(value) {
		return "", 0, fmt.Errorf("请输入整数或带 K、M、G 的大小")
	}
	var shift uint
	switch value[len(value)-1] {
	case 'K':
		shift = 10
	case 'M':
		shift = 20
	case 'G':
		shift = 30
	}
	amount, suffix := value, ""
	if shift != 0 {
		amount, suffix = value[:len(value)-1], value[len(value)-1:]
	}
	number, err := strconv.ParseUint(amount, 10, 63)
	if err != nil || number > ((1<<63)-1)>>shift {
		return "", 0, fmt.Errorf("设置的大小超出范围")
	}
	return strconv.FormatUint(number, 10) + suffix, number << shift, nil
}

func SetLimits(minor string, req RuntimeLimits) (bool, error) {
	values := req.values()
	sizes := make(map[string]uint64)
	for _, key := range limitKeys[:3] {
		value, bytes, err := normalizedPHPSize(values[key], key == "memory_limit")
		if err != nil {
			return false, fmt.Errorf("%s: %w", key, err)
		}
		values[key], sizes[key] = value, bytes
	}
	if sizes["post_max_size"] > 0 && sizes["post_max_size"] < sizes["upload_max_filesize"] {
		return false, fmt.Errorf("POST 请求上限不能小于单个上传文件上限")
	}
	seconds, err := strconv.ParseInt(strings.TrimSpace(req.Execution), 10, 32)
	if err != nil || seconds < 0 {
		return false, fmt.Errorf("执行超时必须为非负整数秒")
	}
	values["max_execution_time"] = strconv.FormatInt(seconds, 10)
	return activateTuning(minor, IniPath(minor), "", limitKeys, values, func() error {
		effective, err := Limits(minor)
		if err != nil {
			return err
		}
		for key, value := range effective.values() {
			if !strings.EqualFold(value, values[key]) {
				return fmt.Errorf("%s 被其他 PHP 配置覆盖，请检查 conf.d 中的设置", key)
			}
		}
		return nil
	})
}

var poolKeys = []string{"pm", "pm.max_children", "pm.start_servers", "pm.min_spare_servers", "pm.max_spare_servers"}

func Pool(minor string) (PoolSettings, error) {
	data, err := readRuntimeFile(ConfigPath(minor))
	if err != nil {
		return PoolSettings{}, err
	}
	values, _, _ := tuningDirectives(string(data), "www", poolKeys)
	if values["pm"] == "" {
		return PoolSettings{}, fmt.Errorf("未找到 PHP-FPM 的 [www] 进程池")
	}
	pool := PoolSettings{Mode: values["pm"]}
	pool.MaxChildren, _ = strconv.Atoi(values["pm.max_children"])
	pool.Start, _ = strconv.Atoi(values["pm.start_servers"])
	pool.MinSpare, _ = strconv.Atoi(values["pm.min_spare_servers"])
	pool.MaxSpare, _ = strconv.Atoi(values["pm.max_spare_servers"])
	return pool, nil
}

func SetPool(minor string, req PoolSettings) (bool, error) {
	if req.Mode != "dynamic" && req.Mode != "static" && req.Mode != "ondemand" {
		return false, fmt.Errorf("不支持的 FPM 进程模式")
	}
	if req.MaxChildren < 1 || req.MaxChildren > 65535 {
		return false, fmt.Errorf("最大进程数量需在 1 到 65535 之间")
	}
	values := map[string]string{"pm": req.Mode, "pm.max_children": strconv.Itoa(req.MaxChildren)}
	if req.Mode == "dynamic" {
		if req.MinSpare < 1 || req.MinSpare > req.Start || req.Start > req.MaxSpare || req.MaxSpare > req.MaxChildren {
			return false, fmt.Errorf("动态模式下，最小空闲进程数 ≤ 启动进程数 ≤ 最大空闲进程数 ≤ 最大进程数")
		}
		values["pm.start_servers"] = strconv.Itoa(req.Start)
		values["pm.min_spare_servers"] = strconv.Itoa(req.MinSpare)
		values["pm.max_spare_servers"] = strconv.Itoa(req.MaxSpare)
	}
	return activateTuning(minor, ConfigPath(minor), "www", poolKeys, values, nil)
}

// tuningDirectives finds the last effective assignments in the managed scope.
// An empty section means the global php.ini directives before per-path sections.
func tuningDirectives(content, section string, keys []string) (map[string]string, map[string]int, int) {
	values, positions := make(map[string]string), make(map[string]int)
	lines := strings.Split(content, "\n")
	end, active := -1, section == ""
	for i, line := range lines {
		line, _, _ = strings.Cut(line, ";")
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			heading := strings.ToLower(strings.TrimSpace(line[1 : len(line)-1]))
			if section == "" {
				group, _, _ := strings.Cut(heading, "=")
				if strings.TrimSpace(group) == "path" || strings.TrimSpace(group) == "host" {
					return values, positions, i
				}
			} else {
				if active {
					return values, positions, i
				}
				active = heading == section
			}
			continue
		}
		if !active {
			continue
		}
		end = i + 1
		key, value, ok := strings.Cut(line, "=")
		key = strings.TrimSpace(key)
		if ok {
			for _, target := range keys {
				if key == target {
					values[key], positions[key] = strings.Trim(strings.TrimSpace(value), `"'`), i
				}
			}
		}
	}
	if active {
		end = len(lines)
	}
	return values, positions, end
}

func activateTuning(minor, filename, section string, keys []string, values map[string]string, verify func() error) (bool, error) {
	old, err := readRuntimeFile(filename)
	if err != nil {
		return false, err
	}
	if old == nil || !Installed(minor) {
		return false, fmt.Errorf("读取原生 PHP 配置失败")
	}
	_, positions, end := tuningDirectives(string(old), section, keys)
	if end < 0 {
		return false, fmt.Errorf("未找到 PHP-FPM 的 [www] 进程池")
	}
	lines := strings.Split(string(old), "\n")
	var insert []string
	for _, key := range keys {
		value, present := values[key]
		if !present {
			continue
		}
		line := key + " = " + value
		if index, found := positions[key]; found {
			lines[index] = line
		} else {
			insert = append(insert, line)
		}
	}
	patched := append(append(append([]string{}, lines[:end]...), insert...), lines[end:]...)
	content := strings.TrimRight(strings.Join(patched, "\n"), "\r\n") + "\n"
	return activateRuntimeINI(minor, filename, old, []byte(content), func() error {
		if err := checkFPMConfig(minor); err != nil {
			return err
		}
		if verify != nil {
			return verify()
		}
		return nil
	})
}
