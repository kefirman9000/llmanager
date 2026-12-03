package main

// Project file browser and live preview.
//
// Previews are served from a second local server on its own port, so the
// previewed page is a different web origin from the app and can't reach the
// app's controls. Each preview URL also carries a random preview key.

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type FileEntry struct {
	Name    string `json:"name"`
	Path    string `json:"path"` // relative, forward slashes
	Dir     bool   `json:"dir"`
	Size    int64  `json:"size"`
	Skipped bool   `json:"skipped,omitempty"` // heavy folder like node_modules
	Locked  bool   `json:"locked,omitempty"`
	Hidden  bool   `json:"hidden,omitempty"`
}

func (a *App) filesList(projectID, rel string) ([]FileEntry, error) {
	p := a.project(projectID)
	if p == nil {
		return nil, errors.New("project not found")
	}
	if rel == "" {
		rel = "."
	}
	dir, err := safeJoin(p.Path, rel)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("couldn't open %s", rel)
	}
	out := []FileEntry{}
	for _, e := range entries {
		name := e.Name()
		if name == ".DS_Store" || name == "Thumbs.db" || name == "desktop.ini" {
			continue
		}
		if name == sandboxDir && (rel == "" || rel == ".") {
			continue // the project's own temp/cache folder; not interesting to browse
		}
		r := filepath.ToSlash(filepath.Join(rel, name))
		fe := FileEntry{Name: name, Path: strings.TrimPrefix(r, "./"), Dir: e.IsDir()}
		pr := a.protectionFor(projectID, fe.Path)
		fe.Locked, fe.Hidden = pr.Locked, pr.Hidden
		if e.IsDir() {
			fe.Skipped = skipDirs[name]
		} else if info, err := e.Info(); err == nil {
			fe.Size = info.Size()
		}
		out = append(out, fe)
		if len(out) >= 2000 {
			break
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Dir != out[j].Dir {
			return out[i].Dir
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out, nil
}

type FileView struct {
	Path     string `json:"path"`
	Text     string `json:"text,omitempty"`
	Binary   bool   `json:"binary,omitempty"`
	Image    bool   `json:"image,omitempty"`
	HTML     bool   `json:"html,omitempty"`
	Size     int64  `json:"size"`
	Truncate bool   `json:"truncated,omitempty"`
	Preview  string `json:"preview,omitempty"` // URL on the preview server
	Modified int64  `json:"modified"`
}

func (a *App) fileRead(projectID, rel string) (*FileView, error) {
	p := a.project(projectID)
	if p == nil {
		return nil, errors.New("project not found")
	}
	full, err := safeJoin(p.Path, rel)
	if err != nil {
		return nil, err
	}
	st, err := os.Stat(full)
	if err != nil || st.IsDir() {
		return nil, fmt.Errorf("couldn't open %s", rel)
	}
	v := &FileView{Path: filepath.ToSlash(rel), Size: st.Size(), Modified: st.ModTime().UnixMilli()}
	ext := strings.ToLower(filepath.Ext(full))
	v.Preview = a.previewURL(projectID, v.Path)
	switch ext {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".bmp", ".ico":
		v.Image = true
		if ext != ".svg" {
			return v, nil
		}
	case ".html", ".htm":
		v.HTML = true
	}
	const limit = 1 << 20
	f, err := os.Open(full)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	buf := make([]byte, limit+1)
	n, _ := f.Read(buf)
	buf = buf[:n]
	if !isProbablyText(buf) {
		v.Binary = true
		return v, nil
	}
	if n > limit {
		buf = buf[:limit]
		v.Truncate = true
	}
	v.Text = string(buf)
	return v, nil
}

// ---------- preview server ----------

func (a *App) startPreviewServer() {
	k := make([]byte, 16)
	_, _ = rand.Read(k)
	a.previewKey = hex.EncodeToString(k)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		a.jobs.log("error", "Preview isn't available: %v", err)
		return
	}
	a.previewPort = ln.Addr().(*net.TCPAddr).Port
	srv := &http.Server{Handler: http.HandlerFunc(a.servePreview), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(ln) }()
}

func (a *App) previewURL(projectID, rel string) string {
	if a.previewPort == 0 {
		return ""
	}
	parts := strings.Split(rel, "/")
	for i, s := range parts {
		parts[i] = urlPathEscape(s)
	}
	return fmt.Sprintf("http://127.0.0.1:%d/%s/%s/%s", a.previewPort, a.previewKey, projectID, strings.Join(parts, "/"))
}

func urlPathEscape(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("-._~", c) >= 0 {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func (a *App) servePreview(w http.ResponseWriter, r *http.Request) {
	host, _, _ := net.SplitHostPort(r.Host)
	if host != "127.0.0.1" && host != "localhost" {
		http.Error(w, "forbidden", 403)
		return
	}
	parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/"), "/", 3)
	if len(parts) < 2 || parts[0] != a.previewKey {
		http.Error(w, "not found", 404)
		return
	}
	if parts[1] == "__report" && len(parts) == 3 {
		a.handlePreviewReport(w, r, parts[2])
		return
	}
	p := a.project(parts[1])
	if p == nil {
		http.Error(w, "not found", 404)
		return
	}
	// Previews run in a sandboxed frame with no origin of their own, so
	// ES module scripts need this to load at all.
	w.Header().Set("Access-Control-Allow-Origin", "*")
	rel := ""
	if len(parts) == 3 {
		rel = parts[2]
	}
	if rel == "" || strings.HasSuffix(rel, "/") {
		rel += "index.html"
	}
	full, err := safeJoin(p.Path, rel)
	if err != nil {
		http.Error(w, "not found", 404)
		return
	}
	st, err := os.Stat(full)
	if err == nil && st.IsDir() {
		http.Redirect(w, r, r.URL.Path+"/", http.StatusFound)
		return
	}
	if err != nil {
		http.Error(w, "File not found in the project: "+rel, 404)
		return
	}
	if ct := mime.TypeByExtension(filepath.Ext(full)); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("Cache-Control", "no-store")
	if ext := strings.ToLower(filepath.Ext(full)); (ext == ".html" || ext == ".htm") && st.Size() < 8<<20 {
		if b, err := os.ReadFile(full); err == nil {
			report := fmt.Sprintf("http://127.0.0.1:%d/%s/__report/%s", a.previewPort, a.previewKey, p.ID)
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(injectReporter(b, report))
			return
		}
	}
	http.ServeFile(w, r, full)
}

// ---------- editing files yourself ----------

func (a *App) manualBackup(projectID, rel string) string {
	return filepath.Join(a.dataDir, "manual-backups", projectID, filepath.FromSlash(rel)+".bak")
}

// fileWrite saves a file edited in the viewer. It refuses if the file changed
// on disk since it was opened (e.g. the assistant edited it), and keeps the
// previous version so the save can be undone.
func (a *App) fileWrite(projectID, rel, content string, openedModified int64) (*FileView, error) {
	p := a.project(projectID)
	if p == nil {
		return nil, errors.New("project not found")
	}
	full, err := safeJoin(p.Path, rel)
	if err != nil {
		return nil, err
	}
	rel = relTo(p.Path, full)
	st, err := os.Stat(full)
	if err != nil {
		return nil, fmt.Errorf("%s no longer exists", rel)
	}
	if openedModified != 0 && st.ModTime().UnixMilli() != openedModified {
		return nil, fmt.Errorf("%s was changed by something else after you opened it (maybe the assistant). Copy your edits, press Reload, and try again", rel)
	}
	bak := a.manualBackup(projectID, rel)
	if err := os.MkdirAll(filepath.Dir(bak), 0o755); err != nil {
		return nil, err
	}
	if err := copyFile(full, bak); err != nil {
		return nil, fmt.Errorf("couldn't keep a backup, so nothing was saved: %v", err)
	}
	// Keep the file's existing line endings.
	if old, err := os.ReadFile(full); err == nil && strings.Contains(string(old), "\r\n") && !strings.Contains(content, "\r\n") {
		content = strings.ReplaceAll(content, "\n", "\r\n")
	}
	if err := os.WriteFile(full, []byte(content), st.Mode().Perm()); err != nil {
		return nil, err
	}
	a.noteUserEdit(projectID, rel)
	a.jobs.log("info", "You saved %s", rel)
	a.logActivity(projectID, ActivityEntry{Kind: "save", Text: "You edited " + rel, Path: rel})
	return a.fileRead(projectID, rel)
}

func (a *App) fileRestore(projectID, rel string) (*FileView, error) {
	p := a.project(projectID)
	if p == nil {
		return nil, errors.New("project not found")
	}
	full, err := safeJoin(p.Path, rel)
	if err != nil {
		return nil, err
	}
	rel = relTo(p.Path, full)
	bak := a.manualBackup(projectID, rel)
	if _, err := os.Stat(bak); err != nil {
		return nil, errors.New("there's no earlier version to go back to")
	}
	if err := copyFile(bak, full); err != nil {
		return nil, err
	}
	_ = os.Remove(bak)
	a.noteUserEdit(projectID, rel)
	a.logActivity(projectID, ActivityEntry{Kind: "save", Text: "You undid your save of " + rel, Path: rel})
	return a.fileRead(projectID, rel)
}

// noteUserEdit tells an open assistant session that a file changed under it.
func (a *App) noteUserEdit(projectID, rel string) {
	agentMu.Lock()
	s := agentSessions[projectID]
	agentMu.Unlock()
	if s == nil {
		return
	}
	s.mu.Lock()
	// Added to the next message, so it never lands in the middle of a step.
	note := "(Note: I edited " + rel + " myself. Re-read it before changing it.)"
	if !strings.Contains(s.pendingNote, note) {
		s.pendingNote += note + "\n"
	}
	s.mu.Unlock()
}
