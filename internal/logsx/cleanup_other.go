//go:build !linux

package logsx

import (
	"os"
	"strconv"
)

func canClean(info os.FileInfo) bool { return info.Mode().IsRegular() }

func fileIdentity(info os.FileInfo) string { return strconv.FormatInt(info.ModTime().UnixNano(), 10) }

func openLogForCleanup(root *os.Root, name string) (*os.File, error) {
	return root.OpenFile(name, os.O_WRONLY, 0)
}
