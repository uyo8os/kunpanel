//go:build !linux

package nativeftp

import "os"

func owner(info os.FileInfo) (int, int) { return -1, -1 }
