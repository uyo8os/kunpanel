package server

import (
	"errors"
	"net/http"
	"os"

	"kunpanel/internal/appstore"
	"kunpanel/internal/nativeftp"
	"kunpanel/internal/util"
	"kunpanel/internal/websites"
)

func siteFromRequest(w http.ResponseWriter, r *http.Request) (websites.Site, bool) {
	id, ok := safeID(r.PathValue("id"))
	if !ok {
		Fail(w, http.StatusBadRequest, "非法站点 ID")
		return websites.Site{}, false
	}
	site, err := websites.GetSite(id)
	if err != nil {
		Fail(w, http.StatusNotFound, err.Error())
		return websites.Site{}, false
	}
	return site, true
}

type siteDirectoryReply struct {
	websites.SiteSettings
	FTPAccounts []nativeftp.Account `json:"ftp_accounts,omitempty"`
	FTPWarning  string              `json:"ftp_warning,omitempty"`
	FTPSynced   int                 `json:"ftp_synced,omitempty"`
}

func directoryReply(id string, settings websites.SiteSettings) siteDirectoryReply {
	reply := siteDirectoryReply{SiteSettings: settings}
	if appstore.HasNativeFTP() {
		accounts, err := nativeftp.SiteAccounts(id)
		if err != nil {
			reply.FTPWarning = err.Error()
		}
		reply.FTPAccounts = accounts
	}
	return reply
}

func (s *Server) handleSiteSettings(w http.ResponseWriter, r *http.Request) {
	if site, ok := siteFromRequest(w, r); ok {
		unlock := lockAppOp(appstore.NativeFTPKey)
		defer unlock()
		OK(w, directoryReply(site.ID, websites.SiteSettingsFor(site)))
	}
}

func (s *Server) handleSiteDirectory(w http.ResponseWriter, r *http.Request) {
	if id, ok := safeID(r.PathValue("id")); !ok {
		Fail(w, http.StatusBadRequest, "非法站点 ID")
		return
	} else {
		defer lockAppOp("site-db:" + id)()
	}
	site, ok := siteFromRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		Root       string `json:"root"`
		RunDir     string `json:"run_dir"`
		SyncFTP    bool   `json:"sync_ftp"`
		PHPBasedir *bool  `json:"php_open_basedir"`
	}
	if err := readJSON(r, &req); err != nil {
		Fail(w, http.StatusBadRequest, "参数错误")
		return
	}
	unlockFTP := lockAppOp(appstore.NativeFTPKey)
	defer unlockFTP()
	if req.SyncFTP && !appstore.HasNativeFTP() {
		Fail(w, http.StatusBadRequest, "Pure-FTPd 已卸载，请刷新网站设置")
		return
	}
	settings, err := websites.UpdateSiteDirectory(site.ID, req.Root, req.RunDir, req.PHPBasedir)
	if err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	var synced int
	if req.SyncFTP {
		owner, _ := websites.ProjectFileUser(site)
		synced, err = nativeftp.RebindSiteAccounts(site.ID, settings.Root, owner)
		if err != nil {
			var previous *bool
			if req.PHPBasedir != nil {
				previous = &site.PHPOpenBasedir
			}
			_, rollbackErr := websites.UpdateSiteDirectory(site.ID, site.Root, site.RunDir, previous)
			Fail(w, http.StatusBadRequest, "同步 FTP 目录失败："+errors.Join(err, rollbackErr).Error())
			return
		}
	}
	reply := directoryReply(site.ID, settings)
	reply.FTPSynced = synced
	OK(w, reply)
}

func (s *Server) handleSiteDefaultIndex(w http.ResponseWriter, r *http.Request) {
	site, ok := siteFromRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		IndexFiles *string `json:"index_files"`
	}
	if err := readJSON(r, &req); err != nil || req.IndexFiles == nil {
		Fail(w, http.StatusBadRequest, "参数错误")
		return
	}
	settings, err := websites.UpdateSiteIndex(site.ID, *req.IndexFiles)
	if err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	OK(w, settings)
}

func (s *Server) handleSiteLogs(w http.ResponseWriter, r *http.Request) {
	site, ok := siteFromRequest(w, r)
	if !ok {
		return
	}
	logType := r.URL.Query().Get("type")
	if logType != "access" && logType != "error" {
		Fail(w, http.StatusBadRequest, "请选择访问日志或错误日志")
		return
	}
	path, err := websites.SiteLogPath(site, logType)
	if err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	reply := struct {
		Path     string `json:"path"`
		Content  string `json:"content"`
		Disabled bool   `json:"disabled"`
	}{Path: path, Disabled: path == ""}
	if path != "" {
		f, err := util.OpenRegularFile(path)
		if err == nil {
			defer f.Close()
			reply.Content, err = logFileTail(f, 300)
		} else if os.IsNotExist(err) {
			err = nil
		}
		if err != nil {
			Fail(w, http.StatusInternalServerError, "读取网站日志失败: "+err.Error())
			return
		}
	}
	OK(w, reply)
}
