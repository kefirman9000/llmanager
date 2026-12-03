package main

// Storage page: what's using disk space, and cleanup.

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type StorageItem struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Desc  string `json:"desc"`
	Size  int64  `json:"size"`
	Count int    `json:"count"`
}

type ProjectStorage struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Checkpoints int64  `json:"checkpoints"`
	Sessions    int64  `json:"sessions"`
	Activity    int64  `json:"activity"`
}

type StorageReport struct {
	Models      []ModelSize      `json:"models"`
	ModelsTotal int64            `json:"modelsTotal"`
	ModelsDir   string           `json:"modelsDir"`
	DiskFree    int64            `json:"diskFree"`
	DataDir     string           `json:"dataDir"`
	DataFree    int64            `json:"dataFree"`
	Items       []StorageItem    `json:"items"`
	Projects    []ProjectStorage `json:"projects"`
	UndoDays    int              `json:"undoDays"`
}

type ModelSize struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

func dirSize(dir string) (int64, int) {
	var total int64
	n := 0
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() {
			if info, err := d.Info(); err == nil {
				total += info.Size()
				n++
			}
		}
		return nil
	})
	return total, n
}

func (a *App) undoDays() int {
	d := a.cfg.get().UndoDays
	if d == 0 {
		return 30
	}
	return d
}

func (a *App) storageReport() StorageReport {
	r := StorageReport{ModelsDir: ollamaModelsDir(), DataDir: a.dataDir, Models: []ModelSize{}, Projects: []ProjectStorage{}, UndoDays: a.undoDays()}
	r.DiskFree, _ = diskFree(r.ModelsDir)
	r.DataFree, _ = diskFree(a.dataDir)
	if ms, err := a.ollama.Models(); err == nil {
		for _, m := range ms {
			r.Models = append(r.Models, ModelSize{m.Name, m.Size})
			r.ModelsTotal += m.Size
		}
		sort.Slice(r.Models, func(i, j int) bool { return r.Models[i].Size > r.Models[j].Size })
	}
	add := func(key, label, desc, dir string) {
		size, n := dirSize(filepath.Join(a.dataDir, dir))
		r.Items = append(r.Items, StorageItem{Key: key, Label: label, Desc: desc, Size: size, Count: n})
	}
	add("checkpoints", "Undo backups", "Copies of files from before the assistant changed them, so changes can be undone.", "checkpoints")
	add("sessions", "Saved assistant sessions", "Your conversations on the Code page.", "sessions")
	add("chats", "Chats", "Your conversations on the Chat page.", "chats")
	add("manual-backups", "Your edit backups", "The previous version of files you edited yourself (for \"Undo my save\").", "manual-backups")
	add("activity", "Activity logs", "The history of what happened in each project.", "activity")
	add("opencode-window", "OpenCode window data", "Browser data for the OpenCode window.", "opencode-window")
	add("window", "App window data", "Browser data for this app's own window. Can't be cleared while the app is open.", "window")

	names := map[string]string{}
	for _, p := range a.cfg.get().Projects {
		names[p.ID] = p.Name
	}
	seen := map[string]*ProjectStorage{}
	get := func(id string) *ProjectStorage {
		if seen[id] == nil {
			name := names[id]
			if name == "" {
				name = "(removed project)"
			}
			seen[id] = &ProjectStorage{ID: id, Name: name}
		}
		return seen[id]
	}
	for _, sub := range []string{"checkpoints", "sessions"} {
		entries, _ := os.ReadDir(filepath.Join(a.dataDir, sub))
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			size, _ := dirSize(filepath.Join(a.dataDir, sub, e.Name()))
			if sub == "checkpoints" {
				get(e.Name()).Checkpoints = size
			} else {
				get(e.Name()).Sessions = size
			}
		}
	}
	if entries, err := os.ReadDir(filepath.Join(a.dataDir, "activity")); err == nil {
		for _, e := range entries {
			if info, err := e.Info(); err == nil && strings.HasSuffix(e.Name(), ".jsonl") {
				get(strings.TrimSuffix(e.Name(), ".jsonl")).Activity = info.Size()
			}
		}
	}
	for _, p := range seen {
		r.Projects = append(r.Projects, *p)
	}
	sort.Slice(r.Projects, func(i, j int) bool {
		return r.Projects[i].Checkpoints+r.Projects[i].Sessions > r.Projects[j].Checkpoints+r.Projects[j].Sessions
	})
	return r
}

