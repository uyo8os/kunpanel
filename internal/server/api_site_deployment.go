package server

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"kunpanel/internal/appstore"
	"kunpanel/internal/dbmgr"
	"kunpanel/internal/websites"
)

func siteDatabaseSpec(instance, name, profile string) (websites.SiteDatabase, error) {
	instance = strings.TrimSpace(instance)
	name = strings.ToLower(strings.TrimSpace(name))
	if instance == "" || !dbmgr.ValidIdentifier(name) {
		return websites.SiteDatabase{}, fmt.Errorf("请选择数据库实例并填写有效的业务库名")
	}
	if strings.EqualFold(strings.TrimSpace(profile), "v2board") {
		if _, installed := appstore.NativeMySQLInstance(instance); !installed {
			return websites.SiteDatabase{}, fmt.Errorf("V2Board 预设需要选择已安装的原生 MySQL")
		}
	}
	return websites.SiteDatabase{Instance: instance, Name: name}, nil
}

func siteDatabaseConnection(site websites.Site) (dbmgr.Connection, error) {
	if site.Database == nil {
		return dbmgr.Connection{}, dbmgr.ErrNoConnection
	}
	c, err := dbmgr.GetConnection(site.Database.Instance, site.Database.Name)
	if err != nil {
		return dbmgr.Connection{}, err
	}
	if c.SiteID != site.ID {
		return dbmgr.Connection{}, fmt.Errorf("数据库名已被使用，请为此站点选择其他库名")
	}
	return c, nil
}

func provisionSiteDatabase(site websites.Site, opts dbmgr.AccountOptions) (dbmgr.Connection, error) {
	opts.SiteID = site.ID
	return dbmgr.ProvisionConnection(site.Database.Instance, site.Database.Name, opts, true)
}

func (s *Server) handleSiteDeployment(w http.ResponseWriter, r *http.Request) {
	site, err := websites.GetSite(r.PathValue("id"))
	if err != nil {
		Fail(w, http.StatusNotFound, err.Error())
		return
	}
	if site.Type != "php" || site.DeployProfile == "" {
		Fail(w, http.StatusBadRequest, "站点未选择 PHP 部署预设")
		return
	}
	OK(w, websites.CheckDeployment(site))
}

func (s *Server) handleSiteDeploymentPermissions(w http.ResponseWriter, r *http.Request) {
	id, ok := safeID(r.PathValue("id"))
	if !ok {
		Fail(w, http.StatusBadRequest, "非法站点 ID")
		return
	}
	dirs, err := websites.RepairDeploymentPermissions(id)
	if err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	OK(w, map[string]any{"directories": dirs})
}

func (s *Server) handleSiteDatabase(w http.ResponseWriter, r *http.Request) {
	id, ok := safeID(r.PathValue("id"))
	if !ok {
		Fail(w, http.StatusBadRequest, "非法站点 ID")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodPost {
		unlock := lockAppOp("site-db:" + id)
		defer unlock()
	}
	site, err := websites.GetSite(id)
	if err != nil {
		Fail(w, http.StatusNotFound, err.Error())
		return
	}
	c, connectionErr := siteDatabaseConnection(site)
	if r.Method == http.MethodGet {
		if r.URL.Query().Get("reveal") == "1" {
			if connectionErr != nil {
				Fail(w, http.StatusNotFound, connectionErr.Error())
				return
			}
			OK(w, c)
			return
		}
		result := map[string]any{"database": site.Database, "ready": connectionErr == nil}
		if site.Database != nil && connectionErr != nil && !errors.Is(connectionErr, dbmgr.ErrNoConnection) {
			result["error"] = connectionErr.Error()
		}
		OK(w, result)
		return
	}
	var req struct {
		websites.SiteDatabase
		Existing bool   `json:"existing"`
		Username string `json:"username"`
	}
	if err := readJSON(r, &req); err != nil {
		Fail(w, http.StatusBadRequest, "参数错误")
		return
	}
	database, err := siteDatabaseSpec(req.Instance, req.Name, site.DeployProfile)
	if err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if connectionErr == nil {
		if *site.Database != database {
			Fail(w, http.StatusConflict, "站点已有数据库，请在数据库页面管理")
			return
		}
		OK(w, c)
		return
	}
	if _, ok := appstore.InstanceRecord(database.Instance); !ok {
		Fail(w, http.StatusBadRequest, "未安装所选数据库实例")
		return
	}
	options := dbmgr.AccountOptions{SiteID: site.ID, User: req.Username}
	if req.Existing {
		// Older site deletions can leave a retained database linked to a missing site.
		if previous, err := dbmgr.GetConnection(database.Instance, database.Name); err == nil && previous.SiteID != "" && previous.SiteID != site.ID {
			if _, err := websites.GetSite(previous.SiteID); err != nil {
				if err := dbmgr.ReleaseSiteDatabase(database.Instance, database.Name, previous.SiteID, false); err != nil {
					Fail(w, http.StatusInternalServerError, err.Error())
					return
				}
			}
		}
		c, err := dbmgr.ProvisionConnection(database.Instance, database.Name, options, false)
		if err != nil {
			Fail(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := websites.SetSiteDatabase(site.ID, database); err != nil {
			rollbackErr := dbmgr.ReleaseSiteDatabase(database.Instance, database.Name, site.ID, false)
			Fail(w, http.StatusInternalServerError, errors.Join(err, rollbackErr).Error())
			return
		}
		OK(w, c)
		return
	}
	if err := websites.SetSiteDatabase(site.ID, database); err != nil {
		Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	site.Database = &database
	c, err = provisionSiteDatabase(site, options)
	if err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	OK(w, c)
}
