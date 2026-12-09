//go:build linux

package util

import (
	"os"
	"syscall"
)

func CopyFileOwner(dst *os.File, previous os.FileInfo) error {
	info, err := dst.Stat()
	if err != nil {
		return err
	}
	old, current := previous.Sys().(*syscall.Stat_t), info.Sys().(*syscall.Stat_t)
	if old.Uid == current.Uid && old.Gid == current.Gid {
		return nil
	}
	return dst.Chown(int(old.Uid), int(old.Gid))
}
