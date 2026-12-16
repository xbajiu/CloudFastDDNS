package web

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	assets "github.com/xbajiu/CloudFastDDNS"
	"github.com/xbajiu/CloudFastDDNS/internal/auth"
	"github.com/xbajiu/CloudFastDDNS/internal/config"
	"github.com/xbajiu/CloudFastDDNS/internal/engine"
)

var faviconSVG = []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="-24 -66 493 493"><style>path{fill:#18181b}@media(prefers-color-scheme:dark){path{fill:#f4f4f5}}</style><path d="M170.3 128.8 A57 57 0 1 1 160.6 80.8 L238 184 A115 115 0 0 0 301.6 226.4 L246 282 L246 359 L395.4 209.6 A115 115 0 1 0 235.7 49.2 L274.7 101.2 A57 57 0 1 1 284.4 149.2 L207 46 A115 115 0 1 0 209.3 180.8 Z"/></svg>`)

// NewHandler creates the HTTP router serving the embedded Web UI, Login page, and REST API.
func NewHandler(eng *engine.Engine) http.Handler {
	authMgr, _ := auth.NewManager(eng.DataDir())
	return NewHandlerWithAuth(eng, authMgr)
}

// NewHandlerWithAuth creates the HTTP router using an explicit auth.Manager instance.
func NewHandlerWithAuth(eng *engine.Engine, authMgr *auth.Manager) http.Handler {
	mux := http.NewServeMux()

	serveFavicon := func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(faviconSVG)
		}
	}

	mux.HandleFunc("/favicon.svg", serveFavicon)
	mux.HandleFunc("/favicon.ico", serveFavicon)

	mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		if authMgr == nil || authMgr.IsAuthenticated(r) {
			http.Redirect(w, r, "/", http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(assets.LoginHTML)
		}
	})

	mux.HandleFunc("/api/auth/login", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		if authMgr == nil {
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})
			return
		}
		var req struct {
			Username string `json:"username"`
			Password string `json:"password"`
			Remember bool   `json:"remember"`
		}
		if err := readJSONStruct(r, &req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"ok":      false,
				"message": "无效的登录请求参数",
			})
			return
		}

		tok, ttl, rem, lockedFor, err := authMgr.Login(auth.ClientIP(r), req.Username, req.Password, req.Remember)
		if err != nil {
			if errors.Is(err, auth.ErrIPLocked) {
				writeJSON(w, http.StatusTooManyRequests, map[string]any{
					"ok":      false,
					"locked":  true,
					"message": fmt.Sprintf("连续登录失败过多，当前 IP 已锁定，请 %s 后重试（或执行 cloudfastddns -reset-auth 重置）", formatLockDuration(lockedFor)),
				})
				return
			}
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"ok":                 false,
				"remaining_attempts": rem,
				"message":            fmt.Sprintf("账号或密码错误（剩余 %d 次尝试机会）", rem),
			})
			return
		}

		setCookie(w, r, auth.SessionCookieName, tok, int(ttl.Seconds()))
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"message": "登录成功",
		})
	})

	mux.HandleFunc("/api/auth/logout", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		setCookie(w, r, auth.SessionCookieName, "", -1)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"message": "已退出登录",
		})
	})

	mux.HandleFunc("/api/auth/status", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		if authMgr == nil {
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":   true,
				"data": auth.PublicStatus{Enabled: false, Username: "admin"},
			})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":   true,
			"data": authMgr.Status(),
		})
	})

	mux.HandleFunc("/api/auth/update", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		if authMgr == nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "message": "鉴权模块未初始化"})
			return
		}
		var in auth.UpdateInput
		if err := readJSONStruct(r, &in); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"ok":      false,
				"message": "无效的 JSON 请求体",
			})
			return
		}

		st, newSess, entryTok, err := authMgr.Update(in)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"ok":      false,
				"message": err.Error(),
			})
			return
		}

		if newSess != "" {
			setCookie(w, r, auth.SessionCookieName, newSess, int(auth.RememberSessionTTL.Seconds()))
		} else {
			setCookie(w, r, auth.SessionCookieName, "", -1)
		}
		if entryTok != "" {
			setCookie(w, r, auth.EntryCookieName, entryTok, int(auth.EntryCookieTTL.Seconds()))
		} else {
			setCookie(w, r, auth.EntryCookieName, "", -1)
		}

		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"message": "面板安全设置已保存并立即生效",
			"data":    st,
		})
	})

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" && r.URL.Path != "/index.html" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_, _ = w.Write(assets.IndexHTML)
		}
	})

	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":   true,
			"data": eng.GetStatus(),
		})
	})

	mux.HandleFunc("/api/config", func(w http.ResponseWriter, r *http.Request) {
		cfgPath := config.ConfigPath(eng.DataDir())
		switch r.Method {
		case http.MethodGet:
			cfg, err := config.Load(cfgPath)
			if err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{
					"ok":      false,
					"message": fmt.Sprintf("读取配置失败: %v", err),
				})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":   true,
				"data": cfg,
			})
		case http.MethodPost:
			rawMap, err := readJSONObject(r)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{
					"ok":      false,
					"message": "无效的 JSON 请求体",
				})
				return
			}
			cfg, _ := config.Load(cfgPath)
			config.ApplyMap(&cfg, rawMap)
			saved, saveErr := config.Save(cfgPath, cfg)
			if saveErr != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{
					"ok":      false,
					"message": fmt.Sprintf("保存配置失败: %v", saveErr),
				})
				return
			}
			if schedErr := eng.UpdateSchedule(saved); schedErr != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{
					"ok":      false,
					"message": fmt.Sprintf("更新定时任务失败: %v", schedErr),
				})
				return
			}
			fmt.Printf("[CloudFastDDNS] 配置已更新并保存至 %s\n", cfgPath)
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":      true,
				"message": "配置已保存至 " + cfgPath,
				"data":    saved,
			})
		default:
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		}
	})

	mux.HandleFunc("/api/logs", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok": true,
			"data": map[string]any{
				"lines":  eng.GetLogs(),
				"status": eng.GetStatus(),
			},
		})
	})

	mux.HandleFunc("/api/logs/clear", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		eng.ClearLogs()
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      true,
			"message": "日志已清空",
		})
	})

	mux.HandleFunc("/api/results", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":   true,
			"data": eng.GetResults(),
		})
	})

	mux.HandleFunc("/api/start", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		trigger := "Web端手动启动"
		if r.URL.Query().Get("trigger") == "cron" {
			trigger = "定时任务触发"
		}
		ok, msg := eng.Start(trigger)
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      ok,
			"message": msg,
			"data":    eng.GetStatus(),
		})
	})

	mux.HandleFunc("/api/stop", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		ok, msg := eng.Stop()
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":      ok,
			"message": msg,
			"data":    eng.GetStatus(),
		})
	})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if authMgr == nil {
			mux.ServeHTTP(w, r)
			return
		}

		// 1. Check SafePath entry URL hit
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			if matched, entryTok := authMgr.MatchSafeEntry(r.URL.Path); matched {
				setCookie(w, r, auth.EntryCookieName, entryTok, int(auth.EntryCookieTTL.Seconds()))
				target := "/login"
				if authMgr.IsAuthenticated(r) {
					target = "/"
				}
				http.Redirect(w, r, target, http.StatusFound)
				return
			}
		}

		// 2. Enforce SafePath stealth gate (returns plain 404 when SafePath is configured and unlocked cookie is absent)
		if !authMgr.AllowSafeGate(r) {
			http.NotFound(w, r)
			return
		}

		// 3. Public endpoints once past SafePath gate
		switch r.URL.Path {
		case "/login", "/api/auth/login", "/api/auth/logout", "/favicon.svg", "/favicon.ico":
			mux.ServeHTTP(w, r)
			return
		}

		// 4. Require authentication for main console and all /api/* routes
		if !authMgr.IsAuthenticated(r) {
			if strings.HasPrefix(r.URL.Path, "/api/") {
				writeJSON(w, http.StatusUnauthorized, map[string]any{
					"ok":           false,
					"unauthorized": true,
					"message":      "未登录或会话已过期，请重新登录",
				})
				return
			}
			if r.URL.Path == "/" || r.URL.Path == "/index.html" {
				http.Redirect(w, r, "/login", http.StatusFound)
				return
			}
			http.NotFound(w, r)
			return
		}

		mux.ServeHTTP(w, r)
	})
}

func isHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}

func setCookie(w http.ResponseWriter, r *http.Request, name, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   isHTTPS(r),
		SameSite: http.SameSiteLaxMode,
	})
}

func formatLockDuration(d time.Duration) string {
	secs := int(d.Round(time.Second).Seconds())
	if secs < 1 {
		secs = 1
	}
	mins := secs / 60
	rem := secs % 60
	if mins > 0 && rem > 0 {
		return fmt.Sprintf("%d 分 %d 秒", mins, rem)
	}
	if mins > 0 {
		return fmt.Sprintf("%d 分钟", mins)
	}
	return fmt.Sprintf("%d 秒", rem)
}

func readJSONStruct(r *http.Request, out any) error {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return err
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return fmt.Errorf("empty body")
	}
	return json.Unmarshal(trimmed, out)
}

func readJSONObject(r *http.Request) (map[string]any, error) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return map[string]any{}, nil
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return nil, err
	}
	if m == nil {
		m = map[string]any{}
	}
	return m, nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	raw, err := json.Marshal(payload)
	if err != nil {
		http.Error(w, `{"ok":false,"message":"internal error"}`, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(raw)
}
