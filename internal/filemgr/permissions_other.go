//go:build !linux

package filemgr

import (
	"context"
	"os"
)

const fileOwnershipSupported = false

func fileOwnerIDs(os.FileInfo) (uint32, uint32, bool) { return 0, 0, false }

func localFileAccounts() ([]string, []string, error) { return nil, nil, nil }

func changePathPermissions(_ context.Context, path string, _, _ int, edit modeEdit, _ bool, result *FilePermissionResult) {
	info, err := os.Lstat(path)
	if err != nil {
		result.fail(path, err)
		return
	}
	if !info.IsDir() && !info.Mode().IsRegular() {
		result.Skipped++
		return
	}
	mode := os.FileMode(*edit.absolute)
	if info.Mode().Perm() == mode {
		return
	}
	if err := Chmod(path, mode); err != nil {
		result.fail(path, err)
		return
	}
	result.Updated++
}
