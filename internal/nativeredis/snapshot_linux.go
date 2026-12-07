package nativeredis

import (
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

func OpenSnapshot() (*os.File, error) {
	path := filepath.Join(DataDir(), "dump.rdb")
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	f := os.NewFile(uintptr(fd), path)
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		f.Close()
		return nil, fmt.Errorf("Redis RDB 快照不是普通文件")
	}
	return f, nil
}
