package nativemysql

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/unix"
)

func asMySQLWorker(cmd *exec.Cmd, worker owner) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uint32(worker.uid), Gid: uint32(worker.gid)}}
	return nil
}

func exchangePaths(a, b string) error {
	return unix.Renameat2(unix.AT_FDCWD, a, unix.AT_FDCWD, b, unix.RENAME_EXCHANGE)
}

func checkStorageParent(path string) error {
	for {
		var info unix.Stat_t
		if err := unix.Stat(path, &info); err != nil {
			return err
		}
		if info.Mode&unix.S_IFMT != unix.S_IFDIR || info.Uid != 0 ||
			info.Mode&0o022 != 0 && info.Mode&unix.S_ISVTX == 0 {
			return fmt.Errorf("目标目录的上级路径须由 root 管理：%s", path)
		}
		parent := filepath.Dir(path)
		if parent == path {
			return nil
		}
		path = parent
	}
}

func OpenErrorLog() (*os.File, error) {
	path := ErrorLogPath()
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	file := os.NewFile(uintptr(fd), path)
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		file.Close()
		return nil, fmt.Errorf("MySQL 错误日志不是普通文件")
	}
	return file, nil
}
