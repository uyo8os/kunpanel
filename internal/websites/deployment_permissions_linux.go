package websites

import (
	"fmt"
	"io/fs"
	"os"
	"strings"
	"syscall"
)

func repairDeploymentPermissions(path, username string) ([]string, error) {
	worker, err := nativePHPWorkerIdentity(username)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	info, err := root.Stat(".")
	if err != nil {
		return nil, err
	}
	device := info.Sys().(*syscall.Stat_t).Dev
	dirs := []string{}
	for _, name := range []string{"storage", "bootstrap/cache", "config", "public/theme"} {
		changed, err := repairOwnedDirectory(root, name, worker, device)
		if err != nil {
			return dirs, fmt.Errorf("修复 %s 的属主失败: %w", name, err)
		}
		if changed {
			dirs = append(dirs, name)
		}
	}
	return dirs, nil
}

func repairOwnedDirectory(root *os.Root, name string, worker phpWorkerIdentity, device uint64) (bool, error) {
	var part string
	var expected os.FileInfo
	for _, component := range strings.Split(name, "/") {
		part = strings.TrimPrefix(part+"/"+component, "/")
		info, err := root.Lstat(part)
		if os.IsNotExist(err) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		if !info.IsDir() || info.Sys().(*syscall.Stat_t).Dev != device {
			return false, nil
		}
		expected = info
	}
	dir, err := root.OpenRoot(name)
	if err != nil {
		return false, err
	}
	defer dir.Close()
	opened, err := dir.Stat(".")
	if err != nil {
		return false, err
	}
	if !os.SameFile(expected, opened) {
		return false, fmt.Errorf("目录在修复期间发生变化，请重试")
	}
	err = fs.WalkDir(dir.FS(), ".", func(rel string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() && !entry.Type().IsRegular() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		stat := info.Sys().(*syscall.Stat_t)
		if stat.Dev != device && entry.IsDir() {
			return fs.SkipDir
		}
		if stat.Dev != device || !entry.IsDir() && stat.Nlink != 1 || int(stat.Uid) == worker.uid && int(stat.Gid) == worker.gid {
			return nil
		}
		// Use an open descriptor for the ownership change. Concurrent renames
		// and symlink replacement cannot redirect Chown to a different file.
		file, err := dir.OpenFile(rel, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
		if err != nil {
			return err
		}
		defer file.Close()
		current, err := file.Stat()
		if err != nil {
			return err
		}
		if !os.SameFile(info, current) {
			return fmt.Errorf("路径 %s 在修复期间发生变化，请重试", rel)
		}
		return file.Chown(worker.uid, worker.gid)
	})
	return err == nil, err
}
