package main

// Self-update from GitHub Releases (github.com/kefirman9000/llmanager).
//
// The app checks the latest release now and then (never in offline mode).
// Updating downloads the new LocalAICodingManager.exe, checks it against
// the SHA-256 published with the release, swaps it in place of the running
// program (Windows lets a running .exe be renamed, not overwritten), and
// restarts. The previous version is kept as .old until the next start, so
// a failed swap puts the old one back.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	updateRepo  = "kefirman9000/llmanager"
	updateAsset = "LocalAICodingManager.exe"
)

var updateAPI = "https://api.github.com" // changed by tests

type UpdateInfo struct {
	Current   string    `json:"current"`
	Latest    string    `json:"latest,omitempty"`
	Available bool      `json:"available"`
	Notes     string    `json:"notes,omitempty"`
	URL       string    `json:"url,omitempty"` // release page
	Checked   time.Time `json:"checked,omitempty"`
	Error     string    `json:"error,omitempty"`
	Supported bool      `json:"supported"`

	assetURL string
	assetSHA string // from the .sha256 file, if published
	size     int64
}

var (
	updMu   sync.Mutex
	updInfo = UpdateInfo{Current: appVersion, Supported: runtime.GOOS == "windows"}
)

func (a *App) updateStatus() UpdateInfo {
	updMu.Lock()
	defer updMu.Unlock()
	u := updInfo
	u.Current = appVersion
	return u
}

// versionNewer reports whether a is a newer version than b ("v1.10.0" > "1.9.2").
func versionNewer(a, b string) bool {
	parse := func(v string) []int {
		v = strings.TrimPrefix(strings.TrimSpace(v), "v")
		v, _, _ = strings.Cut(v, "-")
		var out []int
		for _, p := range strings.Split(v, ".") {
			n, _ := strconv.Atoi(p)
			out = append(out, n)
		}
		for len(out) < 3 {
			out = append(out, 0)
		}
		return out
	}
	pa, pb := parse(a), parse(b)
	for i := 0; i < len(pa) && i < len(pb); i++ {
		if pa[i] != pb[i] {
			return pa[i] > pb[i]
		}
	}
	return false
}

func updateClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout} // normal internet settings (system proxy)
}

