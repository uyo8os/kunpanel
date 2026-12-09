//go:build !linux

package websites

import (
	"fmt"
	"io"
)

func UploadProjectFile(site Site, directory, name string, contents io.Reader) error {
	return fmt.Errorf("站点文件权限管理需要 Linux")
}

func ExtractProjectFile(site Site, source, target string) error {
	return fmt.Errorf("站点文件权限管理需要 Linux")
}

func ImportGitProject(site Site, source ProjectGitSource, log io.Writer) error {
	return fmt.Errorf("Git 项目导入需要 Linux")
}

func ImportArchiveProject(site Site, archive io.ReaderAt, size int64, name string, stripOuter bool) error {
	return fmt.Errorf("站点项目导入需要 Linux")
}
