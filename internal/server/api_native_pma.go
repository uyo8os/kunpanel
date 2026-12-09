package server

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"kunpanel/internal/appstore"
	"kunpanel/internal/nativephp"
	"kunpanel/internal/nativepma"
	"kunpanel/internal/taskx"
)

const nativePMATask = "app-native-phpmyadmin"

func (s *Server) handleNativePMAVersion(w http.ResponseWriter, r *http.Request) {
	version, err := nativepma.Latest()
	if err != nil {
		Fail(w, http.StatusBadGateway, "获取 phpMyAdmin 官方版本失败: "+err.Error())
		return
	}
	OK(w, map[string]string{"version": version})
}

func managedPMADatabases() []nativepma.Database {
	list, _ := appstore.List()
	var dbs []nativepma.Database
	for _, instance := range list {
		if !appstore.IsMySQLKey(instance.Key) && instance.Key != "mariadb" {
			continue
		}
		port, _ := strconv.Atoi(instance.Params["Port"])
		name := "MySQL（容器）"
		if instance.InstallMode == "native" {
			name = "MySQL（原生）"
		}
		if instance.Key == "mariadb" {
			name = "MariaDB"
		}
		if port > 0 && port <= 65535 {
			dbs = append(dbs, nativepma.Database{Key: instance.Key, Name: name, Port: port})
		}
	}
	slices.SortFunc(dbs, func(a, b nativepma.Database) int { return a.ServerID() - b.ServerID() })
	return dbs
}

func (s *Server) installNativePMA(w http.ResponseWriter, params map[string]string) {
	version, password := strings.TrimSpace(params["Version"]), params["AccessPassword"]
	_, exists := appstore.NativePMAInstance()
	upgrading := params["UpgradeKey"] == appstore.NativePMAKey
	if version == "" || exists != upgrading {
		Fail(w, http.StatusBadRequest, "请选择 phpMyAdmin 官方版本及正确的安装操作")
		return
	}
	var opt nativepma.Settings
	if upgrading {
		var err error
		opt, err = nativepma.ReadSettings()
		if err != nil {
			Fail(w, http.StatusBadRequest, "无法读取原生 phpMyAdmin 配置")
			return
		}
	} else {
		opt.PHP, opt.Host = params["PHP"], strings.Trim(strings.TrimSpace(params["Host"]), "[]")
		opt.Port, _ = strconv.Atoi(params["Port"])
		opt.PanelOnly = params["PublicAccess"] == "false"
		if err := opt.Validate(); err != nil {
			Fail(w, http.StatusBadRequest, err.Error())
			return
		}
		if !opt.PanelOnly {
			if err := nativepma.ValidateAccessPassword(password); err != nil {
				Fail(w, http.StatusBadRequest, err.Error())
				return
			}
		}
	}
	minor, err := nativephp.Minor(opt.PHP)
	if err != nil || minor != opt.PHP {
		Fail(w, http.StatusBadRequest, "请选择已安装的原生 PHP 分支")
		return
	}
	phpKey := appstore.NativePHPKey(minor)
	t, err := taskx.M.Start(nativePMATask, func(log io.Writer) error {
		unlockNG := lockAppOp("nginx")
		defer unlockNG()
		unlockPHP := lockAppOp(phpKey)
		defer unlockPHP()
		unlock := lockAppOp(appstore.NativePMAKey)
		defer unlock()
		if _, ok := appstore.NativePHPInstance(phpKey); !ok {
			return fmt.Errorf("所选原生 PHP 未安装")
		}
		if _, ok := appstore.NativeNginxInstance(); !ok {
			return fmt.Errorf("请先安装原生 Nginx")
		}
		if _, exists := appstore.NativePMAInstance(); exists != upgrading {
			return fmt.Errorf("原生 phpMyAdmin 安装状态已变化，请刷新应用列表")
		}
		latest, err := nativepma.Latest()
		if err != nil {
			return err
		}
		if latest != version {
			return fmt.Errorf("所选 phpMyAdmin 版本已变化，请刷新版本")
		}
		if upgrading {
			return nativepma.Upgrade(version, log)
		}
		if err := nativepma.Install(opt, version, password, managedPMADatabases(), log); err != nil {
			return err
		}
		if err := appstore.RegisterNativePMA(opt); err != nil {
			return errors.Join(err, nativepma.Uninstall())
		}
		return nil
	})
	if err != nil {
		Fail(w, http.StatusConflict, err.Error())
		return
	}
	OK(w, t)
}

