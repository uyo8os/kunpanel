package nativemysql

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"kunpanel/internal/util"
)

type configOption struct {
	line    int
	value   string
	comment string
}

func splitOptionComment(raw string) (string, string) {
	var quote byte
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		switch {
		case c == '\\' && quote != 0:
			i++
		case c == quote:
			quote = 0
		case quote == 0 && (c == '\'' || c == '"'):
			quote = c
		case quote == 0 && c == '#':
			return raw[:i], raw[i:]
		}
	}
	return raw, ""
}

func parseConfig(content string) (map[string]configOption, error) {
	options := make(map[string]configOption)
	group := ""
	for i, raw := range strings.Split(content, "\n") {
		main, comment := splitOptionComment(raw)
		line := strings.TrimSpace(main)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			group = line[1 : len(line)-1]
			if group != "mysqld" {
				return nil, fmt.Errorf("第 %d 行：面板管理的 my.cnf 使用 [mysqld] 配置组", i+1)
			}
			continue
		}
		if group != "mysqld" || strings.HasPrefix(line, "!") {
			return nil, fmt.Errorf("第 %d 行：请在 [mysqld] 中填写选项，面板管理的配置不支持 include", i+1)
		}
		key, value, _ := strings.Cut(line, "=")
		key = strings.TrimPrefix(strings.ReplaceAll(strings.TrimSpace(key), "-", "_"), "loose_")
		if key == "" || strings.ContainsAny(key, " \t") {
			return nil, fmt.Errorf("第 %d 行：配置项名称无效", i+1)
		}
		if _, exists := options[key]; exists {
			return nil, fmt.Errorf("配置项 %s 重复", key)
		}
		options[key] = configOption{i, strings.TrimSpace(value), comment}
	}
	return options, nil
}

func validateConfig(content string, port int) (map[string]configOption, error) {
	if len(content) > 256<<10 || strings.ContainsRune(content, 0) {
		return nil, fmt.Errorf("配置文件过大或包含非法字符")
	}
	options, err := parseConfig(content)
	if err != nil {
		return nil, err
	}
	required, err := parseConfig(configContents(Branch(Version()), port))
	if err != nil {
		return nil, err
	}
	for _, key := range []string{"basedir", "datadir", "socket", "pid_file", "log_error", "bind_address", "port", "local_infile", "secure_file_priv", "mysqlx"} {
		want, managed := required[key]
		got, exists := options[key]
		if managed != exists || (managed && got.value != want.value) {
			return nil, fmt.Errorf("%s 由面板管理，请使用对应的管理页修改", key)
		}
	}
	for key := range options {
		if key == "init_file" || key == "skip_grant_tables" || key == "skip_networking" || key == "user" ||
			key == "admin_address" || strings.HasPrefix(key, "mysqlx_") {
			return nil, fmt.Errorf("面板实例不支持配置 %s", key)
		}
	}
	return options, nil
}

func loadConfig() (string, os.FileMode, error) {
	fi, err := os.Lstat(ConfigPath())
	if err != nil {
		return "", 0, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > 256<<10 {
		return "", 0, fmt.Errorf("my.cnf 不是普通配置文件或文件过大")
	}
	content, err := os.ReadFile(ConfigPath())
	return string(content), fi.Mode().Perm(), err
}

func ReadConfig() (string, error) {
	content, _, err := loadConfig()
	return content, err
}

func Port() (int, error) {
	content, err := ReadConfig()
	if err != nil {
		return 0, err
	}
	options, err := parseConfig(content)
	if err != nil {
		return 0, err
	}
	port, err := strconv.Atoi(options["port"].value)
	if err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("my.cnf 中的端口无效")
	}
	return port, nil
}

func editConfig(content string, options map[string]configOption, values map[string]string) string {
	lines := strings.Split(content, "\n")
	for _, key := range sortedKeys(values) {
		if old, exists := options[key]; exists {
			leading := lines[old.line][:len(lines[old.line])-len(strings.TrimLeft(lines[old.line], " \t"))]
			if values[key] == "" {
				lines[old.line] = leading + old.comment
			} else {
				lines[old.line] = leading + key + "=" + values[key]
				if old.comment != "" {
					lines[old.line] += " " + old.comment
				}
			}
		} else if values[key] != "" {
			lines = append(lines, key+"="+values[key])
		}
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\r\n") + "\n"
}

func checkCandidate(content string) error {
	worker, err := mysqlOwner(io.Discard)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(root(), ".mysql-config-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, writeErr := tmp.WriteString(content)
	if err := errors.Join(writeErr, tmp.Chown(worker.uid, worker.gid), tmp.Close()); err != nil {
		return err
	}
	args := []string{"--defaults-file=" + tmp.Name()}
	if Branch(Version()) == "5.7" {
		args = append(args, "--verbose", "--help")
	} else {
		args = append(args, "--validate-config")
	}
	out, err := mysqldOutput(worker, 30*time.Second, args...)
	if err == nil && !strings.Contains(out, "[ERROR]") {
		return nil
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	var detail []string
	for _, line := range lines {
		if strings.Contains(line, "[ERROR]") || strings.Contains(line, "unknown ") {
			detail = append(detail, line)
		}
	}
	if len(detail) == 0 {
		detail = lines[max(0, len(lines)-5):]
	}
	return fmt.Errorf("MySQL 配置校验失败：%s", strings.Join(detail, "\n"))
}

func startAndVerify() error {
	if err := service("start"); err != nil {
		return err
	}
	return waitForClient(Prefix(), Socket(), credentialPath(), nil, 90*time.Second)
}

func saveConfigLocked(old, candidate string, mode os.FileMode, port int) error {
	if _, err := validateConfig(candidate, port); err != nil {
		return err
	}
	if old == candidate {
		return nil
	}
	if err := checkCandidate(candidate); err != nil {
		return err
	}
	running := Status() == "running"
	if running {
		if err := service("stop"); err != nil {
			return err
		}
	}
	if err := util.AtomicWriteString(ConfigPath(), candidate, mode); err != nil {
		if running {
			err = errors.Join(err, startAndVerify())
		}
		return err
	}
	if !running {
		return nil
	}
	if err := startAndVerify(); err != nil {
		if stopErr := service("stop"); stopErr != nil {
			return errors.Join(err, stopErr)
		}
		if restoreErr := util.AtomicWriteString(ConfigPath(), old, mode); restoreErr != nil {
			return errors.Join(err, restoreErr)
		}
		if restoreErr := startAndVerify(); restoreErr != nil {
			return errors.Join(err, restoreErr)
		}
		return fmt.Errorf("新配置启动失败，已恢复原配置及服务：%w", err)
	}
	return nil
}

func SaveConfig(content string) error {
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
	return saveConfigLocked(old, content, mode, port)
}

func ChangePort(port int) error {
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
	if options["port"].value == strconv.Itoa(port) {
		return nil
	}
	if err := checkPort(port); err != nil {
		return err
	}
	return saveConfigLocked(old, editConfig(old, options, map[string]string{"port": strconv.Itoa(port)}), mode, port)
}

func ErrorLogPath() string { return filepath.Join(root(), "logs", "mysql.log") }
