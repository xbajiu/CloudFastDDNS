package auth

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestManagerLoginLockoutAndReset(t *testing.T) {
	dir := t.TempDir()
	m, err := NewManager(dir)
	if err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 17, 2, 0, 0, 0, time.UTC)
	m.nowFunc = func() time.Time { return now }

	st := m.Status()
	if !st.Enabled || st.Username != DefaultUsername || !st.IsDefault || st.SafePath != "" {
		t.Fatalf("unexpected initial status: %+v", st)
	}

	// Default credentials work
	tok, ttl, _, _, err := m.Login("192.168.1.50", "admin", "admin", true)
	if err != nil || tok == "" || ttl != RememberSessionTTL {
		t.Fatalf("expected default login success, got tok=%q err=%v", tok, err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	if m.IsAuthenticated(req) {
		t.Fatal("expected unauthenticated request without cookie")
	}
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: tok})
	if !m.IsAuthenticated(req) {
		t.Fatal("expected authenticated request with valid session cookie")
	}

	// 5 failed logins trigger IP lockout
	for i := 1; i <= MaxLoginFailures; i++ {
		_, _, rem, lockedFor, lErr := m.Login("10.0.0.8", "admin", "wrongpass", false)
		if i < MaxLoginFailures {
			if !errors.Is(lErr, ErrInvalidCredentials) || rem != MaxLoginFailures-i {
				t.Fatalf("attempt %d: expected ErrInvalidCredentials rem=%d, got err=%v rem=%d", i, MaxLoginFailures-i, lErr, rem)
			}
		} else {
			if !errors.Is(lErr, ErrIPLocked) || lockedFor != LockoutDuration {
				t.Fatalf("attempt %d: expected ErrIPLocked, got err=%v lockedFor=%v", i, lErr, lockedFor)
			}
		}
	}

	// Even right password is blocked while IP is locked
	if _, _, _, _, lErr := m.Login("10.0.0.8", "admin", "admin", false); !errors.Is(lErr, ErrIPLocked) {
		t.Fatalf("expected locked IP to reject right password, got %v", lErr)
	}

	// Other IPs are unaffected
	if _, _, _, _, lErr := m.Login("10.0.0.9", "admin", "admin", false); lErr != nil {
		t.Fatalf("other IP should still log in: %v", lErr)
	}

	// Update credentials + SafePath
	updStatus, newSess, entryTok, err := m.Update(UpdateInput{
		Enabled:         true,
		Username:        "bajiu",
		CurrentPassword: "admin",
		NewPassword:     "S3cret!99",
		SafePath:        "mycf88",
	})
	if err != nil {
		t.Fatalf("Update failed: %v", err)
	}
	if updStatus.IsDefault || updStatus.Username != "bajiu" || updStatus.SafePath != "/mycf88" {
		t.Fatalf("unexpected updated status: %+v", updStatus)
	}

	// Old session token must be invalidated after password rotation
	if m.IsAuthenticated(req) {
		t.Fatal("old session token should be invalidated after password change")
	}

	// SafePath gate check
	bareReq := httptest.NewRequest(http.MethodGet, "/login", nil)
	if m.AllowSafeGate(bareReq) {
		t.Fatal("bare /login without entry cookie should be blocked by SafePath gate")
	}
	entryReq := httptest.NewRequest(http.MethodGet, "/login", nil)
	entryReq.AddCookie(&http.Cookie{Name: EntryCookieName, Value: entryTok})
	if !m.AllowSafeGate(entryReq) {
		t.Fatal("request with valid entry cookie should pass SafePath gate")
	}
	authedReq := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	authedReq.AddCookie(&http.Cookie{Name: SessionCookieName, Value: newSess})
	if !m.IsAuthenticated(authedReq) || !m.AllowSafeGate(authedReq) {
		t.Fatal("new session token should authenticate and pass gate")
	}

	// Internal loopback token bypasses web login ONLY from loopback IP
	ipcReq := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	ipcReq.RemoteAddr = "127.0.0.1:54321"
	ipcReq.Header.Set(InternalTokenHeader, m.InternalToken())
	if !m.IsAuthenticated(ipcReq) || !m.AllowSafeGate(ipcReq) {
		t.Fatal("valid loopback internal token should be authorized")
	}
	lanSpoof := httptest.NewRequest(http.MethodGet, "/api/status", nil)
	lanSpoof.RemoteAddr = "192.168.1.20:54321"
	lanSpoof.Header.Set(InternalTokenHeader, m.InternalToken())
	if m.IsAuthenticated(lanSpoof) {
		t.Fatal("non-loopback request must never use internal token")
	}

	// Live hot-reload via ResetToDefault (simulating CLI -reset-auth)
	time.Sleep(15 * time.Millisecond)
	if err := ResetToDefault(dir); err != nil {
		t.Fatalf("ResetToDefault failed: %v", err)
	}
	afterReset := m.Status()
	if !afterReset.IsDefault || afterReset.Username != "admin" || afterReset.SafePath != "" {
		t.Fatalf("expected live hot-reload after ResetToDefault, got %+v", afterReset)
	}
	if _, _, _, _, err := m.Login("10.0.0.8", "admin", "admin", false); err != nil {
		t.Fatalf("expected lockout cleared and default admin/admin restored after ResetToDefault: %v", err)
	}
}
