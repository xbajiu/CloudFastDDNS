package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	assets "github.com/xbajiu/CloudFastDDNS"
	"github.com/xbajiu/CloudFastDDNS/internal/config"
	"github.com/xbajiu/CloudFastDDNS/internal/engine"
)

var faviconSVG = []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="-24 -66 493 493"><style>path{fill:#18181b}@media(prefers-color-scheme:dark){path{fill:#f4f4f5}}</style><path d="M170.3 128.8 A57 57 0 1 1 160.6 80.8 L238 184 A115 115 0 0 0 301.6 226.4 L246 282 L246 359 L395.4 209.6 A115 115 0 1 0 235.7 49.2 L274.7 101.2 A57 57 0 1 1 284.4 149.2 L207 46 A115 115 0 1 0 209.3 180.8 Z"/></svg>`)

// NewHandler creates the HTTP router serving the embedded Web UI and REST API.
func NewHandler(eng *engine.Engine) http.Handler {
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

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" && r.URL.Path != "/index.html" {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet {
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(assets.IndexHTML)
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

	return mux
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
