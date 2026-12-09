package nativemysql

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

var slowQuerySeconds = regexp.MustCompile(`^[0-9]{1,8}(\.[0-9]{1,6})?$`)

type SlowLogSettings struct {
	Enabled   bool   `json:"enabled"`
	Threshold string `json:"long_query_time"`
	Path      string `json:"path"`
	Output    string `json:"output"`
	Running   bool   `json:"running"`
}

func SlowLog(ctx context.Context) (SlowLogSettings, error) {
	var info SlowLogSettings
	content, err := ReadConfig()
	if err != nil {
		return info, err
	}
	options, err := parseConfig(content)
	if err != nil {
		return info, err
	}
	setting, set := options["slow_query_log"]
	info.Enabled = set && strings.Contains("|1|on|true|", "|"+strings.ToLower(strings.Trim(setting.value, `"'`))+"|") || set && setting.value == ""
	info.Threshold = strings.Trim(options["long_query_time"].value, `"'`)
	if info.Threshold == "" {
		info.Threshold = "10"
	}
	info.Output = strings.Trim(options["log_output"].value, `"'`)
	if info.Output == "" {
		info.Output = "FILE"
	}
	info.Path = strings.Trim(options["slow_query_log_file"].value, `"'`)
	if Status() == "running" {
		values, err := mysqlRows(ctx, "SHOW GLOBAL VARIABLES WHERE Variable_name IN ('slow_query_log','long_query_time','slow_query_log_file','log_output')")
		if err != nil {
			return info, err
		}
		info.Enabled = strings.EqualFold(values["slow_query_log"], "ON")
		info.Threshold, info.Path, info.Output = values["long_query_time"], values["slow_query_log_file"], values["log_output"]
		info.Running = true
	}
	if info.Path == "" {
		info.Path = filepath.Join(filepath.Dir(ErrorLogPath()), "slow-query.log")
	} else if !filepath.IsAbs(info.Path) {
		info.Path = filepath.Join(DataDir(), info.Path)
	}
	return info, nil
}

func (s SlowLogSettings) Uses(destination string) bool {
	return slices.Contains(strings.Split(strings.ToUpper(s.Output), ","), destination)
}

func ReadSlowLogTable(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	const query = `SELECT CONCAT('# Time: ', start_time, '  Query_time: ', query_time, '  Database: ', db, '\n', LEFT(CONVERT(sql_text USING utf8mb4), 1024)) FROM mysql.slow_log ORDER BY start_time DESC LIMIT 100`
	cmd, err := Command(ctx, "mysql", "--batch", "--raw", "--skip-column-names", "--execute="+query)
	if err != nil {
		return "", err
	}
	data, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("读取 mysql.slow_log 失败: %w: %s", err, strings.TrimSpace(string(data)))
	}
	return string(data), nil
}

func IsManagedSlowLog(path string) bool {
	real, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return false
	}
	for _, dir := range []string{DataDir(), filepath.Dir(ErrorLogPath())} {
		allowed, err := filepath.EvalSymlinks(dir)
		if err == nil && pathContains(allowed, filepath.Join(real, filepath.Base(path))) {
			return true
		}
	}
	return false
}

func SaveSlowLog(enabled bool, seconds string) error {
	seconds = strings.TrimSpace(seconds)
	number, err := strconv.ParseFloat(seconds, 64)
	if err != nil || !slowQuerySeconds.MatchString(seconds) || number > 31536000 {
		return fmt.Errorf("慢查询阈值须为 0 到 31536000 秒，最多 6 位小数")
	}
	mu.Lock()
	defer mu.Unlock()
	if !Installed() {
		return fmt.Errorf("未安装原生 MySQL")
	}
	old, mode, err := loadConfig()
	if err != nil {
		return err
	}
	options, err := parseConfig(old)
	if err != nil {
		return err
	}
	port, err := strconv.Atoi(options["port"].value)
	if err != nil {
		return err
	}
	settings := map[string]string{"slow_query_log": "OFF", "long_query_time": strconv.FormatFloat(number, 'f', -1, 64)}
	if enabled {
		settings["slow_query_log"] = "ON"
		if _, exists := options["slow_query_log_file"]; !exists {
			settings["slow_query_log_file"] = strconv.Quote(filepath.Join(filepath.Dir(ErrorLogPath()), "slow-query.log"))
		}
	}
	return saveConfigLocked(old, editConfig(old, options, settings), mode, port)
}
