//go:build !linux

package nativeredis

import (
	"fmt"
	"os"
)

func OpenSnapshot() (*os.File, error) {
	return nil, fmt.Errorf("原生 Redis 仅支持 Linux")
}