func (s *Server) nativePMAAction(w http.ResponseWriter, action string) {
	unlockNG := lockAppOp("nginx")
	defer unlockNG()
	unlock := lockAppOp(appstore.NativePMAKey)
	defer unlock()
	if _, ok := appstore.NativePMAInstance(); !ok {
		Fail(w, http.StatusNotFound, "原生 phpMyAdmin 未安装")
		return
	}
	if action == "uninstall" {
		if err := nativepma.Uninstall(); err != nil {
			Fail(w, http.StatusBadRequest, err.Error())
			return
		}
		if err := appstore.ForgetNativePMA(); err != nil {
			Fail(w, http.StatusInternalServerError, err.Error())
			return
		}
	} else if err := nativepma.Action(action); err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if action == "stop" || action == "uninstall" {
		s.pmaPanel.revoke("")
	}
	OK(w, nil)
}

func (s *Server) nativePMAInfo(w http.ResponseWriter) {
	opt, err := nativepma.ReadSettings()
	if err != nil {
		Fail(w, http.StatusBadRequest, "无法读取原生 phpMyAdmin 配置")
		return
	}
	OK(w, map[string]any{"version": nativepma.Version(), "status": nativepma.Status(), "settings": opt,
		"url": opt.URL(), "username": nativepma.AccessUser, "public_password_configured": nativepma.HasPublicPassword()})
}

func (s *Server) nativePMAAccess(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Database string `json:"database"`
		Name     string `json:"name"`
		Mode     string `json:"mode"`
	}
	if err := readJSON(r, &req); err != nil {
		Fail(w, http.StatusBadRequest, "请求格式有误")
		return
	}
	if req.Mode != "" && req.Mode != "public" && req.Mode != "panel" {
		Fail(w, http.StatusBadRequest, "无效的 phpMyAdmin 访问方式")
		return
	}
	unlockNG := lockAppOp("nginx")
	defer unlockNG()
	unlock := lockAppOp(appstore.NativePMAKey)
	defer unlock()
	opt, err := nativepma.ReadSettings()
	if err != nil || nativepma.Status() != "running" {
		Fail(w, http.StatusBadRequest, "原生 phpMyAdmin 未运行")
		return
	}
	if req.Mode != "panel" && opt.PanelOnly {
		Fail(w, http.StatusBadRequest, "phpMyAdmin 公共访问已关闭，请通过面板访问")
		return
	}
	dbs := managedPMADatabases()
	if err := nativepma.ConfigureDatabases(dbs); err != nil {
		Fail(w, http.StatusBadRequest, "同步数据库实例失败: "+err.Error())
		return
	}
	serverID := 0
	for _, db := range dbs {
		if db.Key == req.Database {
			serverID = db.ServerID()
			break
		}
	}
	if req.Mode == "panel" {
		if req.Database != "" && serverID == 0 {
			Fail(w, http.StatusBadRequest, "phpMyAdmin 无法找到所选数据库实例")
			return
		}
		if err := nativepma.EnsurePanelAccess(); err != nil {
			Fail(w, http.StatusBadGateway, "面板入口未就绪: "+err.Error())
			return
		}
		address, err := s.openPanelPMA(w, r, req.Database, req.Name, serverID)
		if err != nil {
			Fail(w, http.StatusBadRequest, err.Error())
			return
		}
		OK(w, map[string]string{"url": address})
		return
	}
	address := opt.URL()
	if serverID > 0 {
		q := url.Values{"server": {strconv.Itoa(serverID)}}
		if req.Name != "" {
			q.Set("db", req.Name)
		}
		address += "?" + q.Encode()
	}
	OK(w, map[string]string{"url": address})
}

func (s *Server) nativePMAPublicAccess(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled  *bool  `json:"enabled"`
		Port     int    `json:"port"`
		Password string `json:"password"`
	}
	if err := readJSON(r, &req); err != nil || req.Enabled == nil {
		Fail(w, http.StatusBadRequest, "请选择是否启用公共访问")
		return
	}
	unlockNG := lockAppOp("nginx")
	defer unlockNG()
	unlock := lockAppOp(appstore.NativePMAKey)
	defer unlock()
	if *req.Enabled {
		if err := nativepma.ConfigureDatabases(managedPMADatabases()); err != nil {
			Fail(w, http.StatusBadRequest, "更新 phpMyAdmin 运行配置失败: "+err.Error())
			return
		}
	}
	if err := nativepma.SetPublicAccess(*req.Enabled, req.Port, req.Password); err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	OK(w, nil)
}

func (s *Server) nativePMAAccessPasswordGet(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	unlock := lockAppOp(appstore.NativePMAKey)
	defer unlock()
	if _, ok := appstore.NativePMAInstance(); !ok {
		Fail(w, http.StatusNotFound, "原生 phpMyAdmin 未安装")
		return
	}
	password, err := nativepma.AccessPassword()
	if err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	OK(w, map[string]string{"password": password})
}

func (s *Server) nativePMAAccessPassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Password string `json:"password"`
	}
	if err := readJSON(r, &req); err != nil {
		Fail(w, http.StatusBadRequest, "请求格式有误")
		return
	}
	if err := nativepma.ChangeAccessPassword(req.Password); err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	OK(w, nil)
}
