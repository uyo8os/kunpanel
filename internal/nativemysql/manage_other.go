//go:build !linux

package nativemysql

import (
	"fmt"
	"os"
	"os/exec"
)

func asMySQLWorker(cmd *exec.Cmd, worker owner) error {
	return fmt.Errorf("原生 MySQL 仅支持 Linux")
}

func exchangePaths(a, b string) error { return fmt.Errorf("原生 MySQL 仅支持 Linux") }

func checkStorageParent(path string) error { return fmt.Errorf("原生 MySQL 仅支持 Linux") }

func OpenErrorLog() (*os.File, error) { return nil, fmt.Errorf("原生 MySQL 仅支持 Linux") }
