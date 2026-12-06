package main

// When this app is started while an OLDER version is already running (for
// example the new .exe from a download while the old one sits in the tray),
// the new copy takes over instead of just showing the old window:
//   - it asks the old version to quit,
//   - if the old one was the installed copy, it puts itself in its place
//     (so shortcuts and the tray get the new version) and starts from there.
// The same or a newer running version is simply shown, as before.

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type runningInfo struct {
	Version   string
	Exe       string
	Installed bool
}

func runningApp(port int, token string) (runningInfo, bool) {
	req, _ := http.NewRequest("GET", fmt.Sprintf("http://127.0.0.1:%d/api/status", port), nil)
	req.Header.Set("X-AICM-Token", token)
	c := &http.Client{Timeout: 4 * time.Second, Transport: &http.Transport{Proxy: nil}}
	resp, err := c.Do(req)
	if err != nil {
		return runningInfo{}, false
	}
	defer resp.Body.Close()
	var s struct {
		App struct {
			Version   string `json:"version"`
			Exe       string `json:"exe"`
			Installed bool   `json:"installed"`
		} `json:"app"`
	}
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&s) != nil || s.App.Version == "" {
		return runningInfo{}, false
	}
	return runningInfo{s.App.Version, s.App.Exe, s.App.Installed}, true
}

// takeOver returns (listener, true) when this copy should keep starting on the
// freed port, or (nil, true) when it handed over to the installed copy and
// should exit. (nil, false) means: not newer, do the usual "show the window".
func takeOver(port int, token string) (net.Listener, bool) {
	old, ok := runningApp(port, token)
	if !ok || !versionNewer(appVersion, old.Version) {
		return nil, false
	}
	// Ask the old version to quit and wait for its port.
	b := strings.NewReader(`{"action":"quit"}`)
	req, _ := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/api/action", port), b)
	req.Header.Set("X-AICM-Token", token)
	req.Header.Set("Content-Type", "application/json")
	c := &http.Client{Timeout: 4 * time.Second, Transport: &http.Transport{Proxy: nil}}
	if resp, err := c.Do(req); err == nil {
		resp.Body.Close()
	}
	var ln net.Listener
	var err error
	for i := 0; i < 60; i++ {
		time.Sleep(250 * time.Millisecond)
		if ln, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port)); err == nil {
			break
		}
	}
	if ln == nil {
		return nil, false // old one didn't quit: fall back to showing it
	}
	self, _ := os.Executable()
	if old.Installed && old.Exe != "" && !strings.EqualFold(filepath.Clean(old.Exe), filepath.Clean(self)) {
		if err := replaceExe(old.Exe, self); err == nil {
			ln.Close()
			c := hiddenCmd(old.Exe, "--after-update")
			c.Dir = filepath.Dir(old.Exe)
			if c.Start() == nil {
				return nil, true
			}
			// Couldn't start the installed copy: keep running this one.
			if ln, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port)); err != nil {
				return nil, false
			}
		}
	}
	return ln, true
}

// replaceExe puts src in place of dst, keeping dst as .old until the next start.
// The old program has just quit, so its file may stay locked for a moment.
func replaceExe(dst, src string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	_ = os.Remove(dst + ".old")
	for i := 0; i < 40; i++ {
		if err = os.Rename(dst, dst+".old"); err == nil {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	if err != nil {
		return err
	}
	if err = os.WriteFile(dst, data, 0o755); err != nil {
		_ = os.Rename(dst+".old", dst) // put the old one back
		return err
	}
	return nil
}

// askToQuit asks the copy on port to close (used when an update's new version
// is waiting for the old one).
func askToQuit(port int, token string) {
	req, _ := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/api/action", port), strings.NewReader(`{"action":"quit"}`))
	req.Header.Set("X-AICM-Token", token)
	req.Header.Set("Content-Type", "application/json")
	c := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{Proxy: nil}}
	if resp, err := c.Do(req); err == nil {
		resp.Body.Close()
	}
}
