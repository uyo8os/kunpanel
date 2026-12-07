package server

import (
	"net/http"
	"os"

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

func (s *Server) handleSiteSettings(w http.ResponseWriter, r *http.Request) {
	if site, ok := siteFromRequest(w, r); ok {
		OK(w, websites.SiteSettingsFor(site))
	}
}

func (s *Server) handleSiteDirectory(w http.ResponseWriter, r *http.Request) {
	site, ok := siteFromRequest(w, r)
	if !ok {
		return
	}
	var req struct {
		Root   string `json:"root"`
		RunDir string `json:"run_dir"`
	}
	if err := readJSON(r, &req); err != nil {
		Fail(w, http.StatusBadRequest, "参数错误")
		return
	}
	settings, err := websites.UpdateSiteDirectory(site.ID, req.Root, req.RunDir)
	if err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	OK(w, settings)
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
