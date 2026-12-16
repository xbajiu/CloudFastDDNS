package web

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xbajiu/CloudFastDDNS/internal/auth"
	"github.com/xbajiu/CloudFastDDNS/internal/config"
	"github.com/xbajiu/CloudFastDDNS/internal/engine"
)

func TestWebEndpointsAndAuthIsolation(t *testing.T) {
	dir := t.TempDir()
	if err := config.EnsureFiles(dir); err != nil {
		t.Fatal(err)
	}
	eng := engine.NewEngine(context.Background(), dir, "test")
	authMgr, err := auth.NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}
	h := NewHandlerWithAuth(eng, authMgr)

	// 1. Unauthenticated GET / redirects to /login (never leaks index.html)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/login" {
		t.Fatalf("expected unauthenticated GET / -> 302 /login, got code=%d loc=%q", rec.Code, rec.Header().Get("Location"))
	}

	// 2. Unauthenticated GET /login serves separated LoginHTML
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/login", nil)
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "loginForm") || strings.Contains(rec.Body.String(), "cfg_api_key") {
		t.Fatalf("GET /login unexpected response: code=%d", rec.Code)
	}

	// 3. Unauthenticated API calls return 401
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/config", nil)
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected unauthenticated /api/config -> 401, got %d", rec.Code)
	}

	// 4. Loopback internal token works for OpenWrt LuCI helper without web cookie
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/status", nil)
	req.RemoteAddr = "127.0.0.1:45678"
	req.Header.Set(auth.InternalTokenHeader, authMgr.InternalToken())
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("loopback internal token /api/status failed: %d %s", rec.Code, rec.Body.String())
	}

	// 5. Login with default admin/admin
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewBufferString(`{"username":"admin","password":"admin","remember":true}`))
	req.RemoteAddr = "192.168.1.10:12345"
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/auth/login failed: %d %s", rec.Code, rec.Body.String())
	}
	var sessCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.SessionCookieName {
			sessCookie = c
		}
	}
	if sessCookie == nil || sessCookie.Value == "" {
		t.Fatal("expected cfd_session cookie on login")
	}

	// 6. Authenticated GET / serves full dashboard index.html
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(sessCookie)
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "CloudFastDDNS") || !strings.Contains(rec.Body.String(), `rel="icon"`) {
		t.Fatalf("authenticated GET / failed: code=%d", rec.Code)
	}

	// 7. GET /favicon.svg & /favicon.ico
	for _, ep := range []string{"/favicon.svg", "/favicon.ico"} {
		rec = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodGet, ep, nil)
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "image/svg+xml") || !strings.Contains(rec.Body.String(), "M170.3 128.8") {
			t.Fatalf("GET %s failed: code=%d ct=%s", ep, rec.Code, rec.Header().Get("Content-Type"))
		}
	}

	// 8. POST & GET /api/config including SMART_SWITCH fields
	body := `{"x_email":"u@test.com","api_key":"k123","hostname":["cdn.test.com"],"IP_TO_HOSTS":"true","SMART_SWITCH":"recheck","SWITCH_THRESHOLD":"25","KEEP_SPEED_MIN":"15"}`
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/config", bytes.NewBufferString(body))
	req.AddCookie(sessCookie)
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/config failed: %d %s", rec.Code, rec.Body.String())
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/config", nil)
	req.AddCookie(sessCookie)
	h.ServeHTTP(rec, req)
	var cfgResp struct {
		OK   bool          `json:"ok"`
		Data config.Config `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &cfgResp); err != nil {
		t.Fatal(err)
	}
	if !cfgResp.OK || cfgResp.Data.XEmail != "u@test.com" || cfgResp.Data.SMART_SWITCH != "recheck" || cfgResp.Data.SWITCH_THRESHOLD != "25" || cfgResp.Data.KEEP_SPEED_MIN != "15" {
		t.Fatalf("unexpected GET /api/config: %+v", cfgResp)
	}

	// 9. GET /api/logs & /api/results
	for _, ep := range []string{"/api/logs", "/api/results", "/api/auth/status"} {
		rec = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodGet, ep, nil)
		req.AddCookie(sessCookie)
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s failed: %d", ep, rec.Code)
		}
	}

	// 10. Enable SafePath via /api/auth/update and verify stealth 404 gate
	updBody := `{"enabled":true,"username":"admin","current_password":"admin","new_password":"","safe_path":"/mygate"}`
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/auth/update", bytes.NewBufferString(updBody))
	req.AddCookie(sessCookie)
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/auth/update failed: %d %s", rec.Code, rec.Body.String())
	}

	// Unauthenticated visitor without entry cookie hits 404 on / and /login
	for _, p := range []string{"/", "/login"} {
		rec = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodGet, p, nil)
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("expected SafePath stealth 404 on %s, got %d", p, rec.Code)
		}
	}

	// Visiting /mygate sets cfd_entry cookie and redirects to /login
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/mygate", nil)
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/login" {
		t.Fatalf("expected GET /mygate -> 302 /login, got %d %q", rec.Code, rec.Header().Get("Location"))
	}
	var entryCookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == auth.EntryCookieName {
			entryCookie = c
		}
	}
	if entryCookie == nil {
		t.Fatal("expected cfd_entry cookie from /mygate")
	}

	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/login", nil)
	req.AddCookie(entryCookie)
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected /login 200 with valid cfd_entry cookie, got %d", rec.Code)
	}
}
