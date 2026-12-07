package server

import (
	"net/http"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"kunpanel/internal/logsx"
	"kunpanel/internal/util"
	"kunpanel/internal/websites"
)

func (s *Server) handleLogCleanup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		logsx.CleanupOptions
		IDs []string `json:"ids"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	if err := readJSON(r, &req); err != nil {
		Fail(w, http.StatusBadRequest, "日志清理参数无效")
		return
	}
	scan := r.URL.Path == "/api/v1/system/log-cleanup/scan"
	if !scan && len(req.IDs) == 0 {
		Fail(w, http.StatusBadRequest, "请选择要清理的日志")
		return
	}
	mode := websites.DetectNginx()
	hostNginx := mode.Mode == "host" && mode.Target == "nginx"
	dockerLogs := cleanupDockerLogs()
	w.Header().Set("Cache-Control", "no-store")
	if scan {
		items, err := logsx.ScanCleanup(req.CleanupOptions, hostNginx, dockerLogs)
		if err != nil {
			Fail(w, http.StatusBadRequest, err.Error())
			return
		}
		OK(w, items)
		return
	}
	result, err := logsx.ApplyCleanup(req.CleanupOptions, hostNginx, dockerLogs, req.IDs)
	if err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	OK(w, result)
}

var fullContainerID = regexp.MustCompile(`^[0-9a-f]{64}$`)

func cleanupDockerLogs() []string {
	if runtime.GOOS != "linux" {
		return nil
	}
	out, err := util.RunWithTimeout(8*time.Second, "docker", "ps", "-aq", "--no-trunc")
	if err != nil || strings.TrimSpace(out) == "" {
		return nil
	}
	ids := strings.Fields(out)
	for _, id := range ids {
		if !fullContainerID.MatchString(id) {
			return nil
		}
	}
	args := append([]string{"inspect", "--type", "container", "--format", "{{.Id}} {{.HostConfig.LogConfig.Type}} {{.LogPath}}"}, ids...)
	out, _ = util.RunWithTimeout(12*time.Second, "docker", args...)
	var logs []string
	for line := range strings.SplitSeq(out, "\n") {
		id, rest, _ := strings.Cut(line, " ")
		driver, file, _ := strings.Cut(rest, " ")
		file = strings.TrimSpace(file)
		if driver == "json-file" && fullContainerID.MatchString(id) && filepath.IsAbs(file) &&
			filepath.Base(file) == id+"-json.log" && filepath.Base(filepath.Dir(file)) == id {
			logs = append(logs, filepath.Clean(file))
		}
	}
	return logs
}
