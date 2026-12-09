//go:build linux

package filemgr

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

const fileOwnershipSupported = true

func fileOwnerIDs(info os.FileInfo) (uint32, uint32, bool) {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, false
	}
	return stat.Uid, stat.Gid, true
}

func localFileAccounts() ([]string, []string, error) {
	readNames := func(path string) ([]string, error) {
		content, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var names []string
		for line := range strings.SplitSeq(string(content), "\n") {
			name, _, found := strings.Cut(line, ":")
			if found && name != "" && !strings.ContainsAny(name, " \t\r+#") {
				names = append(names, name)
			}
		}
		sort.Strings(names)
		return names, nil
	}
	users, userErr := readNames("/etc/passwd")
	groups, groupErr := readNames("/etc/group")
	return users, groups, errors.Join(userErr, groupErr)
}

type permissionWalk struct {
	ctx       context.Context
	edit      modeEdit
	uid       int
	gid       int
	device    uint64
	mount     uint64
	recursive bool
	result    *FilePermissionResult
}

func mountID(fd int) uint64 {
	var stat unix.Statx_t
	if unix.Statx(fd, "", unix.AT_EMPTY_PATH, unix.STATX_MNT_ID, &stat) != nil || stat.Mask&unix.STATX_MNT_ID == 0 {
		return 0
	}
	return stat.Mnt_id
}

func changePathPermissions(ctx context.Context, path string, uid, gid int, edit modeEdit, recursive bool, result *FilePermissionResult) {
	fd, err := unix.Open(path, unix.O_PATH|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
	if err != nil {
		result.fail(path, err)
		return
	}
	defer unix.Close(fd)
	var stat unix.Stat_t
	if err := unix.Fstat(fd, &stat); err != nil {
		result.fail(path, err)
		return
	}
	walk := permissionWalk{ctx: ctx, edit: edit, uid: uid, gid: gid,
		device: uint64(stat.Dev), mount: mountID(fd), recursive: recursive, result: result}
	walk.apply(fd, path, stat, false)
}

// Work on an O_PATH descriptor so replacing a directory entry with a symlink
// during the walk cannot redirect chmod or chown to a different inode.
func (w permissionWalk) apply(fd int, path string, stat unix.Stat_t, child bool) {
	typeBits := stat.Mode & unix.S_IFMT
	if typeBits != unix.S_IFREG && typeBits != unix.S_IFDIR {
		w.result.Skipped++
		return
	}
	if child {
		if uint64(stat.Dev) != w.device {
			w.result.Skipped++
			return
		}
		if w.mount != 0 {
			if currentMount := mountID(fd); currentMount != 0 && currentMount != w.mount {
				w.result.Skipped++
				return
			}
		}
	}
	directory := typeBits == unix.S_IFDIR
	if directory && w.recursive {
		w.children(fd, path)
		if err := unix.Fstat(fd, &stat); err != nil {
			w.result.fail(path, err)
			return
		}
	}
	if w.ctx.Err() != nil {
		return
	}
	changed := false
	if w.uid != -1 && uint32(w.uid) != stat.Uid || w.gid != -1 && uint32(w.gid) != stat.Gid {
		if err := unix.Fchownat(fd, "", w.uid, w.gid, unix.AT_EMPTY_PATH); err != nil {
			w.result.fail(path, fmt.Errorf("设置所有者或用户组失败: %w", err))
			return
		}
		changed = true
	}
	if w.edit.absolute != nil || len(w.edit.clauses) > 0 {
		// Linux can clear special mode bits on chown. A symbolic edit starts
		// from the mode actually in effect after the ownership change.
		if changed {
			if err := unix.Fstat(fd, &stat); err != nil {
				w.result.Updated++
				w.result.fail(path, err)
				return
			}
		}
		current := stat.Mode & 0o7777
		if mode := w.edit.apply(current, directory); mode != current {
			if err := unix.Chmod("/proc/self/fd/"+strconv.Itoa(fd), mode); err != nil {
				if changed {
					w.result.Updated++
				}
				w.result.fail(path, fmt.Errorf("设置权限失败: %w", err))
				return
			}
			changed = true
		}
	}
	if changed {
		w.result.Updated++
	}
}

func (w permissionWalk) children(fd int, path string) {
	readdir, err := unix.Openat(fd, ".", unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		w.result.fail(path, fmt.Errorf("读取子目录失败: %w", err))
		return
	}
	dir := os.NewFile(uintptr(readdir), path)
	defer dir.Close()
	for w.ctx.Err() == nil {
		names, err := dir.Readdirnames(128)
		for _, name := range names {
			if w.ctx.Err() != nil {
				return
			}
			item := filepath.Join(path, name)
			child, openErr := unix.Openat(readdir, name, unix.O_PATH|unix.O_CLOEXEC|unix.O_NOFOLLOW, 0)
			if openErr != nil {
				w.result.fail(item, openErr)
				continue
			}
			var stat unix.Stat_t
			if err := unix.Fstat(child, &stat); err != nil {
				w.result.fail(item, err)
			} else {
				w.apply(child, item, stat, true)
			}
			_ = unix.Close(child)
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				w.result.fail(path, err)
			}
			return
		}
	}
}
