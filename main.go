// Local AI Coding Manager
//
// A desktop app that sets up and runs a local AI coding assistant
// (OpenCode on top of Ollama) without the user needing to know what
// either of those are. It serves its UI on 127.0.0.1 and shows it in a
// chromeless Edge app window, with a tray icon to keep it handy.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	appName   = "Local AI Coding Manager"
	appID     = "LocalAICodingManager"
	fixedPort = 47821
)

// appVersion is set by the release build from the Git tag
// (-ldflags "-X main.appVersion=1.5.0").
var appVersion = "1.10.0"

//go:embed ui
var uiFS embed.FS

//go:embed assets/icon.ico
var iconICO []byte

func main() {
	background := flag.Bool("background", false, "start in the tray without opening the window")
	noWindow := flag.Bool("no-window", false, "don't open a window (for testing)")
	port := flag.Int("port", fixedPort, "local port for the UI")
	afterUpdate := flag.Bool("after-update", false, "started by an update: wait for the old version to close")
	updateFlag := flag.Bool("update", false, "check for a new version now and install it (used by Update.bat)")
	flag.Parse()
	cleanupOldUpdate()

	dataDir := appDataDir()
	_ = os.MkdirAll(dataDir, 0o755)
	tokenFile := filepath.Join(dataDir, "session.token")

	// Single instance: if we're already running, just show that window.
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	// After an update, the old version is still closing: wait for its port
	// (and if it's slow, ask it to quit), so we never end up with the old one.
	for i := 0; err != nil && *afterUpdate && i < 180; i++ {
		if i == 40 {
			if tok, rerr := os.ReadFile(tokenFile); rerr == nil {
				askToQuit(*port, strings.TrimSpace(string(tok)))
			}
		}
		time.Sleep(500 * time.Millisecond)
		ln, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
	}
	if err != nil && *afterUpdate {
		// Still busy after 90 s: start on another port rather than not at all.
		ln, err = net.Listen("tcp", "127.0.0.1:0")
	}
	if err != nil && flag.Arg(0) == "" && !*afterUpdate {
		// An older version is running? Take over from it instead of showing it.
		if tok, rerr := os.ReadFile(tokenFile); rerr == nil {
			if l, handled := takeOver(*port, strings.TrimSpace(string(tok))); handled {
				if l == nil {
					return // the installed copy was updated and started
				}
				ln, err = l, nil
			}
		}
	}
	if err != nil {
		if tok, rerr := os.ReadFile(tokenFile); rerr == nil {
			var req *http.Request
			if p := flag.Arg(0); p != "" {
				b, _ := json.Marshal(map[string]string{"action": "open-path", "path": p})
				req, _ = http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/api/action", *port), bytes.NewReader(b))
				req.Header.Set("Content-Type", "application/json")
			} else {
				if *updateFlag {
					// Ask the running copy to update itself, then show its window.
					ureq, _ := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/api/action", *port), strings.NewReader(`{"action":"update-now"}`))
					ureq.Header.Set("Content-Type", "application/json")
					ureq.Header.Set("X-AICM-Token", strings.TrimSpace(string(tok)))
					uc := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{Proxy: nil}}
					if resp, e := uc.Do(ureq); e == nil {
						resp.Body.Close()
					}
				}
				req, _ = http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/api/show", *port), nil)
			}
			req.Header.Set("X-AICM-Token", strings.TrimSpace(string(tok)))
			c := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{Proxy: nil}}
			if resp, e := c.Do(req); e == nil {
				resp.Body.Close()
				if resp.StatusCode == 200 || flag.Arg(0) != "" {
					return
				}
			}
		}
		// Port taken by something else: fall back to any free port.
		ln, err = net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			fatal("Couldn't start: " + err.Error())
		}
	}

	tok := make([]byte, 24)
	_, _ = rand.Read(tok)
	token := hex.EncodeToString(tok)
	_ = os.WriteFile(tokenFile, []byte(token), 0o600)

	iconPath := filepath.Join(dataDir, "icon.ico")
	_ = os.WriteFile(iconPath, iconICO, 0o644)

	app := newApp(dataDir, token, iconPath, ln.Addr().(*net.TCPAddr).Port)
	app.noWindow = *noWindow
	theApp = app

	ui, _ := fs.Sub(uiFS, "ui")
	srv := &http.Server{Handler: app.routes(ui), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			fatal(err.Error())
		}
	}()

	app.startup()
	if p := flag.Arg(0); p != "" {
		go func() {
			// Give the engine a moment to come up before starting the assistant.
			for i := 0; i < 20; i++ {
				if _, err := app.ollama.Version(time.Second); err == nil {
					break
				}
				time.Sleep(time.Second)
			}
			if _, err := app.openFolder(p, true); err != nil {
				app.jobs.log("error", "%v", err)
				app.showWindow()
			}
		}()
	} else if *afterUpdate {
		// The window that was open before the update reloads itself; only open
		// one if nothing reconnects (e.g. the window was closed to the tray).
		go func() {
			time.Sleep(9 * time.Second)
			if time.Since(time.Unix(0, app.pagePing.Load())) > 9*time.Second {
				app.showWindow()
			}
		}()
	} else if !*background {
		app.showWindow()
	}
	if *afterUpdate {
		app.jobs.log("ok", "Updated to version %s", appVersion)
	}
	if *updateFlag {
		go app.updateNow()
	}
	app.jobs.log("info", "%s %s started", appName, appVersion)

	// runTray blocks until the user quits (on platforms without a tray it
	// waits for app.quit to be closed).
	runTray(app)
	// Free the port first, so a new version (after an update) can start straight away.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	_ = srv.Shutdown(ctx)
	cancel()
	_ = ln.Close()
	app.shutdown()
}

func newToken() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
