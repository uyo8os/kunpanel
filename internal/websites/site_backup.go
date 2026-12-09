package websites

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"kunpanel/internal/config"
)

const DefaultSiteBackupKeep = 10

var siteBackupPublishMu sync.Mutex

type SiteBackupInfo struct {
	File   string `json:"file"`
	Size   int64  `json:"size"`
	Time   string `json:"time"`
	SiteID string `json:"site_id"`
	mtime  time.Time
}

func SiteBackupRoot() string { return filepath.Join(config.DataDir(), "backups", "sites") }

func SiteBackupDir(id string) string { return filepath.Join(SiteBackupRoot(), id) }

func ListSiteBackups(id string) ([]SiteBackupInfo, error) {
	entries, err := os.ReadDir(SiteBackupDir(id))
	list := make([]SiteBackupInfo, 0, len(entries))
	if os.IsNotExist(err) {
		return list, nil
	}
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !strings.HasSuffix(entry.Name(), ".tar.gz") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return nil, err
		}
		list = append(list, SiteBackupInfo{File: entry.Name(), Size: info.Size(),
			Time: info.ModTime().Format("2006-01-02 15:04"), SiteID: id, mtime: info.ModTime()})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].mtime.Equal(list[j].mtime) {
			return list[i].File > list[j].File
		}
		return list[i].mtime.After(list[j].mtime)
	})
	return list, nil
}

// NewSiteArchive builds a root-relative archive in the site's backup storage.
// The caller owns the temporary file and removes it after use.
func NewSiteArchive(ctx context.Context, site Site) (*os.File, error) {
	directory := SiteBackupDir(site.ID)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return nil, err
	}
	root, err := filepath.EvalSymlinks(site.Root)
	if err != nil {
		return nil, err
	}
	destination, err := filepath.EvalSymlinks(directory)
	if err != nil {
		return nil, err
	}
	if pathWithin(root, destination) {
		return nil, fmt.Errorf("备份目录不能位于站点根目录内")
	}
	file, err := os.CreateTemp(destination, ".archive-*")
	if err != nil {
		return nil, err
	}
	var stderr bytes.Buffer
	command := exec.CommandContext(ctx, "tar", "-czf", "-", "-C", root, ".")
	command.Stdout, command.Stderr = file, &stderr
	if err = command.Run(); err == nil {
		_, err = file.Seek(0, io.SeekStart)
	}
	if err != nil {
		_ = file.Close()
		_ = os.Remove(file.Name())
		return nil, fmt.Errorf("打包站点失败: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return file, nil
}

func CreateSiteBackup(ctx context.Context, site Site, keep int) (string, error) {
	file, err := NewSiteArchive(ctx, site)
	if err != nil {
		return "", err
	}
	defer os.Remove(file.Name())
	if err := file.Close(); err != nil {
		return "", err
	}
	if keep <= 0 {
		keep = DefaultSiteBackupKeep
	}
	name := fmt.Sprintf("%s_%s-%s.tar.gz", site.Alias, time.Now().Format("20060102_150405"),
		strings.TrimPrefix(filepath.Base(file.Name()), ".archive-"))
	path := filepath.Join(SiteBackupDir(site.ID), name)
	siteBackupPublishMu.Lock()
	defer siteBackupPublishMu.Unlock()
	if err := os.Rename(file.Name(), path); err != nil {
		return "", err
	}
	items, err := ListSiteBackups(site.ID)
	if err != nil {
		return path, fmt.Errorf("备份已保存，读取保留列表失败: %w", err)
	}
	for i, remove := len(items)-1, len(items)-keep; i >= 0 && remove > 0; i-- {
		if items[i].File == name {
			continue
		}
		if err := os.Remove(filepath.Join(SiteBackupDir(site.ID), items[i].File)); err != nil && !os.IsNotExist(err) {
			return path, fmt.Errorf("备份已保存，清理旧备份失败: %w", err)
		}
		remove--
	}
	return path, nil
}

// SiteBackupContent handles older archives with a wrapper directory and preserves
// the root of archives written with an explicit ./ directory entry.
func SiteBackupContent(archive *os.File, extracted *os.Root, site Site, unwrap *bool) (string, error) {
	content, err := siteBackupContentDir(archive, extracted, filepath.Base(site.Root), unwrap)
	if err != nil {
		return "", err
	}
	if site.RunDir != "" {
		info, err := extracted.Stat(filepath.Join(content, site.RunDir))
		if err != nil || !info.IsDir() {
			return "", fmt.Errorf("备份中找不到站点运行目录 %s，请检查压缩包的目录层级", site.RunDir)
		}
	}
	return content, nil
}

func siteBackupContentDir(archive *os.File, extracted *os.Root, targetLeaf string, unwrap *bool) (string, error) {
	if unwrap != nil && !*unwrap {
		return ".", nil
	}
	entries, err := fs.ReadDir(extracted.FS(), ".")
	if err != nil {
		return "", err
	}
	if len(entries) != 1 || !entries[0].IsDir() {
		if unwrap != nil {
			return "", fmt.Errorf("跳过最外层目录时，压缩包必须只有一个顶层目录")
		}
		return ".", nil
	}
	if unwrap != nil {
		return entries[0].Name(), nil
	}
	if entries[0].Name() == targetLeaf {
		info, err := archive.Stat()
		if err != nil {
			return "", err
		}
		gz, err := gzip.NewReader(io.NewSectionReader(archive, 0, info.Size()))
		if err != nil {
			return "", err
		}
		defer gz.Close()
		header, err := tar.NewReader(gz).Next()
		if err != nil {
			return "", err
		}
		if filepath.Clean(header.Name) != "." {
			return targetLeaf, nil
		}
	}
	return ".", nil
}

func checkSharedRestoreRoot(site Site) error {
	root, err := filepath.EvalSymlinks(site.Root)
	if err != nil {
		return err
	}
	for _, other := range list {
		if other.ID == site.ID || other.Root == "" {
			continue
		}
		location, err := filepath.EvalSymlinks(other.Root)
		if err == nil && pathWithin(root, location) {
			return fmt.Errorf("网站 %s 正在使用该目录或其子目录", other.Alias)
		}
	}
	return checkRestoreMounts(site.Root)
}

// PublishRestoredSite serializes replacing a website directory with site settings changes.
func PublishRestoredSite(site Site, original os.FileInfo, publish func() error) error {
	mu.Lock()
	defer mu.Unlock()
	current, err := getSiteLocked(site.ID)
	info, statErr := os.Lstat(site.Root)
	if err != nil || statErr != nil || current.Root != site.Root || current.RunDir != site.RunDir ||
		current.Type != site.Type || current.PHPMode != site.PHPMode || !os.SameFile(original, info) {
		return fmt.Errorf("站点或目录在恢复期间发生变化，请重试")
	}
	if err := checkSharedRestoreRoot(site); err != nil {
		return err
	}
	return publish()
}