// removeOldCheckpoints deletes undo backups older than days (all if days <= 0).
func (a *App) removeOldCheckpoints(projectID string, days int) (int64, int) {
	base := filepath.Join(a.dataDir, "checkpoints")
	if projectID != "" {
		base = filepath.Join(base, projectID)
	}
	cutoff := time.Now().AddDate(0, 0, -days)
	var freed int64
	removed := 0
	// Layout: checkpoints/<project>/<session>/<turn>/manifest.json
	_ = filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() != "manifest.json" {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if days <= 0 || info.ModTime().Before(cutoff) {
			turn := filepath.Dir(p)
			size, _ := dirSize(turn)
			if os.RemoveAll(turn) == nil {
				freed += size
				removed++
			}
		}
		return nil
	})
	// Whole-project snapshots: drop old ones, then stored contents nothing uses.
	_ = filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() || d.Name() != "snap" {
			return nil
		}
		before, _ := dirSize(p)
		entries, _ := os.ReadDir(p)
		dropped := 0
		for _, e := range entries {
			if !strings.HasPrefix(e.Name(), "turn-") {
				continue
			}
			if info, err := e.Info(); err == nil && (days <= 0 || info.ModTime().Before(cutoff)) {
				if os.Remove(filepath.Join(p, e.Name())) == nil {
					dropped++
				}
			}
		}
		if dropped > 0 {
			gcSnapshots(p)
			after, _ := dirSize(p)
			freed += before - after
			removed += dropped
		}
		return filepath.SkipDir
	})
	removeEmptyDirs(base)
	return freed, removed
}

func removeEmptyDirs(root string) {
	var dirs []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() && p != root {
			dirs = append(dirs, p)
		}
		return nil
	})
	sort.Slice(dirs, func(i, j int) bool { return len(dirs[i]) > len(dirs[j]) })
	for _, d := range dirs {
		_ = os.Remove(d) // only succeeds when empty
	}
}

func (a *App) storageClean(what, projectID string) (any, error) {
	if projectID != "" && !chatIDRe.MatchString(projectID) {
		return nil, errors.New("bad project")
	}
	var freed int64
	switch what {
	case "checkpoints-old":
		f, n := a.removeOldCheckpoints(projectID, 7)
		freed = f
		a.jobs.log("info", "Removed %d undo backups older than a week (%s)", n, humanBytes(f))
	case "checkpoints-all":
		f, n := a.removeOldCheckpoints(projectID, 0)
		freed = f
		a.jobs.log("info", "Removed %d undo backups (%s)", n, humanBytes(f))
	case "sessions-old":
		cutoff := time.Now().AddDate(0, 0, -90)
		dir := filepath.Join(a.dataDir, "sessions")
		_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".json") {
				return nil
			}
			if info, err := d.Info(); err == nil && info.ModTime().Before(cutoff) {
				pid := filepath.Base(filepath.Dir(p))
				sid := strings.TrimSuffix(d.Name(), ".json")
				cp, _ := dirSize(filepath.Join(a.dataDir, "checkpoints", pid, sid))
				if a.deleteSession(pid, sid) == nil {
					freed += info.Size() + cp
				}
			}
			return nil
		})
	case "manual-backups":
		freed, _ = dirSize(filepath.Join(a.dataDir, "manual-backups"))
		_ = os.RemoveAll(filepath.Join(a.dataDir, "manual-backups"))
	case "activity":
		f := filepath.Join(a.dataDir, "activity")
		if projectID != "" {
			f = a.activityFile(projectID)
			if info, err := os.Stat(f); err == nil {
				freed = info.Size()
			}
		} else {
			freed, _ = dirSize(f)
		}
		activityMu.Lock()
		_ = os.RemoveAll(f)
		activityMu.Unlock()
	case "opencode-window":
		if webSessionCount() > 0 {
			return nil, errors.New("close the OpenCode window first")
		}
		freed, _ = dirSize(filepath.Join(a.dataDir, "opencode-window"))
		_ = os.RemoveAll(filepath.Join(a.dataDir, "opencode-window"))
	case "removed-projects":
		// Data left behind by projects that are no longer in the list.
		keep := map[string]bool{}
		for _, p := range a.cfg.get().Projects {
			keep[p.ID] = true
		}
		for _, sub := range []string{"checkpoints", "sessions", "manual-backups"} {
			entries, _ := os.ReadDir(filepath.Join(a.dataDir, sub))
			for _, e := range entries {
				if e.IsDir() && !keep[e.Name()] {
					sz, _ := dirSize(filepath.Join(a.dataDir, sub, e.Name()))
					if os.RemoveAll(filepath.Join(a.dataDir, sub, e.Name())) == nil {
						freed += sz
					}
				}
			}
		}
		entries, _ := os.ReadDir(filepath.Join(a.dataDir, "activity"))
		for _, e := range entries {
			if id := strings.TrimSuffix(e.Name(), ".jsonl"); !keep[id] {
				if info, err := e.Info(); err == nil {
					freed += info.Size()
				}
				_ = os.Remove(filepath.Join(a.dataDir, "activity", e.Name()))
			}
		}
	default:
		return nil, errors.New("unknown cleanup")
	}
	return map[string]any{"freed": freed, "freedText": humanBytes(freed)}, nil
}

// autoCleanup removes undo backups older than the chosen number of days,
// at startup and once a day.
func (a *App) autoCleanup() {
	for {
		if d := a.undoDays(); d > 0 {
			if f, n := a.removeOldCheckpoints("", d); n > 0 {
				a.jobs.log("info", "Cleaned up %d undo backups older than %d days (%s)", n, d, humanBytes(f))
			}
		}
		select {
		case <-a.quit:
			return
		case <-time.After(24 * time.Hour):
		}
	}
}
