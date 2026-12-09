package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"kunpanel/internal/appstore"
	"kunpanel/internal/nativeftp"
	"kunpanel/internal/taskx"
	"kunpanel/internal/util"
	"kunpanel/internal/websites"
)

func (s *Server) handleNativeFTPVersion(w http.ResponseWriter, r *http.Request) {
	version, err := nativeftp.Latest(r.Context())
	if err != nil {
		Fail(w, http.StatusBadGateway, err.Error())
		return
	}
	settings, _, _ := nativeftp.ReadSettings()
	OK(w, map[string]any{"latest": version, "installed": nativeftp.Version(), "retained_port": settings.Port})
}

func (s *Server) installNativeFTP(w http.ResponseWriter, params map[string]string) {
	upgrading := params["UpgradeKey"] == appstore.NativeFTPKey
	if params["UpgradeKey"] != "" && !upgrading || upgrading != appstore.HasNativeFTP() {
		Fail(w, http.StatusConflict, "Pure-FTPd 安装状态已变化，请刷新页面")
		return
	}
	port, _ := strconv.Atoi(params["Port"])
	if port < 1 || port > 65535 {
		Fail(w, http.StatusBadRequest, "请输入有效的 FTP 控制端口")
		return
	}
	task, err := taskx.M.Start("app-pure-ftpd-native", func(log io.Writer) error {
		unlock := lockAppOp(appstore.NativeFTPKey)
		defer unlock()
		if appstore.HasNativeFTP() != upgrading {
			return fmt.Errorf("Pure-FTPd 安装状态已变化")
		}
		version, err := nativeftp.Latest(context.Background())
		if err != nil {
			return err
		}
		if version != params["Version"] {
			return fmt.Errorf("Pure-FTPd 官方版本已变化，请刷新版本")
		}
		if err := nativeftp.Install(version, port, upgrading, log); err != nil {
			return err
		}
		if !upgrading {
			if err := appstore.RegisterNativeFTP(); err != nil {
				return errors.Join(err, nativeftp.Uninstall())
			}
		}
		return nil
	})
	if err != nil {
		Fail(w, http.StatusConflict, err.Error())
		return
	}
	OK(w, task)
}

func (s *Server) nativeFTPAction(w http.ResponseWriter, action string) {
	unlock := lockAppOp(appstore.NativeFTPKey)
	defer unlock()
	if !appstore.HasNativeFTP() {
		Fail(w, http.StatusNotFound, "原生 Pure-FTPd 未安装")
		return
	}
	var err error
	if action == "uninstall" {
		if err = nativeftp.Uninstall(); err == nil {
			err = appstore.ForgetNativeFTP()
		}
	} else {
		err = nativeftp.Action(action)
	}
	if err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	OK(w, nil)
}

func (s *Server) nativeFTPRuntime(w http.ResponseWriter) {
	unlock := lockAppOp(appstore.NativeFTPKey)
	defer unlock()
	if !appstore.HasNativeFTP() {
		Fail(w, http.StatusNotFound, "原生 Pure-FTPd 未安装")
		return
	}
	settings, content, err := nativeftp.ReadSettings()
	if err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	accounts, err := nativeftp.Accounts()
	if err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	OK(w, map[string]any{
		"status": nativeftp.Status(), "version": nativeftp.Version(), "settings": settings,
		"config": content, "path": nativeftp.ConfigPath(), "fingerprint": nativeftp.Fingerprint(),
		"tls_public_key_pin": nativeftp.PublicKeyPin(),
		"accounts":           accounts,
	})
}

func (s *Server) nativeFTPRuntimeAction(w http.ResponseWriter, r *http.Request) {
	unlock := lockAppOp(appstore.NativeFTPKey)
	defer unlock()
	if !appstore.HasNativeFTP() {
		Fail(w, http.StatusNotFound, "原生 Pure-FTPd 未安装")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	action := r.PathValue("action")
	var err error
	switch action {
	case "ports", "limits":
		var req nativeftp.Settings
		if readJSON(r, &req) != nil {
			Fail(w, http.StatusBadRequest, "FTP 配置参数无效")
			return
		}
		current, _, readErr := nativeftp.ReadSettings()
		if readErr != nil {
			err = readErr
			break
		}
		if action == "ports" {
			current.Port, current.PassiveFirst, current.PassiveLast, current.PassiveIP = req.Port, req.PassiveFirst, req.PassiveLast, req.PassiveIP
		} else {
			current.MaxClients, current.MaxPerIP, current.IdleMinutes = req.MaxClients, req.MaxPerIP, req.IdleMinutes
		}
		err = nativeftp.SaveSettings(current)
	case "account-add", "account-edit", "account-toggle", "account-delete", "account-password":
		if action == "account-password" {
			w.Header().Set("Cache-Control", "no-store")
		}
		var req struct {
			Name     string `json:"name"`
			Password string `json:"password"`
			SiteID   string `json:"site_id"`
			Enabled  bool   `json:"enabled"`
		}
		if readJSON(r, &req) != nil {
			Fail(w, http.StatusBadRequest, "FTP 账号参数无效")
			return
		}
		if action == "account-password" {
			var password string
			password, err = nativeftp.AccountPassword(req.Name)
			if err == nil {
				OK(w, map[string]string{"password": password})
				return
			}
			break
		}
		home, owner := "", ""
		if req.SiteID != "" && (action == "account-add" || action == "account-edit") {
			site, err := websites.GetSite(req.SiteID)
			if err != nil {
				Fail(w, http.StatusBadRequest, "所选网站不存在")
				return
			}
			home = site.Root
			owner, _ = websites.ProjectFileUser(site)
		}
		err = nativeftp.ChangeAccount(action[len("account-"):], req.Name, req.Password, req.SiteID, home, owner, req.Enabled)
	case "service-log", "transfer-log":
		w.Header().Set("Cache-Control", "no-store")
		var log string
		if action == "service-log" {
			log, err = util.RunWithTimeout(10*time.Second, "journalctl", "-u", nativeftp.Service, "-n", "200", "--no-pager", "-o", "short-iso")
		} else {
			var req struct {
				Name string `json:"name"`
			}
			if r.ContentLength != 0 {
				if err := readJSON(r, &req); err != nil {
					Fail(w, http.StatusBadRequest, "FTP 日志查询参数无效")
					return
				}
			}
			log, err = ftpTransferLog(req.Name)
		}
		if err == nil {
			OK(w, map[string]string{"content": log})
			return
		}
	default:
		err = fmt.Errorf("不支持的 Pure-FTPd 管理操作")
	}
	if err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	OK(w, nil)
}

func ftpTransferLog(username string) (string, error) {
	file, err := util.OpenRegularFile(nativeftp.TransfersPath())
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer file.Close()
	if username == "" {
		return logFileTail(file, 200)
	}
	return logFileTailMatching(file, 200, func(line string) bool {
		// Pure-FTPd AltLog stats: timestamp, session, user, IP, direction,
		// byte count, duration, then an unquoted filename.
		fields := strings.Fields(line)
		return len(fields) >= 8 && fields[2] == username && (fields[4] == "U" || fields[4] == "D")
	})
}
