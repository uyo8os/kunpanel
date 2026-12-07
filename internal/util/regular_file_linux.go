package util

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// OpenRegularFile opens a file for reading without following a final symlink
// or blocking on pipes.
func OpenRegularFile(path string) (*os.File, error) {
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_CLOEXEC|unix.O_NONBLOCK|unix.O_NOFOLLOW, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	f := os.NewFile(uintptr(fd), path)
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		f.Close()
		return nil, fmt.Errorf("不是普通文件: %s", path)
	}
	return f, nil
}
