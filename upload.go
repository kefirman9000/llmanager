package main

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// handleUpload copies a file dropped onto a project into that project's
// folder. The browser can't tell us where a dropped file lives, so we copy
// its contents instead. Existing files are never overwritten.
func (a *App) handleUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "POST only", 405)
		return
	}
	p := a.project(r.URL.Query().Get("project"))
	if p == nil {
		writeErr(w, errors.New("project not found"))
		return
	}
	rel, err := safeRel(r.URL.Query().Get("path"))
	if err != nil {
		writeErr(w, err)
		return
	}
	dst, err := safeJoin(p.Path, filepath.ToSlash(rel))
	if err != nil {
		writeErr(w, err)
		return
	}
	if _, err := os.Stat(dst); err == nil {
		writeJSON(w, map[string]any{"skipped": true, "path": rel})
		return
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		writeErr(w, err)
		return
	}
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		writeErr(w, err)
		return
	}
	_, err = io.Copy(f, http.MaxBytesReader(w, r.Body, 200<<20))
	f.Close()
	if err != nil {
		os.Remove(dst)
		writeErr(w, errors.New("file too large or copy failed"))
		return
	}
	writeJSON(w, map[string]any{"ok": true, "path": rel})
}

// safeRel only allows plain relative paths inside the project.
func safeRel(p string) (string, error) {
	p = strings.ReplaceAll(p, "\\", "/")
	if p == "" || strings.HasPrefix(p, "/") || strings.Contains(p, ":") {
		return "", errors.New("bad file name")
	}
	clean := filepath.Clean(filepath.FromSlash(p))
	if clean == "." || filepath.IsAbs(clean) {
		return "", errors.New("bad file name")
	}
	for _, part := range strings.Split(filepath.ToSlash(clean), "/") {
		if part == ".." || part == ".git" {
			return "", errors.New("bad file name")
		}
	}
	return clean, nil
}

func writeErr(w http.ResponseWriter, err error) {
	w.WriteHeader(400)
	writeJSON(w, map[string]string{"error": err.Error()})
}
