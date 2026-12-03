package main

// Whole-project snapshots for Undo.
//
// Before each request the project folder is snapshotted: every file's
// contents are stored once (by hash, so unchanged files cost nothing on the
// next snapshot) and a small list records which files existed. Undo puts the
// whole folder back to a snapshot, so it also reverts changes made by
// commands (scripts, formatters, code generators), not only the assistant's
// own edits.
//
// Left alone: dependency and build folders (node_modules, .venv, dist ...),
// the project's .git folder and .sandbox, password/key files, and files over
// 25 MB. Layout: checkpoints/<project>/<session>/snap/{objects/, turn-N.json}

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	snapMaxFile  = 25 << 20
	snapMaxFiles = 40000
	snapMaxNew   = 300 << 20 // new data stored by one snapshot
)

type snapEntry struct {
	Hash string `json:"h,omitempty"` // empty = too large to keep (left alone by Undo)
	Size int64  `json:"s"`
	Mod  int64  `json:"m"` // modification time, Unix ns
	Mode uint32 `json:"p,omitempty"`
}

type projectSnapshot struct {
	Turn     int                  `json:"turn"`
	Time     time.Time            `json:"time"`
	Files    map[string]snapEntry `json:"files"`
	Dirs     []string             `json:"dirs"`
	Complete bool                 `json:"complete"` // false: too big to snapshot fully
	Note     string               `json:"note,omitempty"`
}

func (a *App) snapDir(projectID, sessionID string) string {
	return filepath.Join(a.dataDir, "checkpoints", projectID, sessionID, "snap")
}

func snapManifest(dir string, turn int) string {
	return filepath.Join(dir, fmt.Sprintf("turn-%d.json", turn))
}

func loadSnapshot(dir string, turn int) (*projectSnapshot, error) {
	b, err := os.ReadFile(snapManifest(dir, turn))
	if err != nil {
		return nil, err
	}
	var ps projectSnapshot
	if err := json.Unmarshal(b, &ps); err != nil {
		return nil, err
	}
	return &ps, nil
}

// latestSnapshot finds the newest snapshot in dir (for reusing hashes).
func latestSnapshot(dir string) *projectSnapshot {
	entries, _ := os.ReadDir(dir)
	best := -1
	for _, e := range entries {
		var n int
		if _, err := fmt.Sscanf(e.Name(), "turn-%d.json", &n); err == nil && n > best {
			best = n
		}
	}
	if best < 0 {
		return nil
	}
	ps, _ := loadSnapshot(dir, best)
	return ps
}

// scanProject lists the files a snapshot covers, reusing hashes from prev
// for files whose size and time haven't changed. If store is non-empty,
// contents not already stored are copied into store/objects.
func scanProject(root string, prev *projectSnapshot, store string, skip func(rel string) bool) (*projectSnapshot, error) {
	ps := &projectSnapshot{Time: time.Now(), Files: map[string]snapEntry{}, Complete: true}
	var newBytes int64
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel := relTo(root, p)
		if d.IsDir() {
			if p == root {
				return nil
			}
			if skipDirs[d.Name()] || d.Name() == ".git" || skip(rel) {
				return filepath.SkipDir
			}
			ps.Dirs = append(ps.Dirs, rel)
			return nil
		}
		if !d.Type().IsRegular() || skip(rel) {
			return nil
		}
		if len(ps.Files) >= snapMaxFiles {
			ps.Complete, ps.Note = false, "too many files"
			return filepath.SkipAll
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		e := snapEntry{Size: info.Size(), Mod: info.ModTime().UnixNano(), Mode: uint32(info.Mode().Perm())}
		if e.Size > snapMaxFile {
			ps.Files[rel] = e // recorded as "large": Undo leaves it alone
			return nil
		}
		if prev != nil {
			if pe, ok := prev.Files[rel]; ok && pe.Hash != "" && pe.Size == e.Size && pe.Mod == e.Mod {
				e.Hash = pe.Hash
				ps.Files[rel] = e
				return nil
			}
		}
		h, err := hashFile(p)
		if err != nil {
			return nil
		}
		e.Hash = h
		if store != "" {
			obj := filepath.Join(store, "objects", h[:2], h)
			if _, err := os.Stat(obj); err != nil {
				if newBytes+e.Size > snapMaxNew {
					ps.Complete, ps.Note = false, "too much new data"
					return filepath.SkipAll
				}
				if err := storeObject(p, obj); err != nil {
					ps.Complete, ps.Note = false, "couldn't copy "+rel
					return nil
				}
				newBytes += e.Size
			}
		}
		ps.Files[rel] = e
		return nil
	})
	return ps, err
}

func hashFile(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func storeObject(src, obj string) error {
	if err := os.MkdirAll(filepath.Dir(obj), 0o755); err != nil {
		return err
	}
	tmp := obj + ".tmp"
	if err := copyFile(src, tmp); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, obj)
}

// snapSkip leaves out files the assistant must not see (passwords, keys),
// and the app's own sandbox folder.
func (a *App) snapSkip(projectID string) func(string) bool {
	return func(rel string) bool {
		if rel == sandboxDir || strings.HasPrefix(rel, sandboxDir+"/") {
			return true
		}
		return a.protectionFor(projectID, rel).Hidden
	}
}

