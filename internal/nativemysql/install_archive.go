package nativemysql

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Keep the managed files together on the same filesystem. Data moved through
// MoveStorage remains at its external path, which the archive still links to.
func archiveRetained() (string, error) {
	active := root()
	info, err := os.Lstat(active)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("找不到可归档的 MySQL 安装目录：%s", active)
	}
	if _, err := os.Lstat(Prefix()); err != nil {
		return "", fmt.Errorf("无法找到保留的 MySQL 实例，请刷新重装信息：%w", err)
	}

	archives := filepath.Join(filepath.Dir(active), "mysql-archives")
	if err := os.Mkdir(archives, 0o700); err != nil && !os.IsExist(err) {
		return "", err
	}
	info, err = os.Lstat(archives)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0o022 != 0 {
		return "", fmt.Errorf("MySQL 归档路径不可用：%s", archives)
	}
	slot, err := os.MkdirTemp(archives, time.Now().Format("20060102-150405")+"-")
	if err != nil {
		return "", err
	}
	defer os.Remove(slot) // Removes the empty slot on failure.
	// Convert older absolute links so they still resolve after the rename.
	if target, err := os.Readlink(Prefix()); err == nil && filepath.IsAbs(target) && pathContains(active, target) {
		if err := setCurrent(target); err != nil {
			return "", err
		}
	}
	archive := filepath.Join(slot, "mysql")
	if err := os.Rename(active, archive); err != nil {
		return "", fmt.Errorf("无法归档旧 MySQL 实例：%w", err)
	}
	return archive, nil
}

func rollbackFreshInstall(archive string, installErr error) error {
	if _, err := os.Lstat(unitPath()); !os.IsNotExist(err) {
		return fmt.Errorf("无法确认新服务已卸载，旧实例保留在 %s：%w", archive, installErr)
	}
	if err := restoreInstallArchive(archive); err != nil {
		return errors.Join(installErr, fmt.Errorf("归位旧实例失败，旧实例保留在 %s：%w", archive, err))
	}
	return fmt.Errorf("全新安装失败，旧实例已放回原路径，可重新恢复：%w", installErr)
}

func restoreInstallArchive(archive string) error {
	active := root()
	if _, err := os.Lstat(active); err == nil {
		failed := filepath.Join(filepath.Dir(archive), "failed-install")
		if err := os.Rename(active, failed); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	return os.Rename(archive, active)
}
