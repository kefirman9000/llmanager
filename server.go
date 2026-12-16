package main

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"io/fs"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func (a *App) routes(ui fs.FS) http.Handler {
	mux := http.NewServeMux()
	static := http.FileServer(http.FS(ui))

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/" || r.URL.Path == "/index.html" {
			b, err := fs.ReadFile(ui, "index.html")
			if err != nil {
				http.Error(w, "missing UI", 500)
				return
			}
			// The page gets the session token; other websites can't read it.
			b = bytes.Replace(b, []byte("__AICM_TOKEN__"), []byte(a.token), 1)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Frame-Options", "DENY")
			w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: http://127.0.0.1:*; media-src 'self' blob:; frame-src http://127.0.0.1:* http://localhost:*; frame-ancestors 'none'")
			_, _ = w.Write(b)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		static.ServeHTTP(w, r)
	})

	api := func(path string, h func(w http.ResponseWriter, r *http.Request)) {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			if !a.authorized(r) {
				// A window left over from before a restart (e.g. an update) has the old key.
				// Tell it so: it reloads itself and gets the new version.
				// (Only windows that then reconnect count as "a window is open": an older
				// page can't reload itself, so after an update a fresh window is opened.)
				if r.Header.Get("X-AICM-Token") != "" && sameHost(r, a.port) {
					w.Header().Set("X-AICM-Reload", "1")
				}
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			a.pagePing.Store(time.Now().UnixNano())
			h(w, r)
		})
	}

	api("/api/status", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, a.status()) })
	api("/api/jobs", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, a.jobs.list()) })
	api("/api/logs", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, a.jobs.logsCopy()) })
	api("/api/ping", func(w http.ResponseWriter, r *http.Request) {
		a.lastPing.Store(time.Now().UnixNano())
		writeJSON(w, map[string]bool{"ok": true})
	})
	api("/api/show", func(w http.ResponseWriter, r *http.Request) {
		go a.showWindow()
		writeJSON(w, map[string]bool{"ok": true})
	})
	api("/api/chat/stream", a.handleChatStream)
	api("/api/voice/speak", a.handleVoiceSpeak)
	api("/api/voice/listen", a.handleVoiceListen)
	api("/api/voice/win-wav", a.handleWinWAV)
	api("/api/sfx/save", a.handleSfxSave)
	api("/api/voice/convert", a.handleVoiceConvert)
	api("/api/sfx/hotkeys/wait", a.handleHotkeyWait)
	api("/api/upload", a.handleUpload)
	api("/api/action", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			http.Error(w, "POST only", 405)
			return
		}
		var req map[string]any
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<20)).Decode(&req); err != nil {
			http.Error(w, "bad request", 400)
			return
		}
		res, err := a.action(req)
		if err != nil {
			w.WriteHeader(400)
			writeJSON(w, map[string]string{"error": err.Error()})
			return
		}
		if res == nil {
			res = map[string]bool{"ok": true}
		}
		writeJSON(w, res)
	})
	return mux
}

func sameHost(r *http.Request, port int) bool {
	host, p, err := net.SplitHostPort(r.Host)
	return err == nil && (host == "127.0.0.1" || host == "localhost") && p == strconv.Itoa(port)
}

// authorized blocks other websites (CSRF) and DNS-rebinding tricks.
func (a *App) authorized(r *http.Request) bool {
	host, port, err := net.SplitHostPort(r.Host)
	if err != nil || (host != "127.0.0.1" && host != "localhost") || port != strconv.Itoa(a.port) {
		return false
	}
	if o := r.Header.Get("Origin"); o != "" && !strings.HasPrefix(o, "http://127.0.0.1:"+port) && !strings.HasPrefix(o, "http://localhost:"+port) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(r.Header.Get("X-AICM-Token")), []byte(a.token)) == 1
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(v)
}
