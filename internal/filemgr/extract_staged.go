package filemgr

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// ExtractStaged writes an archive into a private, empty staging directory.
// Archive entries can never overwrite another entry or write through links.
func ExtractStaged(src io.ReaderAt, size int64, filename string, dest *os.Root) error {
	return extractStaged(src, size, filename, dest, false)
}

func RestoreStaged(src io.ReaderAt, size int64, filename string, dest *os.Root) error {
	return extractStaged(src, size, filename, dest, true)
}

func extractStaged(src io.ReaderAt, size int64, filename string, dest *os.Root, restore bool) error {
	dirs := make(map[string]os.FileMode)
	write := func(name string, mode os.FileMode, data io.Reader) error {
		rel := path.Clean(name)
		if rel == "." && mode.IsDir() {
			if restore {
				dirs[rel] = mode.Perm()
			}
			return nil
		}
		if rel == "." || !filepath.IsLocal(filepath.FromSlash(rel)) || strings.ContainsAny(name, "\\\x00") {
			return fmt.Errorf("压缩包包含无效路径：%q", name)
		}
		if mode.IsDir() {
			if restore {
				dirs[rel] = mode.Perm()
			}
			return dest.MkdirAll(rel, 0o755)
		}
		if err := dest.MkdirAll(path.Dir(rel), 0o755); err != nil {
			return err
		}
		out, err := dest.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, (mode.Perm()&0o755)|0o600)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(out, data)
		if copyErr == nil && restore {
			copyErr = out.Chmod(mode.Perm())
		}
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	}
	if err := readArchive(src, size, filename, write); err != nil {
		return err
	}
	// Directory modes are applied after extraction so read-only directories
	// can still contain entries later in the archive.
	for name, mode := range dirs {
		if err := dest.Chmod(name, mode); err != nil {
			return err
		}
	}
	return nil
}

func readArchive(src io.ReaderAt, size int64, filename string, write func(string, os.FileMode, io.Reader) error) error {
	lower := strings.ToLower(filename)
	if strings.HasSuffix(lower, ".zip") {
		archive, err := zip.NewReader(src, size)
		if err != nil {
			return err
		}
		for _, entry := range archive.File {
			mode := entry.Mode()
			if mode.IsDir() {
				if err := write(entry.Name, mode, nil); err != nil {
					return err
				}
			} else if mode.IsRegular() {
				r, err := entry.Open()
				if err != nil {
					return err
				}
				err = write(entry.Name, mode, r)
				_ = r.Close()
				if err != nil {
					return err
				}
			}
		}
		return nil
	}
	var input io.Reader = io.NewSectionReader(src, 0, size)
	if strings.HasSuffix(lower, ".tar.gz") || strings.HasSuffix(lower, ".tgz") {
		gz, err := gzip.NewReader(input)
		if err != nil {
			return err
		}
		defer gz.Close()
		input = gz
	} else if !strings.HasSuffix(lower, ".tar") {
		return fmt.Errorf("不支持的压缩格式，支持 zip / tar.gz / tgz / tar")
	}
	archive := tar.NewReader(input)
	for {
		header, err := archive.Next()
		if err == io.EOF {
			if gz, ok := input.(*gzip.Reader); ok {
				_, err := io.Copy(io.Discard, gz)
				return err
			}
			return nil
		}
		if err != nil {
			return err
		}
		if header.Typeflag == tar.TypeDir || header.Typeflag == tar.TypeReg {
			if err := write(header.Name, header.FileInfo().Mode(), archive); err != nil {
				return err
			}
		}
	}
}
