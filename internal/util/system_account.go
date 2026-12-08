package util

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const systemAccountHome = "/nonexistent"

var systemAccountShells = []string{"/usr/sbin/nologin", "/sbin/nologin", "/usr/bin/nologin", "/bin/false"}

// EnsureSystemAccount creates a locked, unprivileged local service account.
func EnsureSystemAccount(name, comment string) error {
	ready, err := VerifySystemAccount("/etc", name, comment, RunWithTimeout)
	if err != nil || ready {
		return err
	}
	for _, shell := range systemAccountShells {
		info, err := os.Stat(shell)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
			continue
		}
		_, createErr := RunWithTimeout(10*time.Second, "useradd", "--system", "--user-group",
			"--no-create-home", "--home-dir", systemAccountHome, "--shell", shell, "--comment",
			comment, name)
		ready, err := VerifySystemAccount("/etc", name, comment, RunWithTimeout)
		if err != nil {
			return err
		}
		if ready {
			return nil
		}
		if createErr != nil {
			return fmt.Errorf("无法创建系统账号 %s: %w", name, createErr)
		}
		return fmt.Errorf("创建后找不到系统账号 %s", name)
	}
	return fmt.Errorf("找不到用于系统账号的禁用登录程序")
}

func localAccountFields(data []byte, name string, count int) []string {
	for line := range strings.SplitSeq(string(data), "\n") {
		fields := strings.Split(line, ":")
		if len(fields) == count && fields[0] == name {
			return fields
		}
	}
	return nil
}

func VerifySystemAccount(dir, name, comment string, run func(time.Duration, string, ...string) (string, error)) (bool, error) {
	passwd, err := os.ReadFile(filepath.Join(dir, "passwd"))
	if err != nil {
		return false, err
	}
	account := localAccountFields(passwd, name, 7)
	if account == nil {
		return false, nil
	}
	uid, uidErr := strconv.ParseUint(account[2], 10, 32)
	gid, gidErr := strconv.ParseUint(account[3], 10, 32)
	conflict := func(reason string) (bool, error) {
		return false, fmt.Errorf("系统账号 %s 校验失败：%s", name, reason)
	}
	if uidErr != nil || gidErr != nil || uid == 0 || gid == 0 || account[1] != "x" ||
		account[4] != comment || account[5] != systemAccountHome || !slices.Contains(systemAccountShells, account[6]) {
		return conflict("同名账号的身份或登录设置不符合要求")
	}
	for line := range strings.SplitSeq(string(passwd), "\n") {
		fields := strings.Split(line, ":")
		if len(fields) == 7 && fields[0] != name && (fields[2] == account[2] || fields[3] == account[3]) {
			return conflict("UID 或主组与其他本地账号共用")
		}
	}
	groupData, err := os.ReadFile(filepath.Join(dir, "group"))
	if err != nil {
		return false, err
	}
	group := localAccountFields(groupData, name, 4)
	if group == nil || group[2] != account[3] || (group[3] != "" && group[3] != name) {
		return conflict("缺少独立的同名用户组")
	}
	for line := range strings.SplitSeq(string(groupData), "\n") {
		fields := strings.Split(line, ":")
		if len(fields) == 4 && fields[0] != name && fields[2] == account[3] {
			return conflict("主组 GID 与其他组共用")
		}
	}
	shadowData, err := os.ReadFile(filepath.Join(dir, "shadow"))
	if err != nil {
		return false, err
	}
	shadow := localAccountFields(shadowData, name, 9)
	if shadow == nil || !strings.HasPrefix(shadow[1], "!") && !strings.HasPrefix(shadow[1], "*") {
		return conflict("密码未锁定")
	}
	for _, check := range []struct{ flag, want string }{{"-u", account[2]}, {"-G", account[3]}} {
		out, err := run(3*time.Second, "id", check.flag, name)
		if err != nil || strings.TrimSpace(out) != check.want {
			return conflict("系统解析的 UID 或用户组不符合要求")
		}
	}
	return true, nil
}
