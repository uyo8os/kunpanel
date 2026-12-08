package server

import (
	"net/http"

	"kunpanel/internal/procmgr"
)

func (s *Server) handleGuards(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	available := procmgr.GuardAvailable()
	if !available {
		OK(w, map[string]any{"available": false, "processes": []procmgr.Guard{}})
		return
	}
	list, err := procmgr.Guards.List()
	if err != nil {
		Fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	OK(w, map[string]any{"available": true, "processes": list})
}

func (s *Server) handleGuardSave(w http.ResponseWriter, r *http.Request) {
	if !guardReady(w) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	var settings procmgr.GuardSettings
	if readJSON(r, &settings) != nil {
		Fail(w, http.StatusBadRequest, "守护进程参数无效")
		return
	}
	editing := r.Method == http.MethodPut
	if editing {
		settings.Name = r.PathValue("name")
	}
	warning, err := procmgr.Guards.Save(settings, editing)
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
	var err error
	if r.Method == http.MethodDelete {
		err = procmgr.Guards.Delete(name)
	} else {
		err = procmgr.Guards.Action(name, r.PathValue("action"))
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
	content, err := procmgr.Guards.Logs(r.PathValue("name"))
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
