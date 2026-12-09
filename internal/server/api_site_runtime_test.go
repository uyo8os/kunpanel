package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"kunpanel/internal/config"
	"kunpanel/internal/terminalx"
)

func TestSiteRuntimeRoutesRequireAuthentication(t *testing.T) {
	previous := config.M
	config.M = &config.Manager{Cfg: &config.Config{Username: "admin", JWTSecret: "test-only-secret"}}
	t.Cleanup(func() { config.M = previous })
	s := &Server{mux: http.NewServeMux()}
	s.registerAPI()
	const site = "/api/v1/websites/site_1"
	for _, route := range []struct{ method, path string }{
		{"POST", site + "/terminal/ticket"},
		{"GET", site + "/terminal?ticket=" + terminalx.IssueTicket("")},
		{"GET", site + "/terminal?ticket=" + terminalx.IssueTicket("site_2")},
		{"GET", "/api/v1/terminal?ticket=" + terminalx.IssueTicket("site_1")},
		{"GET", site + "/queues"},
		{"POST", site + "/queues"},
		{"PUT", site + "/queues/worker"},
		{"POST", site + "/queues/worker/start"},
		{"DELETE", site + "/queues/worker"},
		{"GET", site + "/queues/worker/logs"},
		{"GET", site + "/project"},
		{"POST", site + "/project/git"},
		{"POST", site + "/project/archive"},
		{"POST", site + "/files/upload"},
		{"POST", site + "/files/extract"},
	} {
		response := httptest.NewRecorder()
		s.mux.ServeHTTP(response, httptest.NewRequest(route.method, route.path, nil))
		if response.Code != http.StatusUnauthorized {
			t.Errorf("%s %s returned %d", route.method, route.path, response.Code)
		}
	}
}