// snapshotTurn records the project as it is before turn n.
func (a *App) snapshotTurn(s *agentSession, n int) {
	s.mu.Lock()
	root, pid, sid := s.root, s.projectID, s.id
	s.mu.Unlock()
	dir := a.snapDir(pid, sid)
	ps, err := scanProject(root, latestSnapshot(dir), dir, a.snapSkip(pid))
	if err != nil {
		return
	}
	ps.Turn = n
	b, _ := json.Marshal(ps)
	_ = os.MkdirAll(dir, 0o755)
	_ = os.WriteFile(snapManifest(dir, n), b, 0o600)
}

// changedSince lists files that differ from snapshot n (added, changed or
// removed), so the turn can show everything it changed, commands included.
func (a *App) changedSince(s *agentSession, n int) []string {
	s.mu.Lock()
	root, pid, sid := s.root, s.projectID, s.id
	s.mu.Unlock()
	dir := a.snapDir(pid, sid)
	old, err := loadSnapshot(dir, n)
	if err != nil {
		return nil
	}
	cur, err := scanProject(root, old, "", a.snapSkip(pid))
	if err != nil {
		return nil
	}
	return diffSnapshots(old, cur)
}

func diffSnapshots(old, cur *projectSnapshot) []string {
	var out []string
	for rel, e := range cur.Files {
		if o, ok := old.Files[rel]; !ok || (o.Hash != e.Hash && o.Hash != "" && e.Hash != "") {
			out = append(out, rel)
		}
	}
	for rel := range old.Files {
		if _, ok := cur.Files[rel]; !ok {
			out = append(out, rel)
		}
	}
	sort.Strings(out)
	return out
}

// restoreSnapshot puts the project folder back to snapshot n. Returns the
// files it changed.
func (a *App) restoreSnapshot(root, projectID, dir string, n int) ([]string, []string, error) {
	return a.restoreSnapshotWith(root, dir, n, a.snapSkip(projectID))
}

func (a *App) restoreSnapshotWith(root, dir string, n int, skip func(string) bool) ([]string, []string, error) {
	old, err := loadSnapshot(dir, n)
	if err != nil {
		return nil, nil, err
	}
	if !old.Complete {
		return nil, nil, errors.New("snapshot incomplete: " + old.Note)
	}
	cur, err := scanProject(root, old, "", skip)
	if err != nil {
		return nil, nil, err
	}
	var changed, problems []string
	// Files that weren't there before: remove.
	for rel, e := range cur.Files {
		if _, ok := old.Files[rel]; ok || e.Hash == "" {
			continue
		}
		full, err := safeJoin(root, rel)
		if err != nil {
			continue
		}
		if err := os.Remove(full); err != nil && !os.IsNotExist(err) {
			problems = append(problems, rel)
			continue
		}
		changed = append(changed, rel)
	}
	// Files that changed or went missing: put back.
	for rel, e := range old.Files {
		if e.Hash == "" {
			continue
		}
		if c, ok := cur.Files[rel]; ok && c.Hash == e.Hash {
			continue
		}
		full, err := safeJoin(root, rel)
		if err != nil {
			problems = append(problems, rel)
			continue
		}
		obj := filepath.Join(dir, "objects", e.Hash[:2], e.Hash)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			problems = append(problems, rel)
			continue
		}
		if err := copyFile(obj, full); err != nil {
			problems = append(problems, rel)
			continue
		}
		if e.Mode != 0 {
			_ = os.Chmod(full, fs.FileMode(e.Mode))
		}
		mt := time.Unix(0, e.Mod)
		_ = os.Chtimes(full, mt, mt)
		changed = append(changed, rel)
	}
	// Folders that didn't exist before and are now empty: remove.
	had := map[string]bool{}
	for _, d := range old.Dirs {
		had[d] = true
	}
	sort.Slice(cur.Dirs, func(i, j int) bool { return len(cur.Dirs[i]) > len(cur.Dirs[j]) })
	for _, d := range cur.Dirs {
		if !had[d] {
			if full, err := safeJoin(root, d); err == nil {
				_ = os.Remove(full) // only works if empty
			}
		}
	}
	sort.Strings(changed)
	return changed, problems, nil
}

// gcSnapshots removes stored contents no remaining snapshot refers to.
func gcSnapshots(dir string) {
	keep := map[string]bool{}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	found := false
	for _, e := range entries {
		var n int
		if _, err := fmt.Sscanf(e.Name(), "turn-%d.json", &n); err == nil {
			if ps, err := loadSnapshot(dir, n); err == nil {
				found = true
				for _, f := range ps.Files {
					if f.Hash != "" {
						keep[f.Hash] = true
					}
				}
			}
		}
	}
	if !found {
		_ = os.RemoveAll(dir)
		return
	}
	_ = filepath.WalkDir(filepath.Join(dir, "objects"), func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && !keep[d.Name()] {
			_ = os.Remove(p)
		}
		return nil
	})
	removeEmptyDirs(filepath.Join(dir, "objects"))
}
