//go:build linux

package websites

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"

	"kunpanel/internal/filemgr"
)

func RestoreProjectBackup(site Site, archive *os.File, filename string) error {
	p, err := openProjectFiles(site)
	if err != nil {
		return err
	}
	defer p.root.Close()
	info, err := archive.Stat()
	if err != nil {
		return err
	}
	parent, err := os.OpenRoot(filepath.Dir(site.Root))
	if err != nil {
		return err
	}
	defer parent.Close()
	stage, cleanup, err := privateProjectStage(parent)
	if err != nil {
		return err
	}
	defer cleanup()
	if err := stage.Mkdir("payload", p.info.Mode().Perm()); err != nil {
		return err
	}
	files, err := stage.OpenRoot("payload")
	if err != nil {
		return err
	}
	defer files.Close()
	if err := filemgr.RestoreStaged(archive, info.Size(), filename, files); err != nil {
		return err
	}
	entries, err := fs.ReadDir(files.FS(), ".")
	if err != nil {
		return err
	}
	leaf := filepath.Base(site.Root)
	from := "payload"
	if len(entries) == 1 && entries[0].Name() == leaf && entries[0].IsDir() {
		from = filepath.Join(from, leaf)
	}
	if err := chownProjectTree(files, p.worker); err != nil {
		return err
	}
	return p.publish(func() error {
		actual, err := parent.Lstat(leaf)
		if err != nil || !actual.IsDir() || !os.SameFile(p.info, actual) {
			return fmt.Errorf("站点目录已变化或为符号链接，请检查后重试")
		}
		if err := checkRestoreMounts(site.Root); err != nil {
			return err
		}
		return publishProjectEntry(stage, from, parent, leaf, unix.RENAME_EXCHANGE)
	})
}

func checkRestoreMounts(directory string) error {
	real, err := filepath.EvalSymlinks(directory)
	if err != nil {
		return err
	}
	info, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return err
	}
	decode := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, "\\")
	for line := range strings.SplitSeq(string(info), "\n") {
		fields := strings.Fields(line)
		if len(fields) > 4 && pathWithin(real, decode.Replace(fields[4])) {
			return fmt.Errorf("站点目录包含挂载点，请卸载该挂载后恢复：%s", decode.Replace(fields[4]))
		}
	}
	return nil
}
