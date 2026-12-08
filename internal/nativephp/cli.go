package nativephp

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

const cliPath = "/usr/bin/php"

type CLIVersion struct {
	Minor   string `json:"minor"`
	Version string `json:"version"`
}

type CLIState struct {
	Available bool         `json:"available"`
	Selected  string       `json:"selected"`
	Versions  []CLIVersion `json:"versions"`
}

func CLIStatus() CLIState {
	state := CLIState{Available: runtime.GOOS == "linux" && os.Geteuid() == 0, Versions: []CLIVersion{}}
	if !state.Available {
		return state
	}
	state.Selected = cliSelectedMinor(cliPath)
	for _, minor := range minors {
		if version := CurrentVersion(minor); Installed(minor) && version != "" {
			state.Versions = append(state.Versions, CLIVersion{Minor: minor, Version: version})
		}
	}
	return state
}

func SetCLI(minor string) error {
	mu.Lock()
	defer mu.Unlock()
	if runtime.GOOS != "linux" || os.Geteuid() != 0 {
		return fmt.Errorf("设置系统 PHP CLI 需要 Linux root 权限")
	}
	if minor != "" {
		branch, err := Minor(minor)
		if err != nil || branch != minor || !Installed(minor) {
			return fmt.Errorf("请选择已安装的原生 PHP 分支")
		}
		if info, err := os.Stat(Binary(minor)); err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
			return fmt.Errorf("所选 PHP 的 CLI 程序不可执行")
		}
	}
	return setCLILink(cliPath, minor)
}

func cliSelectedMinor(path string) string {
	target, err := os.Readlink(path)
	if err == nil {
		for _, minor := range minors {
			if target == Binary(minor) {
				return minor
			}
		}
	}
	return ""
}

func setCLILink(path, minor string) error {
	current := cliSelectedMinor(path)
	if current == minor {
		return nil
	}
	backup := path + ".kunpanel-original"
	if minor == "" {
		if _, err := os.Lstat(backup); err == nil {
			return os.Rename(backup, path)
		} else if !os.IsNotExist(err) {
			return err
		}
		return os.Remove(path)
	}

	temp, err := os.MkdirTemp(filepath.Dir(path), ".kunpanel-php-cli-")
	if err != nil {
		return err
	}
	defer os.Remove(temp)
	link := filepath.Join(temp, "php")
	if err := os.Symlink(Binary(minor), link); err != nil {
		return err
	}
	defer os.Remove(link)

	if current == "" {
		if err := savePreviousCLI(path, backup); err != nil {
			return err
		}
	}
	return os.Rename(link, path)
}

func savePreviousCLI(path, backup string) error {
	info, err := os.Lstat(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if saved, err := os.Lstat(backup); err == nil {
		if info != nil && os.SameFile(info, saved) {
			return nil
		}
		if info != nil && info.Mode()&os.ModeSymlink != 0 && saved.Mode()&os.ModeSymlink != 0 {
			original, e1 := os.Readlink(path)
			previous, e2 := os.Readlink(backup)
			if e1 == nil && e2 == nil && original == previous {
				return nil
			}
		}
		return fmt.Errorf("系统 PHP 已被其他操作修改，原始入口保存在 %s", backup)
	} else if !os.IsNotExist(err) {
		return err
	}
	if info == nil {
		return nil
	}
	if info.Mode()&os.ModeSymlink != 0 {
		target, err := os.Readlink(path)
		if err != nil {
			return err
		}
		return os.Symlink(target, backup)
	}
	if info.Mode().IsRegular() {
		return os.Link(path, backup)
	}
	return fmt.Errorf("无法保存系统 PHP 原有入口 %s", path)
}
