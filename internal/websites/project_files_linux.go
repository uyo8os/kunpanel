//go:build linux

package websites

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"

	"kunpanel/internal/filemgr"
	"kunpanel/internal/util"
)

type siteProjectFiles struct {
	site   Site
	root   *os.Root
	info   os.FileInfo
	worker phpWorkerIdentity
}

func openProjectFiles(site Site) (*siteProjectFiles, error) {
	username, err := ProjectFileUser(site)
	if err != nil {
		return nil, err
	}
	worker, err := nativePHPWorkerIdentity(username)
	if err != nil {
		return nil, err
	}
	rootSite := site
	rootSite.DeployProfile = ""
	if err := setSiteDirectory(&rootSite, site.Root, ""); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(site.Root)
	if err != nil {
		return nil, err
	}
	info, err := root.Stat(".")
	if err != nil {
		root.Close()
		return nil, err
	}
	return &siteProjectFiles{site: site, root: root, info: info, worker: worker}, nil
}

func (p *siteProjectFiles) relative(name string) (string, error) {
	if !filepath.IsAbs(name) || !pathWithin(p.site.Root, name) {
		return "", fmt.Errorf("目标路径必须位于当前站点目录内")
	}
	return filepath.Rel(p.site.Root, name)
}

// Validate the binding after slow I/O and serialize publication with site
// settings and deletion. The caller already holds the directory descriptors.
func (p *siteProjectFiles) publish(install func() error) error {
	mu.Lock()
	defer mu.Unlock()
	load()
	for _, current := range list {
		if current.ID != p.site.ID {
			continue
		}
		if current.Root != p.site.Root || current.RunDir != p.site.RunDir || current.FpmPass != p.site.FpmPass {
			break
		}
		owner, err := ProjectFileUser(current)
		if err != nil || owner != p.worker.name {
			break
		}
		info, err := os.Stat(current.Root)
		if err != nil || !os.SameFile(p.info, info) {
			break
		}
		return install()
	}
	return fmt.Errorf("站点目录或 PHP 绑定在操作期间发生变化，请重试")
}

func privateProjectStage(parent *os.Root) (*os.Root, func(), error) {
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
		// Clean only through the pinned private directory. A writable parent
		// must never redirect recursive cleanup to another directory.
		_ = stage.RemoveAll("payload")
		_ = stage.Close()
		_ = parent.Remove(name)
	}, nil
}

func publishProjectEntry(stage *os.Root, from string, dest *os.Root, to string, flags uint) error {
	sourceDir, err := stage.Open(".")
	if err != nil {
		return err
	}
	defer sourceDir.Close()
	destDir, err := dest.Open(".")
	if err != nil {
		return err
	}
	defer destDir.Close()
	if flags != 0 {
		err = unix.Renameat2(int(sourceDir.Fd()), from, int(destDir.Fd()), to, flags)
	} else {
		err = unix.Renameat(int(sourceDir.Fd()), from, int(destDir.Fd()), to)
	}
	if errors.Is(err, unix.ENOTEMPTY) || errors.Is(err, unix.EEXIST) {
		return fmt.Errorf("目标已存在或包含文件：%s", to)
	}
	return err
}

func (p *siteProjectFiles) publishFile(stage, dest *os.Root, relativeDir, name string, noReplace bool) error {
	return p.publish(func() error {
		previous, previousErr := dest.Stat(".")
		current, currentErr := p.root.Stat(relativeDir)
		if previousErr != nil || currentErr != nil || !os.SameFile(previous, current) {
			return fmt.Errorf("目标目录在操作期间发生变化，请重试")
		}
		var flags uint
		if noReplace {
			flags = unix.RENAME_NOREPLACE
		}
		return publishProjectEntry(stage, "payload", dest, name, flags)
	})
}

func UploadProjectFile(site Site, directory, name string, contents io.Reader) error {
	return writeProjectFile(site, directory, name, contents, false)
}

func SaveProjectFile(site Site, path string, contents io.Reader) error {
	return writeProjectFile(site, filepath.Dir(path), filepath.Base(path), contents, true)
}

