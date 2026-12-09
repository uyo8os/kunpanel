//go:build !linux

package util

import "os"

func CopyFileOwner(dst *os.File, previous os.FileInfo) error { return nil }
