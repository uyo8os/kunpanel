package server

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"kunpanel/internal/cronx"
	"kunpanel/internal/filemgr"
	"kunpanel/internal/taskx"
	"kunpanel/internal/util"
	"kunpanel/internal/websites"
)

// handleSiteBackup packs the website for download without using the system temporary filesystem.
func (s *Server) handleSiteBackup(w http.ResponseWriter, r *http.Request) {
	site, err := websites.GetSite(r.PathValue("id"))
	if err != nil {
		Fail(w, http.StatusNotFound, err.Error())
		return
	}
	file, err := websites.NewSiteArchive(r.Context(), site)
	if err != nil {
		Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer os.Remove(file.Name())
	defer file.Close()
	serveSiteArchive(w, file, site.Alias+"_backup.tar.gz")
}

// handleFileSearch 递归搜索文件名
func (s *Server) handleFileSearch(w http.ResponseWriter, r *http.Request) {
	dir := r.URL.Query().Get("path")
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if dir == "" || q == "" {
		Fail(w, http.StatusBadRequest, "缺少 path 或 q 参数")
		return
	}
	var results []map[string]any
	filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if len(results) >= 200 {
			return filepath.SkipAll
		}
		if !d.IsDir() && strings.Contains(strings.ToLower(d.Name()), strings.ToLower(q)) {
			fi, _ := d.Info()
			results = append(results, map[string]any{
				"path": path, "name": d.Name(), "size": fi.Size(),
				"is_dir": false, "mod_time": fi.ModTime().Format("2006-01-02 15:04"),
			})
		}
		return nil
	})
	if results == nil {
		results = []map[string]any{}
	}
	OK(w, results)
}

func siteBackupID(id string) bool {
	_, ok := safeID(id)
	return ok && id != "." && id != ".."
}

func siteBackupName(name string) bool {
	return len(name) <= 255 && filepath.IsLocal(name) && !strings.ContainsAny(name, "/\\:\r\n\x00") &&
		strings.HasSuffix(name, ".tar.gz")
}

