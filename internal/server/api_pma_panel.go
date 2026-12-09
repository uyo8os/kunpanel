package server

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"kunpanel/internal/authx"
	"kunpanel/internal/config"
	"kunpanel/internal/dbmgr"
	"kunpanel/internal/nativepma"
	"kunpanel/internal/util"
)

const pmaPanelPrefix = "/phpmyadmin/"
const pmaPanelCookie = "kp_pma_access"

type pmaPanelSession struct {
	id, cookie, token, origin, query, account string
	lastSeen                                  time.Time
}

func (p pmaPanelSession) path() string { return pmaPanelPrefix + p.id + "/" }
func (p pmaPanelSession) secure() bool { return strings.HasPrefix(p.origin, "https://") }
func (p pmaPanelSession) index() string {
	if p.query != "" {
		return p.path() + "index.php?" + p.query
	}
	return p.path() + "index.php"
}

type pmaPanelSessions struct {
	mu       sync.Mutex
	sessions map[string]pmaPanelSession
	revoked  map[string]struct{}
}

func (p *pmaPanelSessions) revoke(token string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if token != "" {
		if p.revoked == nil {
			p.revoked = make(map[string]struct{})
		}
		p.revoked[token] = struct{}{}
	}
	for id, grant := range p.sessions {
		if token == "" || grant.token == token {
			delete(p.sessions, id)
		}
	}
}

func pmaPanelOrigin(r *http.Request) (string, error) {
	scheme := "http"
	if r.TLS != nil || os.Getenv("KP_TRUST_PROXY") == "1" && r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	if u, err := url.Parse(r.Header.Get("Origin")); err == nil && strings.EqualFold(u.Host, r.Host) && u.Scheme == "https" {
		scheme = "https"
	}
	u, err := url.Parse(scheme + "://" + r.Host)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("无效的面板访问地址")
	}
	return u.String(), nil
}

func (s *Server) openPanelPMA(w http.ResponseWriter, r *http.Request, key, database string, serverID int) (string, error) {
	origin, err := pmaPanelOrigin(r)
	if err != nil {
		return "", err
	}
	query := url.Values{}
	if serverID > 0 {
		query.Set("server", strconv.Itoa(serverID))
	}
	grant := pmaPanelSession{id: rand.Text(), cookie: rand.Text(), token: BearerToken(r), origin: origin, lastSeen: time.Now()}
	if database != "" && serverID > 0 {
		query.Set("db", database)
		query.Set("route", "/database/structure")
		if conn, err := dbmgr.GetConnection(key, database); err == nil && conn.User != "" && conn.Password != "" && !strings.EqualFold(conn.User, "root") {
			account, err := json.Marshal(struct {
				Server   int    `json:"server"`
				User     string `json:"user"`
				Password string `json:"password"`
			}{serverID, conn.User, conn.Password})
			if err != nil {
				return "", err
			}
			grant.account = base64.StdEncoding.EncodeToString(account)
		}
	}
	grant.query = query.Encode()
	cfg := config.M.Get()
	p := &s.pmaPanel
	p.mu.Lock()
	defer p.mu.Unlock()
	for token := range p.revoked {
		if !authx.VerifyToken(cfg.JWTSecret, token, cfg.Username) {
			delete(p.revoked, token)
		}
	}
	if _, revoked := p.revoked[grant.token]; revoked {
		return "", errors.New("面板会话已退出，请重新登录")
	}
	if p.sessions == nil {
		p.sessions = make(map[string]pmaPanelSession)
	}
	var oldest pmaPanelSession
	for id, entry := range p.sessions {
		if !authx.VerifyToken(cfg.JWTSecret, entry.token, cfg.Username) {
			delete(p.sessions, id)
		} else if oldest.id == "" || entry.lastSeen.Before(oldest.lastSeen) {
			oldest = entry
		}
	}
	if len(p.sessions) >= 128 {
		delete(p.sessions, oldest.id)
	}
	p.sessions[grant.id] = grant
	pmaPanelSetCookie(w, grant, pmaPanelCookie, grant.cookie)
	w.Header().Set("Cache-Control", "no-store")
	return grant.index(), nil
}

func pmaPanelSetCookie(w http.ResponseWriter, grant pmaPanelSession, name, value string) {
	ck := &http.Cookie{
		Name: name, Value: value, Path: grant.path(),
		HttpOnly: true, Secure: grant.secure(), SameSite: http.SameSiteStrictMode,
	}
	if value == "" {
		ck.MaxAge = -1
	}
	http.SetCookie(w, ck)
}

func pmaPanelUpstreamCookie(name string) bool {
	name = strings.TrimPrefix(name, "__Secure-")
	return strings.HasPrefix(name, "pma") || strings.HasPrefix(name, "phpMyAdmin")
}

