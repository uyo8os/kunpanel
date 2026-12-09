package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"kunpanel/internal/authx"
	"kunpanel/internal/config"
)

func TestPanelPMAAccessIsScopedAndRevokedOnLogout(t *testing.T) {
	t.Setenv("KP_DATA_DIR", t.TempDir())
	cfg := &config.Config{Username: "admin", JWTSecret: "testing-secret"}
	previous := config.M
	config.M = &config.Manager{Cfg: cfg}
	t.Cleanup(func() { config.M = previous })

	s := &Server{mux: http.NewServeMux()}
	s.registerAPI()
	token := authx.NewToken(cfg.JWTSecret, cfg.Username, time.Minute)
	req := httptest.NewRequest(http.MethodPost, "https://panel.example.test/api/v1/apps/instances/phpmyadmin-native/runtime/access", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	launch := httptest.NewRecorder()
	address, err := s.openPanelPMA(launch, req, "mysql-native", "demo", 2)
	if err != nil {
		t.Fatal(err)
	}
	page, err := url.Parse(address)
	if err != nil || page.Query().Get("server") != "2" || page.Query().Get("db") != "demo" || page.Query().Get("route") != "/database/structure" {
		t.Fatalf("invalid launch URL %q", address)
	}
	cookies := launch.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode ||
		!strings.HasPrefix(page.Path, cookies[0].Path) || strings.Contains(address, cookies[0].Value) || strings.Contains(address, token) {
		t.Fatal("launch did not issue an isolated session cookie")
	}
	request := func(path string, cookie *http.Cookie, origin string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "https://panel.example.test"+path, nil)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		res := httptest.NewRecorder()
		s.mux.ServeHTTP(res, req)
		return res
	}
	if response := request(address, nil, ""); response.Code != http.StatusUnauthorized {
		t.Fatalf("cookie-less request returned %d", response.Code)
	}
	if response := request(address, cookies[0], "https://another.example.test"); response.Code != http.StatusForbidden {
		t.Fatalf("cross-origin request returned %d", response.Code)
	}
	if response := request(cookies[0].Path+"_login", cookies[0], ""); response.Code != http.StatusSeeOther || response.Header().Get("Location") != address {
		t.Fatalf("manual login did not return to the selected database: %d %q", response.Code, response.Header().Get("Location"))
	}
	logout := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	logout.Header.Set("Authorization", "Bearer "+token)
	s.mux.ServeHTTP(httptest.NewRecorder(), logout)
	if response := request(address, cookies[0], ""); response.Code != http.StatusUnauthorized {
		t.Fatalf("request after logout returned %d", response.Code)
	}
	if _, err := s.openPanelPMA(httptest.NewRecorder(), req, "mysql-native", "demo", 2); err == nil {
		t.Fatal("logged-out panel token reopened a phpMyAdmin session")
	}
}

type pmaTestTransport func(*http.Request) (*http.Response, error)

func (f pmaTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPanelPMAProxyForwardsRequestsWithinScope(t *testing.T) {
	grant := pmaPanelSession{id: "test", origin: "https://panel.example.test", account: "test-only-account"}
	proxy := grant.proxy()
	proxy.Transport = pmaTestTransport(func(req *http.Request) (*http.Response, error) {
		body, err := io.ReadAll(req.Body)
		if err != nil || string(body) != "sample=1" || req.URL.Path != "/index.php" || req.URL.Query().Get("route") != "/import" {
			t.Fatalf("unexpected request forwarded to phpMyAdmin: %s, %q, %v", req.URL, body, err)
		}
		if req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != "phpMyAdmin=demo" ||
			req.Header.Get("X-KunPanel-PMA-Account") != grant.account || req.Header.Get("X-KunPanel-PMA-Base") != grant.origin+grant.path() {
			t.Fatal("proxy did not isolate authentication headers and cookies")
		}
		return &http.Response{
			StatusCode: http.StatusSeeOther,
			Header:     http.Header{"Location": {"/index.php?route=/import"}, "Set-Cookie": {"phpMyAdmin=demo; Path=/; HttpOnly", "kp_pma_access=untrusted"}},
			Body:       io.NopCloser(strings.NewReader("")),
		}, nil
	})
	req := httptest.NewRequest(http.MethodPost, grant.origin+grant.path()+"index.php?route=/import", strings.NewReader("sample=1"))
	req.Header.Set("Authorization", "Bearer panel-token")
	req.Header.Set("Cookie", "kp_pma_access=panel-cookie; phpMyAdmin=demo; kp_entrance=gate-cookie")
	req.Header.Set("X-KunPanel-PMA-Account", "untrusted")
	res := httptest.NewRecorder()
	http.StripPrefix(strings.TrimSuffix(grant.path(), "/"), proxy).ServeHTTP(res, req)
	cookies := res.Result().Cookies()
	if res.Code != http.StatusSeeOther || res.Header().Get("Location") != grant.path()+"index.php?route=/import" ||
		len(cookies) != 1 || cookies[0].Path != grant.path() || !cookies[0].Secure || !cookies[0].HttpOnly {
		t.Fatalf("upstream response was not scoped to the panel session: %d %v", res.Code, res.Header())
	}
}
