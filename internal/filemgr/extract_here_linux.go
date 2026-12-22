//go:build linux

package filemgr

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// PrivateStage keeps unpublished files on the destination filesystem.
func PrivateStage(parent *os.Root) (*os.Root, func(), error) {
	name := ".kunpanel-stage-" + rand.Text()
	if err := parent.Mkdir(name, 0o700); err != nil {
		return nil, nil, err
	}
	stage, err := parent.OpenRoot(name)
	if err != nil {
		_ = parent.Remove(name)
		return nil, nil, err
	}
	return stage, func() {
		// A writable parent must never redirect recursive cleanup.
		_ = stage.RemoveAll("payload")
		_ = stage.Close()
		_ = parent.Remove(name)
	}, nil
}

// StageArchive validates the entire archive before exposing any entries.
func StageArchive(stage *os.Root, src io.ReaderAt, size int64, name string) (*os.Root, error) {
	if err := stage.Mkdir("payload", 0o755); err != nil {
		return nil, err
	}
	files, err := stage.OpenRoot("payload")
	if err != nil {
		return nil, err
	}
	if err := ExtractStaged(src, size, name, files); err != nil {
		files.Close()
		return nil, err
	}
	return files, nil
}

func extractHere(src io.ReaderAt, size int64, name string, dest *os.Root) error {
	stage, cleanup, err := PrivateStage(dest)
	if err != nil {
		return err
	}
	defer cleanup()
	files, err := StageArchive(stage, src, size, name)
	if err != nil {
		return err
	}
	defer files.Close()
	return MergeExtracted(files, dest)
}

// MergeExtracted merges existing real directories, moving each new subtree
// intact. Check for conflicts before publishing any part of the archive.
func MergeExtracted(files, dest *os.Root) error {
	type entry struct {
		path string
		info os.FileInfo
	}
	var moves []entry
	err := fs.WalkDir(files.FS(), ".", func(rel string, item fs.DirEntry, err error) error {
		if err != nil || rel == "." {
			return err
		}
		existing, err := dest.Lstat(rel)
		if err == nil {
			if existing.IsDir() && item.IsDir() {
				return nil
			}
			return fmt.Errorf("解压目标已存在，请先移走或重命名：%s", rel)
		}
		if !os.IsNotExist(err) {
			return err
		}
		info, err := item.Info()
		if err != nil {
			return err
		}
		moves = append(moves, entry{rel, info})
		if item.IsDir() {
			return fs.SkipDir
		}
		return nil
	})
	if err != nil {
		return err
	}
	src, err := files.Open(".")
	if err != nil {
		return err
	}
	defer src.Close()
	move := func(item entry, undo bool) error {
		parent, err := dest.OpenFile(filepath.Dir(item.path), os.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW, 0)
		if err != nil {
			return err
		}
		defer parent.Close()
		from, to := int(src.Fd()), int(parent.Fd())
		leaf := filepath.Base(item.path)
		if undo {
			// Don't remove a replacement that arrived after publication.
			actual, err := dest.Lstat(item.path)
			if err != nil || !os.SameFile(actual, item.info) {
				return fmt.Errorf("解压目标已变更，无法回退：%s", item.path)
			}
			return unix.Renameat2(to, leaf, from, item.path, unix.RENAME_NOREPLACE)
		}
		return unix.Renameat2(from, item.path, to, leaf, unix.RENAME_NOREPLACE)
	}
	for i, item := range moves {
		if err := move(item, false); err != nil {
			result := fmt.Errorf("解压 %s 失败：%w", item.path, err)
			for j := i - 1; j >= 0; j-- {
				result = errors.Join(result, move(moves[j], true))
			}
			return result
		}
	}
	return nil
}