func (s *Server) servePanelPMA(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	id := r.PathValue("pma")
	cookie, err := r.Cookie(pmaPanelCookie)
	if err != nil {
		http.Error(w, "请从坤面板重新打开 phpMyAdmin", http.StatusUnauthorized)
		return
	}
	cfg := config.M.Get()
	p := &s.pmaPanel
	p.mu.Lock()
	grant, ok := p.sessions[id]
	ok = ok && util.ConstantTimeEq(cookie.Value, grant.cookie) && authx.VerifyToken(cfg.JWTSecret, grant.token, cfg.Username)
	if ok {
		grant.lastSeen = time.Now()
		p.sessions[id] = grant
	}
	p.mu.Unlock()
	if !ok {
		http.Error(w, "phpMyAdmin 面板会话已失效，请从坤面板重新打开", http.StatusUnauthorized)
		return
	}
	origin, _ := url.Parse(grant.origin)
	if !strings.EqualFold(origin.Host, r.Host) || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != grant.origin) ||
		r.Header.Get("Sec-Fetch-Site") == "cross-site" {
		http.Error(w, "请从当前面板地址访问 phpMyAdmin", http.StatusForbidden)
		return
	}
	switch r.PathValue("path") {
	case "_login", "_logout":
		if r.Method != http.MethodGet {
			http.Error(w, "不支持的请求", http.StatusMethodNotAllowed)
			return
		}
		p.mu.Lock()
		if entry, exists := p.sessions[id]; exists {
			if r.PathValue("path") == "_logout" {
				delete(p.sessions, id)
			} else {
				entry.account = ""
				p.sessions[id] = entry
			}
		}
		p.mu.Unlock()
		for _, ck := range r.Cookies() {
			if pmaPanelUpstreamCookie(ck.Name) {
				pmaPanelSetCookie(w, grant, ck.Name, "")
			}
		}
		if r.PathValue("path") == "_logout" {
			pmaPanelSetCookie(w, grant, pmaPanelCookie, "")
			http.Redirect(w, r, "/#/databases", http.StatusSeeOther)
		} else {
			http.Redirect(w, r, grant.index(), http.StatusSeeOther)
		}
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		http.Error(w, "不支持的请求", http.StatusMethodNotAllowed)
		return
	}
	// phpMyAdmin emits its own page policy. The panel's inline script hashes
	// apply only to the panel pages.
	w.Header().Del("Content-Security-Policy")
	http.StripPrefix(strings.TrimSuffix(grant.path(), "/"), grant.proxy()).ServeHTTP(w, r)
}

func (p pmaPanelSession) proxy() *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		Transport: nativepma.PanelTransport,
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(&url.URL{Scheme: "http", Host: "phpmyadmin"})
			pr.Out.Host = pr.In.Host
			pr.Out.Header = make(http.Header)
			for _, name := range []string{"Accept", "Accept-Language", "Content-Type", "Origin", "Referer", "User-Agent", "X-Requested-With"} {
				for _, value := range pr.In.Header.Values(name) {
					pr.Out.Header.Add(name, value)
				}
			}
			for _, cookie := range pr.In.Cookies() {
				if pmaPanelUpstreamCookie(cookie.Name) {
					pr.Out.AddCookie(cookie)
				}
			}
			pr.Out.Header.Set("X-KunPanel-PMA-Base", p.origin+p.path())
			pr.Out.Header.Set("X-KunPanel-PMA-Prefix", strings.TrimSuffix(p.path(), "/"))
			if p.account != "" {
				pr.Out.Header.Set("X-KunPanel-PMA-Account", p.account)
			}
			if p.secure() {
				pr.Out.Header.Set("X-KunPanel-PMA-HTTPS", "on")
			}
		},
		ModifyResponse: func(resp *http.Response) error {
			resp.Header.Set("Cache-Control", "no-store")
			resp.Header.Set("Referrer-Policy", "same-origin")
			cookies := resp.Cookies()
			resp.Header.Del("Set-Cookie")
			for _, cookie := range cookies {
				if pmaPanelUpstreamCookie(cookie.Name) {
					cookie.Domain, cookie.Path = "", p.path()
					cookie.Secure, cookie.SameSite = p.secure(), http.SameSiteStrictMode
					resp.Header.Add("Set-Cookie", cookie.String())
				}
			}
			if location, err := url.Parse(resp.Header.Get("Location")); err == nil {
				switch {
				case location.Host == "phpmyadmin":
					location.Scheme, location.Host = "", ""
					fallthrough
				case location.Host == "" && strings.HasPrefix(location.Path, "/"):
					if !strings.HasPrefix(location.Path, p.path()) {
						location.Path, location.RawPath = p.path()+strings.TrimPrefix(location.Path, "/"), ""
					}
					resp.Header.Set("Location", location.String())
				}
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "phpMyAdmin 本机服务未就绪", http.StatusBadGateway)
		},
	}
}