func writeProjectFile(site Site, directory, name string, contents io.Reader, editing bool) error {
	if name == "." || !filepath.IsLocal(name) || strings.ContainsAny(name, "/\\\x00") {
		return fmt.Errorf("文件名无效")
	}
	p, err := openProjectFiles(site)
	if err != nil {
		return err
	}
	defer p.root.Close()
	rel, err := p.relative(directory)
	if err != nil {
		return err
	}
	dest, err := p.root.OpenRoot(rel)
	if err != nil {
		return err
	}
	defer dest.Close()
	mode := os.FileMode(0o644)
	var existing os.FileInfo
	if original, err := dest.Lstat(name); err == nil {
		if !original.Mode().IsRegular() {
			return fmt.Errorf("上传目标不是普通文件：%s", name)
		}
		mode = original.Mode().Perm()
		if editing {
			previous, err := dest.OpenFile(name, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
			if err != nil {
				return err
			}
			defer previous.Close()
			info, err := previous.Stat()
			if err != nil || !os.SameFile(original, info) {
				return fmt.Errorf("文件在操作期间发生变化，请重试")
			}
			existing = info
			filemgr.SnapshotFile(filepath.Join(directory, name), previous)
		} else {
			mode |= 0o600
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	stage, cleanup, err := privateProjectStage(dest)
	if err != nil {
		return err
	}
	defer cleanup()
	file, err := stage.OpenFile("payload", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(file, contents)
	if err == nil {
		if existing != nil {
			err = util.CopyFileOwner(file, existing)
		} else {
			err = file.Chown(p.worker.uid, p.worker.gid)
		}
	}
	if err == nil {
		err = file.Chmod(mode)
	}
	if err == nil && editing {
		err = file.Sync()
	}
	if err := errors.Join(err, file.Close()); err != nil {
		return err
	}
	return p.publishFile(stage, dest, rel, name, false)
}

func MkdirProject(site Site, path string) error {
	p, err := openProjectFiles(site)
	if err != nil {
		return err
	}
	defer p.root.Close()
	rel, err := p.relative(path)
	if err != nil {
		return err
	}
	parts := strings.Split(rel, string(filepath.Separator))
	parent := "."
	for i, part := range parts {
		candidate := filepath.Join(parent, part)
		info, err := p.root.Stat(candidate)
		if os.IsNotExist(err) {
			dest, err := p.root.OpenRoot(parent)
			if err != nil {
				return err
			}
			defer dest.Close()
			stage, cleanup, err := privateProjectStage(dest)
			if err != nil {
				return err
			}
			defer cleanup()
			if err := stage.MkdirAll(filepath.Join("payload", filepath.Join(parts[i+1:]...)), 0o755); err != nil {
				return err
			}
			tree, err := stage.OpenRoot("payload")
			if err != nil {
				return err
			}
			defer tree.Close()
			if err := chownProjectTree(tree, p.worker); err != nil {
				return err
			}
			return p.publishFile(stage, dest, parent, part, true)
		}
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("路径不是目录：%s", candidate)
		}
		parent = candidate
	}
	return nil
}

func ExtractProjectFile(site Site, source, target string) error {
	p, err := openProjectFiles(site)
	if err != nil {
		return err
	}
	defer p.root.Close()
	src, err := p.relative(source)
	if err != nil {
		return err
	}
	dst, err := p.relative(target)
	if err != nil {
		return err
	}
	if dst == "." {
		return fmt.Errorf("请选择新的解压目录")
	}
	archive, err := p.root.OpenFile(src, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer archive.Close()
	info, err := archive.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("请选择站点目录中的压缩文件")
	}
	dest, err := p.root.OpenRoot(filepath.Dir(dst))
	if err != nil {
		return err
	}
	defer dest.Close()
	leaf := filepath.Base(dst)
	if _, err := dest.Lstat(leaf); !os.IsNotExist(err) {
		if err == nil {
			return fmt.Errorf("解压目录已存在：%s", leaf)
		}
		return err
	}
	stage, cleanup, err := privateProjectStage(dest)
	if err != nil {
		return err
	}
	defer cleanup()
	if err := stage.Mkdir("payload", 0o755); err != nil {
		return err
	}
	files, err := stage.OpenRoot("payload")
	if err != nil {
		return err
	}
	defer files.Close()
	if err := filemgr.ExtractStaged(archive, info.Size(), source, files); err != nil {
		return err
	}
	if err := chownProjectTree(files, p.worker); err != nil {
		return err
	}
	return p.publishFile(stage, dest, filepath.Dir(dst), leaf, true)
}

func chownProjectTree(files *os.Root, worker phpWorkerIdentity) error {
	return fs.WalkDir(files.FS(), ".", func(rel string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		actual, err := files.OpenFile(rel, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
		if err != nil {
			return err
		}
		defer actual.Close()
		return actual.Chown(worker.uid, worker.gid)
	})
}
