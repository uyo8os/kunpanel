package server

import (
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"kunpanel/internal/appstore"
	"kunpanel/internal/dbmgr"
	"kunpanel/internal/nativeftp"
	"kunpanel/internal/websites"
)

func (s *Server) handleSiteList(w http.ResponseWriter, r *http.Request) {
	list, err := websites.List()
	if err != nil {
		Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	OK(w, list)
}

func (s *Server) handleNginxStatus(w http.ResponseWriter, r *http.Request) {
	OK(w, struct {
		websites.ReloadMode
		WebRoot string `json:"web_root"`
	}{websites.DetectNginx(), websites.WebRoot()})
}

// handleSiteUpdate 编辑站点(代理目标 / 端口 / 备注)
func (s *Server) handleSiteUpdate(w http.ResponseWriter, r *http.Request) {
	id, ok := safeID(r.PathValue("id"))
	if !ok {
		Fail(w, http.StatusBadRequest, "非法站点 ID")
		return
	}
	var req struct {
		Domain    *string `json:"domain"`
		ProxyTo   string  `json:"proxy_to"`
		ProxyHost string  `json:"proxy_host"` // 发往上游的 Host 头(空 = $http_host)
		Remark    string  `json:"remark"`
		PhpKey    string  `json:"php_key"` // PHP 站点:切换 PHP 实例(多版本)
		Port      int     `json:"port"`
	}
	if err := readJSON(r, &req); err != nil {
		Fail(w, http.StatusBadRequest, "参数错误")
		return
	}
	if err := websites.UpdateSiteDetailsAndDomains(id, req.ProxyTo, req.Remark, req.Port, req.ProxyHost, req.PhpKey, req.Domain); err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	site, err := websites.GetSite(id)
	if err != nil {
		Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	OK(w, site)
}

// handleSiteSetType 站点类型互转(static / proxy / php)
func (s *Server) handleSiteSetType(w http.ResponseWriter, r *http.Request) {
	id, ok := safeID(r.PathValue("id"))
	if !ok {
		Fail(w, http.StatusBadRequest, "非法站点 ID")
		return
	}
	var req struct {
		Type      string `json:"type"`       // 目标类型:static / proxy / php
		Target    string `json:"target"`     // proxy:反代目标
		PhpKey    string `json:"php_key"`    // php:PHP 实例键
		ProxyHost string `json:"proxy_host"` // 发送域名(空 = $http_host)
	}
	if err := readJSON(r, &req); err != nil {
		Fail(w, http.StatusBadRequest, "参数错误")
		return
	}
	if err := websites.SetSiteType(id, req.Type, req.Target, req.PhpKey, req.ProxyHost); err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	site, err := websites.GetSite(id)
	if err != nil {
		Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if site.Type == "php" && site.PHPMode != "native" {
		_ = appstore.EnsurePhpMounts(nil)
	}
	OK(w, site)
}

type siteAddReq struct {
	Domain       string                `json:"domain"`
	Type         string                `json:"type"`
	ProxyTo      string                `json:"proxy_to"`
	ProxyHost    string                `json:"proxy_host"` // 发往上游的 Host 头(空 = $http_host)
	Port         int                   `json:"port"`
	Remark       string                `json:"remark"`
	RootDir      string                `json:"root_dir"`
	SkipHomepage bool                  `json:"skip_homepage"`
	DbInstance   string                `json:"db_instance"`
	DbName       string                `json:"db_name"`
	DbAccount    *dbmgr.AccountOptions `json:"db_account"`
	FTPAccount   *struct {
		Name     string `json:"name"`
		Password string `json:"password"`
	} `json:"ftp_account"`
	PhpKey string `json:"php_key"` // PHP 站点:选择 PHP 实例(多版本)
}

func (s *Server) handleSiteAdd(w http.ResponseWriter, r *http.Request) {
	var req siteAddReq
	if err := readJSON(r, &req); err != nil {
		Fail(w, http.StatusBadRequest, "参数错误")
		return
	}
	var database *websites.SiteDatabase
	if req.DbAccount != nil && req.DbInstance != "" && req.DbName != "" {
		spec, err := siteDatabaseSpec(req.DbInstance, req.DbName)
		if err != nil {
			Fail(w, http.StatusBadRequest, err.Error())
			return
		}
		database = &spec
	}
	site, err := websites.Create(websites.CreateOpts{
		Domain: req.Domain, SiteType: req.Type, ProxyTo: req.ProxyTo,
		ProxyHost: req.ProxyHost, RootDir: req.RootDir, Remark: req.Remark, Port: req.Port, PhpKey: req.PhpKey,
		Database: database, SkipHomepage: req.SkipHomepage,
	})
	if err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	// PHP 站点需确保 PHP 运行时挂载了站点根目录
	if site.Type == "php" && site.PHPMode != "native" {
		_ = appstore.EnsurePhpMounts(nil)
	}
	// 可选:同步创建数据库
	dbErr := ""
	var connection *dbmgr.Connection
	if req.DbInstance != "" && req.DbName != "" {
		if req.DbAccount != nil {
			unlock := lockAppOp("site-db:" + site.ID)
			current, err := websites.GetSite(site.ID)
			if err == nil && current.Database != nil && *current.Database == *database {
				var c dbmgr.Connection
				c, err = provisionSiteDatabase(current, *req.DbAccount)
				if err == nil {
					connection = &c
				}
			}
			unlock()
			if err != nil {
				dbErr = err.Error()
			} else {
				site = &current
			}
		} else if err := dbmgr.CreateDatabase(req.DbInstance, req.DbName); err != nil {
			dbErr = err.Error()
		}
	}
	var ftpName, ftpErr string
	if req.FTPAccount != nil {
		name := strings.TrimSpace(req.FTPAccount.Name)
		if name == "" {
			name = "ftp_" + strings.TrimPrefix(site.ID, "site_")
		}
		password := req.FTPAccount.Password
		if password == "" {
			password = rand.Text() + "a1!"
		}
		if err := createSiteFTP(site.ID, name, password); err != nil {
			ftpErr = err.Error()
		} else {
			ftpName = name
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	OK(w, map[string]any{"site": site, "db_error": dbErr, "db_connection": connection,
		"ftp_error": ftpErr, "ftp_account": ftpName})
}

func createSiteFTP(id, name, password string) error {
	unlock := lockAppOp(appstore.NativeFTPKey)
	defer unlock()
	if !appstore.HasNativeFTP() {
		return fmt.Errorf("请先在应用商店安装 Pure-FTPd")
	}
	site, err := websites.GetSite(id)
	if err != nil {
		return err
	}
	owner, _ := websites.ProjectFileUser(site)
	return nativeftp.ChangeAccount("add", name, password, site.ID, site.Root, owner, true)
}

func (s *Server) handleSiteResources(w http.ResponseWriter, r *http.Request) {
	site, err := websites.GetSite(r.PathValue("id"))
	if err != nil {
		Fail(w, http.StatusNotFound, err.Error())
		return
	}
	unlockFTP := lockAppOp(appstore.NativeFTPKey)
	defer unlockFTP()
	ftpInstalled := appstore.HasNativeFTP()
	result := map[string]any{"ftp_installed": ftpInstalled}
	if connection, err := siteDatabaseConnection(site); err == nil {
		result["database"] = site.Database
		if appstore.IsMySQLKey(site.Database.Instance) || site.Database.Instance == "mariadb" {
			result["database_account"] = connection.User
		}
	} else if site.Database != nil && !errors.Is(err, dbmgr.ErrNoConnection) {
		result["database_warning"] = err.Error()
	}
	var accounts []nativeftp.Account
	if ftpInstalled {
		var err error
		accounts, err = nativeftp.SiteAccounts(site.ID)
		if err != nil {
			result["ftp_warning"] = err.Error()
		}
	}
	result["ftp_accounts"] = accounts
	w.Header().Set("Cache-Control", "no-store")
	OK(w, result)
}

func (s *Server) handleSiteToggle(w http.ResponseWriter, r *http.Request) {
	id, ok := safeID(r.PathValue("id"))
	if !ok {
		Fail(w, http.StatusBadRequest, "非法站点 ID")
		return
	}
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := readJSON(r, &req); err != nil {
		Fail(w, http.StatusBadRequest, "参数错误")
		return
	}
	if _, err := websites.GetSite(id); err != nil {
		Fail(w, http.StatusNotFound, err.Error())
		return
	}
	if err := websites.Toggle(id, req.Enabled); err != nil {
		Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	OK(w, nil)
}

func (s *Server) handleSiteDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := safeID(r.PathValue("id"))
	if !ok {
		Fail(w, http.StatusBadRequest, "非法站点 ID")
		return
	}
	var req struct {
		RemoveFiles     bool                   `json:"remove_files"`
		Database        *websites.SiteDatabase `json:"remove_database"`
		DatabaseAccount bool                   `json:"remove_database_account"`
		FTPAccounts     []string               `json:"remove_ftp_accounts"`
	}
	if r.ContentLength != 0 && r.Body != nil {
		if err := readJSON(r, &req); err != nil {
			Fail(w, http.StatusBadRequest, "参数错误")
			return
		}
	}
	unlock := lockAppOp("site-db:" + id)
	defer unlock()
	site, err := websites.GetSite(id)
	if err != nil {
		Fail(w, http.StatusNotFound, err.Error())
		return
	}
	if req.Database != nil && (site.Database == nil || *req.Database != *site.Database) {
		Fail(w, http.StatusConflict, "网站关联的数据库已改变，请重新确认")
		return
	}
	if len(req.FTPAccounts) > 0 {
		unlockFTP := lockAppOp(appstore.NativeFTPKey)
		defer unlockFTP()
	}
	var warnings []string
	if err := websites.Delete(id, req.RemoveFiles); err != nil {
		if _, lookupErr := websites.GetSite(id); lookupErr == nil {
			Fail(w, http.StatusBadRequest, err.Error())
			return
		}
		warnings = append(warnings, err.Error())
	}
	if site.Database != nil {
		var warning string
		var err error
		if req.Database != nil {
			warning, err = dbmgr.RemoveDatabase(site.Database.Instance, site.Database.Name, id, req.DatabaseAccount)
		} else {
			err = dbmgr.ReleaseSiteDatabase(site.Database.Instance, site.Database.Name, id, false)
		}
		if err != nil {
			warnings = append(warnings, "数据库处理失败："+err.Error())
		}
		if warning != "" {
			warnings = append(warnings, warning)
		}
	}
	if len(req.FTPAccounts) > 0 {
		if err := nativeftp.RemoveSiteAccounts(id, req.FTPAccounts); err != nil {
			warnings = append(warnings, "FTP 账号删除失败："+err.Error())
		}
	}
	OK(w, map[string]any{"warnings": warnings})
}

// handleSiteBatchDelete 批量删除站点
func (s *Server) handleSiteBatchDelete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs         []string `json:"ids"`
		RemoveFiles bool     `json:"remove_files"`
	}
	if err := readJSON(r, &req); err != nil {
		Fail(w, http.StatusBadRequest, "参数错误")
		return
	}
	n, err := websites.DeleteMany(req.IDs, req.RemoveFiles)
	if err != nil && n == 0 {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	OK(w, map[string]any{"deleted": n, "warning": errString(err)})
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

var _ = strconv.Itoa

// handleSiteDomains 站点域名管理(查看/修改)
func (s *Server) handleSiteDomains(w http.ResponseWriter, r *http.Request) {
	id, ok := safeID(r.PathValue("id"))
	if !ok {
		Fail(w, http.StatusBadRequest, "非法站点 ID")
		return
	}
	if r.Method == http.MethodGet {
		site, err := websites.GetSite(id)
		if err != nil {
			Fail(w, http.StatusBadRequest, err.Error())
			return
		}
		OK(w, site)
		return
	}
	var req struct {
		Domain string `json:"domain"`
	}
	if err := readJSON(r, &req); err != nil || req.Domain == "" {
		Fail(w, http.StatusBadRequest, "参数错误")
		return
	}
	if err := websites.UpdateDomains(id, req.Domain); err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	OK(w, nil)
}

// handleSiteConfGet 读取站点 nginx 配置原文
func (s *Server) handleSiteConfGet(w http.ResponseWriter, r *http.Request) {
	id, ok := safeID(r.PathValue("id"))
	if !ok {
		Fail(w, http.StatusBadRequest, "非法站点 ID")
		return
	}
	content, err := websites.GetSiteConf(id)
	if err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	OK(w, map[string]string{"content": content, "revision": websites.SiteConfRevision(content)})
}

// handleSiteConfSave 保存站点 nginx 配置(校验失败自动还原)
func (s *Server) handleSiteConfSave(w http.ResponseWriter, r *http.Request) {
	id, ok := safeID(r.PathValue("id"))
	if !ok {
		Fail(w, http.StatusBadRequest, "非法站点 ID")
		return
	}
	var req struct {
		Content  string `json:"content"`
		Revision string `json:"revision"`
	}
	if err := readJSON(r, &req); err != nil {
		Fail(w, http.StatusBadRequest, "参数错误")
		return
	}
	revision, err := websites.SaveSiteConf(id, req.Content, req.Revision)
	if errors.Is(err, websites.ErrSiteConfChanged) {
		Fail(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	OK(w, map[string]string{"revision": revision})
}

// handleSiteHotlink 站点防盗链开关
func (s *Server) handleSiteHotlink(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled bool   `json:"enabled"`
		Allow   string `json:"allow"`
	}
	if err := readJSON(r, &req); err != nil {
		Fail(w, http.StatusBadRequest, "参数错误")
		return
	}
	if err := websites.SetSiteHotlink(r.PathValue("id"), req.Enabled, req.Allow); err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	OK(w, nil)
}

// handleAntiParsingGet / handleAntiParsingSet 防恶意解析开关
func (s *Server) handleAntiParsingGet(w http.ResponseWriter, r *http.Request) {
	OK(w, map[string]bool{"enabled": websites.AntiParsingEnabled()})
}

func (s *Server) handleAntiParsingSet(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := readJSON(r, &req); err != nil {
		Fail(w, http.StatusBadRequest, "参数错误")
		return
	}
	if err := websites.AntiParsingStatusToggle(req.Enabled); err != nil {
		Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	OK(w, nil)
}

// handleSiteRewriteGet / Save 伪静态(重写规则)
func (s *Server) handleSiteRewriteGet(w http.ResponseWriter, r *http.Request) {
	content, err := websites.GetRewrite(r.PathValue("id"))
	if err != nil {
		Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	OK(w, map[string]string{"content": content})
}

func (s *Server) handleSiteRewriteSave(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Content string `json:"content"`
	}
	if err := readJSON(r, &req); err != nil {
		Fail(w, http.StatusBadRequest, "参数错误")
		return
	}
	if err := websites.SetRewrite(r.PathValue("id"), req.Content); err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	OK(w, nil)
}

// handleSiteExtras 站点 HTTPS 增强/默认文档
func (s *Server) handleSiteExtras(w http.ResponseWriter, r *http.Request) {
	var req struct {
		HTTP2        bool    `json:"http2"`
		HSTS         bool    `json:"hsts"`
		IndexFiles   *string `json:"index_files"`
		BrowserCache bool    `json:"browser_cache"`
		RateLimit    int     `json:"rate_limit"`
		Maintenance  bool    `json:"maintenance"`
		SecHeaders   bool    `json:"sec_headers"`
	}
	if err := readJSON(r, &req); err != nil {
		Fail(w, http.StatusBadRequest, "参数错误")
		return
	}
	if err := websites.SetSiteExtras(r.PathValue("id"), req.HTTP2, req.HSTS, req.IndexFiles, req.BrowserCache, req.RateLimit, req.Maintenance, req.SecHeaders); err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	OK(w, nil)
}

// handleGzipGet / Set 全站 Gzip 开关
func (s *Server) handleGzipGet(w http.ResponseWriter, r *http.Request) {
	if _, ok := appstore.NativeNginxInstance(); ok {
		value, err := nativeNginxGzip()
		if err != nil {
			Fail(w, http.StatusBadRequest, err.Error())
			return
		}
		OK(w, map[string]bool{"enabled": value == "on"})
		return
	}
	OK(w, map[string]bool{"enabled": websites.GzipEnabled()})
}

func (s *Server) handleGzipSet(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := readJSON(r, &req); err != nil {
		Fail(w, http.StatusBadRequest, "参数错误")
		return
	}
	if _, ok := appstore.NativeNginxInstance(); ok {
		unlock := lockAppOp("nginx")
		defer unlock()
		value, err := nativeNginxGzip()
		if err == nil && (value != "" || websites.GzipEnabled()) {
			setting := "off"
			if req.Enabled {
				setting = "on"
			}
			_, err = updateNativeNginxPerformance(map[string]string{"gzip": setting})
			if err == nil {
				OK(w, nil)
				return
			}
		}
		if err != nil {
			Fail(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if err := websites.ApplyGzip(req.Enabled); err != nil {
		Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	OK(w, nil)
}

// handleSiteUpstreamsGet / Save 反代负载均衡后端
func (s *Server) handleSiteUpstreamsGet(w http.ResponseWriter, r *http.Request) {
	OK(w, map[string]string{"content": websites.GetSiteUpstreams(r.PathValue("id"))})
}

func (s *Server) handleSiteUpstreamsSave(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Content string `json:"content"`
	}
	if err := readJSON(r, &req); err != nil {
		Fail(w, http.StatusBadRequest, "参数错误")
		return
	}
	if err := websites.SetSiteUpstreams(r.PathValue("id"), req.Content); err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	OK(w, nil)
}

// ---------- 子域名绑定 ----------

func (s *Server) handleSubsGet(w http.ResponseWriter, r *http.Request) {
	id, ok := safeID(r.PathValue("id"))
	if !ok {
		Fail(w, http.StatusBadRequest, "非法站点 ID")
		return
	}
	site, err := websites.GetSite(id)
	if err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	OK(w, site.Subs)
}

func (s *Server) handleSubsSet(w http.ResponseWriter, r *http.Request) {
	id, ok := safeID(r.PathValue("id"))
	if !ok {
		Fail(w, http.StatusBadRequest, "非法站点 ID")
		return
	}
	var req struct {
		Subs []websites.SiteSub `json:"subs"`
	}
	if err := readJSON(r, &req); err != nil {
		Fail(w, http.StatusBadRequest, "参数错误")
		return
	}
	if err := websites.SetSiteSubs(id, req.Subs); err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	site, err := websites.GetSite(id)
	if err != nil {
		Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	OK(w, site.Subs)
}
