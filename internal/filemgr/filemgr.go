package filemgr

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"

	"kunpanel/internal/util"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type Entry struct {
	Name    string    `json:"name"`
	Path    string    `json:"path"`
	IsDir   bool      `json:"is_dir"`
	Size    int64     `json:"size"`
	Mode    string    `json:"mode"`
	ModTime time.Time `json:"mod_time"`
	Symlink string    `json:"symlink,omitempty"`
	FileAccess
}

// List 列出目录内容,目录优先、按名称排序
func List(dir string) ([]Entry, int64, error) {
	fi, err := os.Stat(dir)
	if err != nil {
		return nil, 0, err
	}
	if !fi.IsDir() {
		return nil, 0, fmt.Errorf("%s 不是目录", dir)
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, 0, err
	}
	var out []Entry
	owners := newOwnershipLookup()
	for _, e := range ents {
		info, err := e.Info()
		if err != nil {
			continue
		}
		entry := Entry{
			Name:       e.Name(),
			Path:       filepath.Join(dir, e.Name()),
			IsDir:      e.IsDir() || info.Mode()&os.ModeSymlink != 0 && info.IsDir(),
			Size:       info.Size(),
			Mode:       info.Mode().Perm().String(),
			ModTime:    info.ModTime(),
			FileAccess: owners.access(info),
		}
		if lt, err := os.Readlink(entry.Path); err == nil && info.Mode()&os.ModeSymlink != 0 {
			entry.Symlink = lt
		}
		out = append(out, entry)
	}
	sort.Slice(out, func(a, b int) bool {
		if out[a].IsDir != out[b].IsDir {
			return out[a].IsDir
		}
		return strings.ToLower(out[a].Name) < strings.ToLower(out[b].Name)
	})
	return out, fi.Size(), nil
}

// Read 读取文本文件(限制 2MB,避免撑爆浏览器)
func Read(path string) (string, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if fi.Size() > 2<<20 {
		return "", fmt.Errorf("文件超过 2MB,请在终端中查看")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func Write(path, content string) error {
	return writeEditorFile(path, []byte(content))
}

func writeEditorFile(path string, data []byte) error {
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return util.AtomicWrite(path, data, 0o644)
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("请选择要修改的普通文件")
	}
	return util.AtomicWritePrepared(path, data, info.Mode().Perm(), func(file *os.File) error {
		return util.CopyFileOwner(file, info)
	})
}

func Mkdir(path string) error {
	return os.MkdirAll(path, 0o755)
}

func Delete(path string) error {
	return os.RemoveAll(path)
}

func Rename(oldPath, newPath string) error {
	return os.Rename(oldPath, newPath)
}

func Copy(src, dst string) error {
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return copyDir(src, dst)
	}
	return copyFile(src, dst)
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if fi, err := os.Stat(dst); err == nil && fi.IsDir() {
		dst = filepath.Join(dst, filepath.Base(src))
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

func copyDir(src, dst string) error {
	return filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, info.Mode().Perm())
		}
		if info.Mode()&os.ModeSymlink != 0 {
			lt, err := os.Readlink(p)
			if err == nil {
				_ = os.Symlink(lt, target)
			}
			return nil
		}
		return copyFile(p, target)
	})
}

func Chmod(path string, mode os.FileMode) error {
	return os.Chmod(path, mode)
}

// Compress 打包文件/目录为 zip 或 tar.gz(按 dst 后缀)
func Compress(dst string, sources []string) error {
	_ = os.MkdirAll(filepath.Dir(dst), 0o755)
	if strings.HasSuffix(strings.ToLower(dst), ".zip") {
		return makeZip(dst, sources)
	}
	return makeTarGz(dst, sources)
}

func makeZip(dst string, sources []string) error {
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	defer zw.Close()
	for _, src := range sources {
		err := filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() {
				return err
			}
			rel, relErr := filepath.Rel(filepath.Dir(src), p)
			if relErr != nil {
				rel = filepath.Base(p)
			}
			hdr, err := zip.FileInfoHeader(info)
			if err != nil {
				return err
			}
			hdr.Name = rel
			w, err := zw.CreateHeader(hdr)
			if err != nil {
				return err
			}
			in, err := os.Open(p)
			if err != nil {
				return err
			}
			_, err = io.Copy(w, in)
			in.Close()
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func makeTarGz(dst string, sources []string) (result error) {
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	defer func() {
		result = errors.Join(result, tw.Close(), gz.Close(), f.Close())
	}()

	for _, src := range sources {
		base := filepath.Dir(src)
		err := filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(base, p)
			hdr, err := tar.FileInfoHeader(info, "")
			if err != nil {
				return err
			}
			hdr.Name = rel
			if err := tw.WriteHeader(hdr); err != nil {
				return err
			}
			if info.IsDir() || !info.Mode().IsRegular() {
				return nil
			}
			in, err := os.Open(p)
			if err != nil {
				return err
			}
			defer in.Close()
			_, err = io.Copy(tw, in)
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// Extract 解压 zip / tar.gz / tar 到 dest
func Extract(src, dest string) error {
	archive, err := os.Open(src)
	if err != nil {
		return err
	}
	defer archive.Close()
	info, err := archive.Stat()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return err
	}
	if filepath.Clean(dest) == filepath.Dir(src) {
		dir, err := os.OpenRoot(dest)
		if err != nil {
			return err
		}
		defer dir.Close()
		return extractHere(archive, info.Size(), src, dir)
	}
	isZip := strings.EqualFold(filepath.Ext(src), ".zip")
	return readArchive(archive, info.Size(), src, func(name string, mode os.FileMode, data io.Reader) error {
		target := safeJoin(dest, name)
		if mode.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		perm := mode.Perm()
		if isZip {
			perm = 0o644
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(out, data)
		return errors.Join(copyErr, out.Close())
	})
}

// safeJoin 防止压缩包路径穿越(zip slip)
func safeJoin(dest, name string) string {
	target := filepath.Join(dest, filepath.Clean("/"+name))
	if !strings.HasPrefix(target, filepath.Clean(dest)+string(os.PathSeparator)) && filepath.Clean(dest) != target {
		return filepath.Join(dest, filepath.Base(name))
	}
	return target
}
