package server

import (
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"kunpanel/internal/appstore"
	"kunpanel/internal/nativemysql"
	"kunpanel/internal/taskx"
)

const nativeMySQLTask = "app-mysql-native"

func (s *Server) handleNativeMySQLVersions(w http.ResponseWriter, r *http.Request) {
	OK(w, nativemysql.Versions())
}

func (s *Server) handleNativeMySQLRetained(w http.ResponseWriter, r *http.Request) {
	if _, err := appstore.NativeMySQLInstallKey(); err != nil {
		Fail(w, http.StatusConflict, err.Error())
		return
	}
	info, err := nativemysql.Retained()
	if err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	OK(w, info)
}

func (s *Server) installNativeMySQL(w http.ResponseWriter, params map[string]string) {
	version := strings.TrimSpace(params["Version"])
	branch := nativemysql.Branch(version)
	if branch == "" {
		Fail(w, http.StatusBadRequest, "请选择 MySQL 官方版本")
		return
	}
	upgradeKey := params["UpgradeKey"]
	restore := params["RestoreRetained"] == "true"
	fresh := params["FreshInstall"] == "true"
	password := params["RootPassword"]
	port, _ := strconv.Atoi(params["Port"])
	if fresh && (restore || upgradeKey != "") {
		Fail(w, http.StatusBadRequest, "请单独选择全新安装")
		return
	}
	if restore && (upgradeKey != "" || password != "") {
		Fail(w, http.StatusBadRequest, "恢复保留的实例时请沿用原有版本和凭据")
		return
	}
	if upgradeKey != "" {
		if inst, ok := appstore.NativeMySQLInstance(upgradeKey); !ok || nativemysql.Branch(inst.Params["Version"]) != branch {
			Fail(w, http.StatusBadRequest, "原生 MySQL 仅支持同一分支更新")
			return
		}
	} else {
		if _, err := appstore.NativeMySQLInstallKey(); err != nil {
			Fail(w, http.StatusConflict, err.Error())
			return
		}
		if !restore {
			if err := nativemysql.ValidatePassword(password); err != nil {
				Fail(w, http.StatusBadRequest, err.Error())
				return
			}
		}
		if port < 1 || port > 65535 {
			Fail(w, http.StatusBadRequest, "请输入 1 到 65535 范围内的 MySQL 端口")
			return
		}
	}
	t, err := taskx.M.Start(nativeMySQLTask, func(log io.Writer) error {
		unlock := lockAppOp(appstore.ParallelMySQLKey)
		defer unlock()
		release := nativemysql.Release{Branch: branch, Version: version}
		if !restore {
			var err error
			release, err = nativemysql.Latest(branch)
			if err != nil {
				return fmt.Errorf("查询 MySQL 官方版本失败: %w", err)
			}
			if release.Version != version {
				return fmt.Errorf("MySQL 官方版本已更新，请刷新版本列表")
			}
		}
		if upgradeKey != "" {
			instance, ok := appstore.NativeMySQLInstance(upgradeKey)
			if !ok {
				return fmt.Errorf("找不到原生 MySQL 安装记录")
			}
			installedPort, err := strconv.Atoi(instance.Params["Port"])
			if err != nil {
				return fmt.Errorf("原生 MySQL 端口记录无效: %w", err)
			}
			return nativemysql.Upgrade(release, installedPort, log)
		}
		if _, err := appstore.NativeMySQLInstallKey(); err != nil {
			return err
		}
		return nativemysql.Install(release, port, password, fresh, func() error {
			return appstore.RegisterNativeMySQL(port)
		}, log)
	})
	if err != nil {
		Fail(w, http.StatusConflict, err.Error())
		return
	}
	OK(w, t)
}

func (s *Server) nativeMySQLAction(w http.ResponseWriter, key, action string) {
	if action == "uninstall" {
		t, err := taskx.M.Start(nativeMySQLTask, func(log io.Writer) error {
			unlock := lockAppOp(appstore.ParallelMySQLKey)
			defer unlock()
			if _, ok := appstore.NativeMySQLInstance(key); !ok {
				return fmt.Errorf("找不到原生 MySQL 安装记录")
			}
			if err := nativemysql.Uninstall(log); err != nil {
				return err
			}
			return appstore.ForgetNativeMySQL(key)
		})
		if err != nil {
			Fail(w, http.StatusConflict, err.Error())
			return
		}
		OK(w, map[string]string{"task_id": t.ID})
		return
	}
	unlock := lockAppOp(appstore.ParallelMySQLKey)
	defer unlock()
	if _, ok := appstore.NativeMySQLInstance(key); !ok {
		Fail(w, http.StatusNotFound, "找不到原生 MySQL 安装记录")
		return
	}
	if err := nativemysql.Action(action); err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	OK(w, nil)
}
