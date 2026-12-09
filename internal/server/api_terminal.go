package server

import (
	"net/http"
	"os/user"

	"kunpanel/internal/authx"
	"kunpanel/internal/config"
	"kunpanel/internal/terminalx"
	"kunpanel/internal/websites"
)

// handleTerminal WebSocket 终端:一次性票据或访问令牌鉴权
func (s *Server) handleTerminal(w http.ResponseWriter, r *http.Request) {
	if tk := r.URL.Query().Get("ticket"); tk != "" && terminalx.ConsumeTicket(tk, "") {
		terminalx.Handle(w, r)
		return
	}
	cfg := config.M.Get()
	if authx.VerifyToken(cfg.JWTSecret, BearerToken(r), cfg.Username) {
		terminalx.Handle(w, r)
		return
	}
	http.Error(w, "unauthorized", http.StatusUnauthorized)
}

// handleTerminalTicket 签发一次性终端连接票据(需已登录)
func (s *Server) handleTerminalTicket(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	directory, err := terminalx.StartDirectory(r.URL.Query().Get("path"))
	if err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	ticket := terminalx.IssueTicket("")
	if ticket == "" {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	reply := map[string]string{"ticket": ticket, "directory": directory}
	if account, err := user.Current(); err == nil {
		reply["user"] = account.Username
	}
	OK(w, reply)
}

func (s *Server) handleSiteTerminalTicket(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !terminalx.SiteTerminalAvailable() {
		Fail(w, http.StatusServiceUnavailable, "站点终端需要以 root 运行的 Linux 面板服务")
		return
	}
	site, ok := siteFromRequest(w, r)
	if !ok {
		return
	}
	runtime, err := websites.NativeSiteRuntime(site)
	if err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	ticket := terminalx.IssueTicket(site.ID)
	if ticket == "" {
		Fail(w, http.StatusInternalServerError, "无法签发终端票据")
		return
	}
	OK(w, map[string]any{"ticket": ticket, "alias": site.Alias, "runtime": runtime})
}

func (s *Server) handleSiteTerminal(w http.ResponseWriter, r *http.Request) {
	id, ok := safeID(r.PathValue("id"))
	if !ok || !terminalx.ConsumeTicket(r.URL.Query().Get("ticket"), id) {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	site, ok := siteFromRequest(w, r)
	if !ok {
		return
	}
	runtime, err := websites.NativeSiteRuntime(site)
	if err != nil {
		Fail(w, http.StatusBadRequest, err.Error())
		return
	}
	terminalx.HandleSite(w, r, site.ID, runtime.Directory, runtime.User, runtime.PHP)
}
