package server

import (
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"kunpanel/internal/procmgr"
	"kunpanel/internal/websites"
)

func (s *Server) handleGuards(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	available := procmgr.GuardAvailable()
	if !available {
		OK(w, map[string]any{"available": false, "processes": []procmgr.Guard{}})
		return
	}
	var runtime *websites.SiteRuntime
	var runtimeError string
	id := r.PathValue("id")
	if id != "" {
		site, ok := siteFromRequest(w, r)
		if !ok {
			return
		}
		data, err := websites.NativeSiteRuntime(site)
		if err != nil {
			runtimeError = err.Error()
		} else {
			runtime = &data
		}
	}
	list, err := procmgr.Guards.ListForSite(id)
	if err != nil {
		Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	OK(w, map[string]any{"available": true, "processes": list, "max_processes": procmgr.MaxGuardProcesses, "runtime": runtime, "runtime_error": runtimeError})
}

func (s *Server) handleGuardUsers(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !guardReady(w) {
		return
	}
	users, err := procmgr.LocalUsers()
	if err != nil {
		Fail(w, http.StatusInternalServerError, "无法读取系统用户列表")
		return
	}
	if r.URL.Query().Get("details") != "1" {
		OK(w, users)
		return
	}
	ready, err := procmgr.SupervisorAccountReady()
	reply := struct {
		Users       []string `json:"users"`
		DefaultUser string   `json:"default_user"`
		Warning     string   `json:"warning,omitempty"`
	}{Users: users}
	if ready && err == nil && slices.Contains(users, procmgr.SupervisorUser) {
		reply.DefaultUser = procmgr.SupervisorUser
	} else {
		reply.Users = slices.DeleteFunc(users, func(name string) bool { return name == procmgr.SupervisorUser })
		reply.Warning = "进程守护专用账号 kunpanel-supervisor 不可用，请选择其他运行用户。"
		if err != nil {
			reply.Warning = "进程守护专用账号 kunpanel-supervisor 校验失败，请选择其他运行用户或检查面板服务日志。"
		}
	}
	OK(w, reply)
}

func (s *Server) handleGuardSave(w http.ResponseWriter, r *http.Request) {
	if !guardReady(w) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	var req struct {
		procmgr.GuardSettings
		ProcessCount *int `json:"process_count"`
	}
	if readJSON(r, &req) != nil {
		Fail(w, http.StatusBadRequest, "守护进程参数无效")
		return
	}
	settings := req.GuardSettings
	// Site binding and labels come from the server, never from form fields.
	settings.SiteID, settings.PHPBinDir, settings.Label = "", "", ""
	if req.ProcessCount != nil {
		if *req.ProcessCount < 1 || *req.ProcessCount > procmgr.MaxGuardProcesses {
			Fail(w, http.StatusBadRequest, "进程数量超出允许范围")
			return
		}
		settings.ProcessCount = *req.ProcessCount
	}
	editing := r.Method == http.MethodPut
	if editing {
		settings.Name = r.PathValue("name")
	}
	var warning string
	var err error
	if id := r.PathValue("id"); id != "" {
		if _, ok := safeID(id); !ok {
			Fail(w, http.StatusBadRequest, "非法站点 ID")
			return
		}
		settings.SiteID = id
		if !editing {
			settings.Label = strings.TrimSpace(settings.Name)
			settings.Name, err = procmgr.SiteGuardName(id, settings.Label)
			if err != nil {
				Fail(w, http.StatusBadRequest, err.Error())
				return
			}
		}
		err = websites.WithSiteRuntime(id, func(runtime websites.SiteRuntime) error {
			settings.User, settings.Directory = runtime.User, runtime.Directory
			settings.PHPBinDir = filepath.Dir(runtime.PHP)
			warning, err = procmgr.Guards.Save(settings, editing)
			return err
		})
	} else {
		warning, err = procmgr.Guards.Save(settings, editing)
	}
	if err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	OK(w, map[string]string{"warning": warning})
}

func (s *Server) handleGuardAction(w http.ResponseWriter, r *http.Request) {
	if !guardReady(w) {
		return
	}
	name := r.PathValue("name")
	var site []string
	if id := r.PathValue("id"); id != "" {
		site = []string{id}
	}
	var err error
	if r.Method == http.MethodDelete {
		err = procmgr.Guards.Delete(name, site...)
	} else {
		err = procmgr.Guards.Action(name, r.PathValue("action"), site...)
	}
	if err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	OK(w, nil)
}

func (s *Server) handleGuardLogs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !guardReady(w) {
		return
	}
	var instance int
	if raw := r.URL.Query().Get("instance"); raw != "" {
		var err error
		instance, err = strconv.Atoi(raw)
		if err != nil || instance < 1 {
			Fail(w, http.StatusBadRequest, "进程编号无效")
			return
		}
	}
	var site []string
	if id := r.PathValue("id"); id != "" {
		site = []string{id}
	}
	content, err := procmgr.Guards.Logs(r.PathValue("name"), instance, site...)
	if err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	OK(w, map[string]string{"content": content})
}

func guardReady(w http.ResponseWriter) bool {
	if procmgr.GuardAvailable() {
		return true
	}
	Fail(w, http.StatusServiceUnavailable, "进程守护需要以 root 运行的 Linux systemd")
	return false
}
