package web

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/xbajiu/CloudFastDDNS/internal/config"
	"github.com/xbajiu/CloudFastDDNS/internal/engine"
)

func TestWebEndpoints(t *testing.T) {
	dir := t.TempDir()
	if err := config.EnsureFiles(dir); err != nil {
		t.Fatal(err)
	}
	eng := engine.NewEngine(context.Background(), dir, "test")
	h := NewHandler(eng)

	// GET /
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "CloudFastDDNS") || !strings.Contains(rec.Body.String(), `rel="icon"`) {
		t.Fatalf("GET / failed: code=%d", rec.Code)
	}

	// GET /favicon.svg & /favicon.ico
	for _, ep := range []string{"/favicon.svg", "/favicon.ico"} {
		rec = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodGet, ep, nil)
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "image/svg+xml") || !strings.Contains(rec.Body.String(), "M170.3 128.8") {
			t.Fatalf("GET %s failed: code=%d ct=%s", ep, rec.Code, rec.Header().Get("Content-Type"))
		}
	}

	// GET /api/status
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/status", nil)
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("GET /api/status failed: %d %s", rec.Code, rec.Body.String())
	}

	// POST /api/config
	body := `{"x_email":"u@test.com","api_key":"k123","hostname":["cdn.test.com"],"IP_TO_HOSTS":"true"}`
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/config", bytes.NewBufferString(body))
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/config failed: %d %s", rec.Code, rec.Body.String())
	}

	// GET /api/config
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodGet, "/api/config", nil)
	h.ServeHTTP(rec, req)
	var cfgResp struct {
		OK   bool          `json:"ok"`
		Data config.Config `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &cfgResp); err != nil {
		t.Fatal(err)
	}
	if !cfgResp.OK || cfgResp.Data.XEmail != "u@test.com" || cfgResp.Data.IP_TO_HOSTS != "true" {
		t.Fatalf("unexpected GET /api/config: %+v", cfgResp)
	}

	// GET /api/logs & /api/results
	for _, ep := range []string{"/api/logs", "/api/results"} {
		rec = httptest.NewRecorder()
		req = httptest.NewRequest(http.MethodGet, ep, nil)
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s failed: %d", ep, rec.Code)
		}
	}
}
