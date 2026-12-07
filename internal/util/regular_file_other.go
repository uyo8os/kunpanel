//go:build !linux

package util

import (
	"fmt"
	"os"
)

func OpenRegularFile(path string) (*os.File, error) {
	st, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("不是普通文件: %s", path)
	}
	return os.Open(path)
}