func (s *Server) handleSiteBackupList(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !siteBackupID(id) {
		Fail(w, http.StatusBadRequest, "非法站点 ID")
		return
	}
	items, err := websites.ListSiteBackups(id)
	if err == nil && r.URL.Query().Get("all") == "1" {
		var groups []os.DirEntry
		groups, err = os.ReadDir(websites.SiteBackupRoot())
		if os.IsNotExist(err) {
			err = nil
		}
		for _, group := range groups {
			if err != nil {
				break
			}
			if !group.IsDir() || group.Name() == id || !siteBackupID(group.Name()) {
				continue
			}
			var list []websites.SiteBackupInfo
			list, err = websites.ListSiteBackups(group.Name())
			items = append(items, list...)
		}
		sort.SliceStable(items, func(i, j int) bool { return items[i].Time > items[j].Time })
	}
	if err != nil {
		Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	OK(w, items)
}

func (s *Server) handleSiteBackupCreate(w http.ResponseWriter, r *http.Request) {
	site, err := websites.GetSite(r.PathValue("id"))
	if err != nil {
		Fail(w, http.StatusNotFound, err.Error())
		return
	}
	keep := websites.DefaultSiteBackupKeep
	for _, job := range cronx.List() {
		if job.Type == "sitebackup" && job.SiteID == site.ID {
			keep = job.Keep
			break
		}
	}
	file, err := websites.CreateSiteBackup(r.Context(), site, keep)
	if err != nil {
		Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	OK(w, map[string]string{"file": filepath.Base(file)})
}

func (s *Server) handleSiteBackupDelete(w http.ResponseWriter, r *http.Request) {
	id, file := r.PathValue("id"), r.PathValue("file")
	if !siteBackupID(id) || !siteBackupName(file) {
		Fail(w, http.StatusBadRequest, "非法站点 ID 或备份文件名")
		return
	}
	if err := os.Remove(filepath.Join(websites.SiteBackupDir(id), file)); err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	OK(w, nil)
}

func (s *Server) handleSiteBackupRestore(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		File       string `json:"file"`
		SourceSite string `json:"source_site"`
		Unwrap     *bool  `json:"unwrap"`
	}
	if err := readJSON(r, &req); err != nil || !siteBackupName(req.File) {
		Fail(w, http.StatusBadRequest, "非法备份文件名")
		return
	}
	if req.SourceSite == "" {
		req.SourceSite = id
	}
	if !siteBackupID(id) || !siteBackupID(req.SourceSite) {
		Fail(w, http.StatusBadRequest, "非法站点 ID")
		return
	}
	site, err := websites.GetSite(id)
	if err != nil {
		Fail(w, http.StatusNotFound, err.Error())
		return
	}
	archive, err := util.OpenRegularFile(filepath.Join(websites.SiteBackupDir(req.SourceSite), req.File))
	if err != nil {
		Fail(w, http.StatusNotFound, "备份文件无法读取")
		return
	}
	t, err := taskx.M.Start("site-restore-"+id, func(w io.Writer) error {
		defer archive.Close()
		fmt.Fprintln(w, "正在解压并校验备份 …")
		var err error
		if site.Type == "php" && site.PHPMode == "native" {
			err = websites.RestoreProjectBackup(site, archive, req.File, req.Unwrap)
		} else {
			err = restoreSiteFiles(site, archive, req.File, req.Unwrap)
		}
		if err != nil {
			return fmt.Errorf("站点恢复失败: %w", err)
		}
		fmt.Fprintln(w, "站点文件已恢复")
		return nil
	})
	if err != nil {
		_ = archive.Close()
		Fail(w, http.StatusConflict, err.Error())
		return
	}
	OK(w, map[string]string{"task_id": t.ID})
}

func restoreSiteFiles(site websites.Site, archive *os.File, name string, unwrap *bool) error {
	rootInfo, err := os.Lstat(site.Root)
	if err != nil || !rootInfo.IsDir() {
		return fmt.Errorf("站点根目录不存在或为符号链接")
	}
	archiveInfo, err := archive.Stat()
	if err != nil {
		return err
	}
	stage, err := os.MkdirTemp(filepath.Dir(site.Root), ".site-restore-")
	if err != nil {
		return err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(stage)
		}
	}()
	payload := filepath.Join(stage, "files")
	if err := os.Mkdir(payload, rootInfo.Mode().Perm()); err != nil {
		return err
	}
	out, err := os.OpenRoot(payload)
	if err != nil {
		return err
	}
	defer out.Close()
	if err := filemgr.RestoreStaged(archive, archiveInfo.Size(), name, out); err != nil {
		return err
	}
	content, err := websites.SiteBackupContent(archive, out, site, unwrap)
	if err != nil {
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return websites.PublishRestoredSite(site, rootInfo, func() error {
		previous := filepath.Join(stage, "previous")
		if err := os.Rename(site.Root, previous); err != nil {
			return err
		}
		if err := os.Rename(filepath.Join(payload, content), site.Root); err != nil {
			if rollbackErr := os.Rename(previous, site.Root); rollbackErr != nil {
				cleanup = false
				return errors.Join(err, fmt.Errorf("原目录保存在 %s: %w", previous, rollbackErr))
			}
			return err
		}
		return nil
	})
}

func (s *Server) handleSiteBackupUpload(w http.ResponseWriter, r *http.Request) {
	site, err := websites.GetSite(r.PathValue("id"))
	if err != nil {
		Fail(w, http.StatusNotFound, err.Error())
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1024<<20)
	multipart, err := r.MultipartReader()
	if err != nil {
		Fail(w, http.StatusBadRequest, "无效的上传表单")
		return
	}
	part, err := multipart.NextPart()
	if err != nil || part.FormName() != "file" {
		Fail(w, http.StatusBadRequest, "未选择备份文件")
		return
	}
	name := strings.ToLower(part.FileName())
	if !strings.HasSuffix(name, ".tar.gz") && !strings.HasSuffix(name, ".tgz") {
		Fail(w, http.StatusBadRequest, "仅支持 .tar.gz 或 .tgz 备份包")
		return
	}
	dir := websites.SiteBackupDir(site.ID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	out, err := os.CreateTemp(dir, ".upload-*")
	if err != nil {
		Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer os.Remove(out.Name())
	_, copyErr := io.Copy(out, part)
	closeErr := out.Close()
	if err := errors.Join(copyErr, closeErr); err != nil {
		Fail(w, http.StatusBadRequest, "备份上传失败: "+err.Error())
		return
	}
	file := fmt.Sprintf("%s_%s-%s.tar.gz", site.Alias, time.Now().Format("20060102_150405"), filepath.Base(out.Name())[1:])
	if err := os.Rename(out.Name(), filepath.Join(dir, file)); err != nil {
		Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	OK(w, map[string]string{"file": file})
}

func (s *Server) handleSiteBackupDownloadStored(w http.ResponseWriter, r *http.Request) {
	id, file := r.PathValue("id"), r.PathValue("file")
	if !siteBackupID(id) || !siteBackupName(file) {
		Fail(w, http.StatusBadRequest, "非法站点 ID 或备份文件名")
		return
	}
	f, err := util.OpenRegularFile(filepath.Join(websites.SiteBackupDir(id), file))
	if err != nil {
		Fail(w, http.StatusNotFound, "备份不存在")
		return
	}
	defer f.Close()
	serveSiteArchive(w, f, file)
}

func serveSiteArchive(w http.ResponseWriter, f *os.File, name string) {
	info, err := f.Stat()
	if err != nil {
		Fail(w, http.StatusInternalServerError, "读取备份失败")
		return
	}
	w.Header().Set("Content-Type", "application/gzip")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename*=UTF-8''%s", url.PathEscape(name)))
	w.Header().Set("Content-Length", fmt.Sprintf("%d", info.Size()))
	_, _ = io.Copy(w, f)
}
