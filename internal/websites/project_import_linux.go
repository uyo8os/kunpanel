//go:build linux

package websites

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"

	"kunpanel/internal/filemgr"
)

func importEmptyProject(site Site, fill func(*siteProjectFiles, *os.Root, *os.Root) (string, error)) error {
	p, err := openProjectFiles(site)
	if err != nil {
		return err
	}
	defer p.root.Close()
	dir, err := p.root.Open(".")
	if err != nil {
		return err
	}
	names, readErr := dir.Readdirnames(1)
	_ = dir.Close()
	if len(names) != 0 {
		return fmt.Errorf("网站根目录已有文件，请使用空的网站根目录导入项目")
	}
	if !errors.Is(readErr, io.EOF) {
		return readErr
	}
	parent, err := os.OpenRoot(filepath.Dir(site.Root))
	if err != nil {
		return err
	}
	defer parent.Close()
	leaf := filepath.Base(site.Root)
	verifyLeaf := func() error {
		info, err := parent.Lstat(leaf)
		if err != nil || !info.IsDir() || !os.SameFile(p.info, info) {
			return fmt.Errorf("网站根目录已变化或是符号链接，请选择实际目录")
		}
		return nil
	}
	if err := verifyLeaf(); err != nil {
		return err
	}
	stage, cleanup, err := privateProjectStage(parent)
	if err != nil {
		return err
	}
	defer cleanup()
	if err := stage.Mkdir("payload", p.info.Mode().Perm()|0o700); err != nil {
		return err
	}
	files, err := stage.OpenRoot("payload")
	if err != nil {
		return err
	}
	defer files.Close()
	from, err := fill(p, stage, files)
	if err != nil {
		return err
	}
	return p.publish(func() error {
		if err := verifyLeaf(); err != nil {
			return err
		}
		// A directory rename can only replace an empty directory. If a file
		// was uploaded during staging, the kernel leaves the site intact.
		return publishProjectEntry(stage, from, parent, leaf, false)
	})
}

func ImportArchiveProject(site Site, archive io.ReaderAt, size int64, name string, stripOuter bool) error {
	return importEmptyProject(site, func(p *siteProjectFiles, stage, files *os.Root) (string, error) {
		if err := filemgr.ExtractStaged(archive, size, name, files); err != nil {
			return "", err
		}
		entries, err := fs.ReadDir(files.FS(), ".")
		if err != nil {
			return "", err
		}
		if len(entries) == 0 {
			return "", fmt.Errorf("压缩包中没有可导入的文件")
		}
		from := "payload"
		if stripOuter {
			if len(entries) != 1 || !entries[0].IsDir() {
				return "", fmt.Errorf("压缩包不是单一顶层目录，请取消移除外层目录后重试")
			}
			from = filepath.Join(from, entries[0].Name())
		}
		return from, chownProjectTree(files, p.worker)
	})
}

func ImportGitProject(site Site, source ProjectGitSource, log io.Writer) error {
	if err := source.Validate(); err != nil {
		return err
	}
	git, err := exec.LookPath("git")
	if err != nil {
		return fmt.Errorf("服务器未安装 Git，请安装 Git 后重试")
	}
	return importEmptyProject(site, func(p *siteProjectFiles, stage, files *os.Root) (string, error) {
		stageDir, err := stage.Open(".")
		if err != nil {
			return "", err
		}
		err = stageDir.Chmod(0o711)
		stageDir.Close()
		if err != nil {
			return "", err
		}
		workTree, err := files.Open(".")
		if err != nil {
			return "", err
		}
		err = workTree.Chown(p.worker.uid, p.worker.gid)
		workTree.Close()
		if err != nil {
			return "", err
		}
		fmt.Fprintf(log, "以 %s 下载项目源码\n", p.worker.name)
		if err := cloneProject(git, stage.Name(), p.worker, source, log); err != nil {
			return "", err
		}
		// The deployed snapshot need not publish Git internals alongside the app.
		if err := files.RemoveAll(".git"); err != nil {
			return "", err
		}
		entries, err := fs.ReadDir(files.FS(), ".")
		if err != nil {
			return "", err
		}
		if len(entries) == 0 {
			return "", fmt.Errorf("仓库中没有可导入的项目文件")
		}
		if err := validateImportedLinks(files, site.RunDir); err != nil {
			return "", err
		}
		fmt.Fprintln(log, "源码已下载，准备放入网站目录")
		return "payload", nil
	})
}

func cloneProject(git, staging string, worker phpWorkerIdentity, source ProjectGitSource, log io.Writer) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	args := []string{"-c", "core.hooksPath=/dev/null", "-c", "http.followRedirects=false", "clone", "--depth=1", "--progress"}
	if source.Ref != "" {
		args = append(args, "--branch="+source.Ref)
	}
	args = append(args, "--", source.URL, "payload")
	cmd := exec.CommandContext(ctx, git, args...)
	cmd.Dir = staging
	cmd.Env = []string{
		"PATH=/usr/local/bin:/usr/bin:/bin", "LANG=C.UTF-8", "HOME=/nonexistent", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=/dev/null", "GIT_TERMINAL_PROMPT=0", "GIT_ALLOW_PROTOCOL=https", "GIT_CEILING_DIRECTORIES=" + staging,
	}
	groups := make([]uint32, 0, len(worker.groups))
	for gid := range worker.groups {
		if gid == 0 {
			return fmt.Errorf("站点运行账号不能属于 root 组")
		}
		groups = append(groups, gid)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uint32(worker.uid), Gid: uint32(worker.gid), Groups: groups}}
	cmd.Stdout, cmd.Stderr = log, log
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("下载 Git 仓库超时")
		}
		return fmt.Errorf("Git 下载失败，请查看任务日志：%w", err)
	}
	return nil
}

func validateImportedLinks(files *os.Root, runDir string) error {
	public := files
	if runDir != "" {
		if dir, err := files.OpenRoot(runDir); err == nil {
			public = dir
			defer public.Close()
		} else if !os.IsNotExist(err) {
			return fmt.Errorf("导入项目的运行目录无效：%w", err)
		}
	}
	return fs.WalkDir(files.FS(), ".", func(rel string, entry fs.DirEntry, err error) error {
		if err != nil || entry.Type()&os.ModeSymlink == 0 {
			return err
		}
		if _, err := files.Stat(rel); err != nil {
			return fmt.Errorf("仓库中的符号链接无效或指向项目外部：%s", rel)
		}
		if public != files && pathWithin(runDir, rel) {
			inside, err := filepath.Rel(runDir, rel)
			if err != nil {
				return err
			}
			if _, err := public.Stat(inside); err != nil {
				return fmt.Errorf("公开目录中的链接指向公开目录外部：%s", rel)
			}
		}
		return nil
	})
}
