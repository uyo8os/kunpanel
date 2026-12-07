package server

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"kunpanel/internal/appstore"
	"kunpanel/internal/nativemysql"
	"kunpanel/internal/nativepma"
	"kunpanel/internal/taskx"
)

func (s *Server) nativeMySQLRuntime(w http.ResponseWriter, r *http.Request, key, action string) {
	if !nativemysql.Installed() {
		Fail(w, http.StatusBadRequest, "未安装原生 MySQL")
		return
	}
	switch action {
	case "conf-get":
		content, err := nativemysql.ReadConfig()
		mysqlRuntimeResponse(w, map[string]string{"content": content, "path": nativemysql.ConfigPath()}, err)
	case "storage":
		data, err := nativemysql.Storage()
		mysqlRuntimeResponse(w, data, err)
	case "status":
		if nativemysql.Status() != "running" {
			Fail(w, http.StatusBadRequest, "请先启动原生 MySQL")
			return
		}
		data, err := nativemysql.RuntimeStatus(r.Context())
		mysqlRuntimeResponse(w, data, err)
	case "performance-get":
		data, err := nativemysql.Performance(r.Context())
		mysqlRuntimeResponse(w, data, err)
	case "errorlog":
		f, err := nativemysql.OpenErrorLog()
		var content string
		if err == nil {
			defer f.Close()
			content, err = logFileTail(f, 150)
		} else if os.IsNotExist(err) {
			err = nil
		}
		mysqlRuntimeResponse(w, map[string]string{"content": content, "path": nativemysql.ErrorLogPath()}, err)
	case "conf-save", "storage-move", "port-save", "performance-save":
		var req struct {
			Content     string            `json:"content"`
			Destination string            `json:"destination"`
			Port        int               `json:"port"`
			Settings    map[string]string `json:"settings"`
		}
		if err := readJSON(r, &req); err != nil ||
			action == "conf-save" && strings.TrimSpace(req.Content) == "" ||
			action == "storage-move" && strings.TrimSpace(req.Destination) == "" ||
			action == "port-save" && (req.Port < 1 || req.Port > 65535) ||
			action == "performance-save" && len(req.Settings) == 0 {
			Fail(w, http.StatusBadRequest, "参数不完整或格式错误")
			return
		}
		task, err := taskx.M.Start(nativeMySQLTask, func(log io.Writer) error {
			unlock := lockAppOp(appstore.ParallelMySQLKey)
			defer unlock()
			if _, ok := appstore.NativeMySQLInstance(key); !ok {
				return fmt.Errorf("找不到原生 MySQL 安装记录")
			}
			switch action {
			case "conf-save":
				fmt.Fprintln(log, "检查 my.cnf 并应用配置")
				return nativemysql.SaveConfig(req.Content)
			case "storage-move":
				return nativemysql.MoveStorage(req.Destination, log)
			case "performance-save":
				fmt.Fprintln(log, "检查并应用性能参数")
				return nativemysql.Tune(req.Settings)
			default:
				fmt.Fprintln(log, "检查本机端口", req.Port)
				if err := nativemysql.ChangePort(req.Port); err != nil {
					return err
				}
				if _, ok := appstore.NativePMAInstance(); ok {
					unlockPMA := lockAppOp(appstore.NativePMAKey)
					defer unlockPMA()
					if err := nativepma.ConfigureDatabases(managedPMADatabases()); err != nil {
						fmt.Fprintln(log, "端口已更新。phpMyAdmin 连接配置暂未同步，需从数据库页重新打开。", err)
					}
				}
				fmt.Fprintln(log, "MySQL 本机连接端口已更新", req.Port)
				return nil
			}
		})
		if err != nil {
			Fail(w, http.StatusConflict, err.Error())
			return
		}
		OK(w, map[string]string{"task_id": task.ID})
	default:
		Fail(w, http.StatusBadRequest, "原生 MySQL 不支持该运行时操作")
	}
}

func mysqlRuntimeResponse(w http.ResponseWriter, data any, err error) {
	if err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	OK(w, data)
}
