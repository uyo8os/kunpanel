//go:build !linux

package filemgr

import (
	"io"
	"os"
)

func extractHere(src io.ReaderAt, size int64, name string, dest *os.Root) error {
	return ExtractStaged(src, size, name, dest)
}