// checkUpdate asks GitHub for the latest release.
func (a *App) checkUpdate(ctx context.Context) (UpdateInfo, error) {
	if a.cfg.get().Offline {
		return a.updateStatus(), errors.New("offline mode is on, so the app doesn't check for updates")
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", updateAPI+"/repos/"+updateRepo+"/releases/latest", nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", appID+"/"+appVersion)
	resp, err := updateClient(20 * time.Second).Do(req)
	setErr := func(e error) (UpdateInfo, error) {
		updMu.Lock()
		updInfo.Error, updInfo.Checked = e.Error(), time.Now()
		updMu.Unlock()
		return a.updateStatus(), e
	}
	if err != nil {
		return setErr(errors.New("couldn't reach GitHub to check for updates"))
	}
	defer resp.Body.Close()
	if resp.StatusCode == 404 {
		return setErr(errors.New("no releases published yet"))
	}
	if resp.StatusCode != 200 {
		return setErr(fmt.Errorf("GitHub replied %s", resp.Status))
	}
	var rel struct {
		Tag     string `json:"tag_name"`
		Body    string `json:"body"`
		HTMLURL string `json:"html_url"`
		Draft   bool   `json:"draft"`
		Pre     bool   `json:"prerelease"`
		Assets  []struct {
			Name string `json:"name"`
			URL  string `json:"browser_download_url"`
			Size int64  `json:"size"`
		} `json:"assets"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&rel); err != nil {
		return setErr(errors.New("couldn't read GitHub's reply"))
	}
	u := UpdateInfo{Current: appVersion, Latest: strings.TrimPrefix(rel.Tag, "v"), Notes: strings.TrimSpace(rel.Body), URL: rel.HTMLURL,
		Checked: time.Now(), Supported: runtime.GOOS == "windows"}
	var shaURL string
	for _, as := range rel.Assets {
		switch as.Name {
		case updateAsset:
			u.assetURL, u.size = as.URL, as.Size
		case updateAsset + ".sha256":
			shaURL = as.URL
		}
	}
	if shaURL != "" {
		if sreq, err := http.NewRequestWithContext(ctx, "GET", shaURL, nil); err == nil {
			sreq.Header.Set("User-Agent", appID+"/"+appVersion)
			if sresp, err := updateClient(20 * time.Second).Do(sreq); err == nil {
				b, _ := io.ReadAll(io.LimitReader(sresp.Body, 4096))
				sresp.Body.Close()
				if f := strings.Fields(string(b)); len(f) > 0 && len(f[0]) == 64 {
					u.assetSHA = strings.ToLower(f[0])
				}
			}
		}
	}
	u.Available = !rel.Draft && !rel.Pre && u.assetURL != "" && versionNewer(u.Latest, appVersion)
	updMu.Lock()
	updInfo = u
	updMu.Unlock()
	if u.Available {
		a.jobs.log("info", "Version %s of the app is available (you have %s)", u.Latest, appVersion)
	}
	return a.updateStatus(), nil
}

// updateLoop checks shortly after start and then every 3 hours.
func (a *App) updateLoop() {
	time.Sleep(15 * time.Second)
	for {
		if !a.cfg.get().NoUpdateCheck && !a.cfg.get().Offline {
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			_, _ = a.checkUpdate(ctx)
			cancel()
		}
		select {
		case <-a.quit:
			return
		case <-time.After(3 * time.Hour):
		}
	}
}

// checkUpdateIfStale checks again when the last check is older than maxAge
// (used when the window is opened from the tray).
func (a *App) checkUpdateIfStale(maxAge time.Duration) {
	cfg := a.cfg.get()
	if cfg.NoUpdateCheck || cfg.Offline {
		return
	}
	updMu.Lock()
	last := updInfo.Checked
	updMu.Unlock()
	if !last.IsZero() && time.Since(last) < maxAge {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	_, _ = a.checkUpdate(ctx)
}

// updateNow is what Update.bat (--update) asks for: check right away, and
// install the newest version if there is one. Progress shows in the window.
func (a *App) updateNow() {
	if j := a.jobs.running("app-update", ""); j != nil {
		return
	}
	a.pendingPage.Store("settings")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	u, err := a.checkUpdate(ctx)
	cancel()
	switch {
	case err != nil:
		a.jobs.log("error", "Couldn't check for updates: %v", err)
		notify(appName, "Couldn't check for updates: "+err.Error())
	case !u.Available:
		a.jobs.log("ok", "You have the newest version (%s)", appVersion)
		notify(appName, "You already have the newest version ("+appVersion+").")
	default:
		a.jobs.start("app-update", "", "Updating the app", a.installUpdate)
	}
}

// cleanupOldUpdate removes the previous version left behind by an update.
func cleanupOldUpdate() {
	if exe, err := os.Executable(); err == nil {
		_ = os.Remove(exe + ".old")
		if ie := installedExe(); ie != "" {
			_ = os.Remove(ie + ".old")
		}
	}
}

// installUpdate downloads, checks and swaps in the new version, then restarts.
func (a *App) installUpdate(h *jobHandle) error {
	if runtime.GOOS != "windows" {
		return errors.New("updating in place only works on Windows. Build from source or download the release")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-h.stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	u := a.updateStatus()
	if !u.Available || u.assetURL == "" {
		var err error
		if u, err = a.checkUpdate(ctx); err != nil {
			return err
		}
		if !u.Available {
			return errors.New("you already have the newest version")
		}
	}
	updMu.Lock()
	assetURL, wantSHA, size := updInfo.assetURL, updInfo.assetSHA, updInfo.size
	updMu.Unlock()

	dir := filepath.Join(a.dataDir, "update")
	_ = os.MkdirAll(dir, 0o755)
	tmp := filepath.Join(dir, updateAsset+".download")
	h.set(0, "Downloading version "+u.Latest+"…")
	req, _ := http.NewRequestWithContext(ctx, "GET", assetURL, nil)
	req.Header.Set("User-Agent", appID+"/"+appVersion)
	resp, err := updateClient(30 * time.Minute).Do(req)
	if err != nil {
		return errors.New("the download failed. Check your internet connection and try again")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("the download failed (%s)", resp.Status)
	}
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	hash := sha256.New()
	var got int64
	buf := make([]byte, 256<<10)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				f.Close()
				return werr
			}
			hash.Write(buf[:n])
			got += int64(n)
			if size > 0 {
				h.set(float64(got)/float64(size), fmt.Sprintf("Downloading version %s… %s of %s", u.Latest, humanBytes(got), humanBytes(size)))
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			f.Close()
			return errors.New("the download was interrupted. Try again")
		}
	}
	f.Close()
	h.set(-1, "Checking the download…")
	if size > 0 && got != size {
		return errors.New("the download is incomplete. Try again")
	}
	sum := hex.EncodeToString(hash.Sum(nil))
	if wantSHA != "" && sum != wantSHA {
		_ = os.Remove(tmp)
		return errors.New("the download doesn't match the published checksum, so it wasn't installed")
	}
	if head, err := os.ReadFile(tmp); err != nil || len(head) < 1<<20 || head[0] != 'M' || head[1] != 'Z' {
		_ = os.Remove(tmp)
		return errors.New("the download isn't a Windows program, so it wasn't installed")
	}

	h.set(-1, "Installing…")
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, _ = filepath.EvalSymlinks(exe)
	targets := []string{exe}
	if ie := installedExe(); ie != "" && !strings.EqualFold(filepath.Clean(ie), filepath.Clean(exe)) && fileExistsPlain(ie) {
		targets = append(targets, ie) // also update the installed copy the shortcuts use
	}
	for _, t := range targets {
		if err := swapExe(tmp, t); err != nil {
			return fmt.Errorf("couldn't replace %s: %v", t, err)
		}
	}
	_ = os.Remove(tmp)
	a.jobs.log("ok", "Updated to version %s. Restarting…", u.Latest)
	h.set(-1, "Restarting…")
	go func() {
		time.Sleep(700 * time.Millisecond)
		if err := restartApp(exe); err != nil {
			a.jobs.log("error", "Updated, but couldn't restart: %v. Close and reopen the app.", err)
			return
		}
		a.requestQuit()
	}()
	return nil
}

// swapExe puts the new program at target, keeping the old one as .old so a
// failure can be undone.
func swapExe(newFile, target string) error {
	old := target + ".old"
	_ = os.Remove(old)
	if err := os.Rename(target, old); err != nil {
		return err
	}
	if err := copyFile(newFile, target); err != nil {
		_ = os.Remove(target)
		_ = os.Rename(old, target)
		return err
	}
	return nil
}

func fileExistsPlain(p string) bool { _, err := os.Stat(p); return err == nil }

// restartApp starts the new version; it waits for this one to close (see
// --after-update in main.go) before taking over.
func restartApp(exe string) error {
	c := hiddenCmd(exe, "--after-update")
	c.Dir = filepath.Dir(exe)
	return c.Start()
}

func (a *App) updateAction(act string, req map[string]any) (any, error) {
	switch act {
	case "update-check":
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		return a.checkUpdate(ctx)
	case "update-install":
		return a.jobs.start("app-update", "", "Updating the app", a.installUpdate), nil
	case "update-now":
		go a.updateNow()
		return nil, nil
	}
	return nil, fmt.Errorf("unknown action %q", act)
}
