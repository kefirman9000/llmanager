package main

// Per-project activity log: one line per thing that happened (a file the
// assistant changed, a command it ran, a run, an undo...). Stored as JSON
// lines in the app's data folder, so it survives restarts.

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

type ActivityEntry struct {
	Time    time.Time `json:"time"`
	Kind    string    `json:"kind"` // create | edit | command | blocked | run | undo | save | session | protect
	Text    string    `json:"text"`
	Path    string    `json:"path,omitempty"`
	Session string    `json:"session,omitempty"`
	Detail  string    `json:"detail,omitempty"`
}

var activityMu sync.Mutex

func (a *App) activityFile(projectID string) string {
	return filepath.Join(a.dataDir, "activity", projectID+".jsonl")
}

func (a *App) logActivity(projectID string, e ActivityEntry) {
	if projectID == "" {
		return
	}
	if e.Time.IsZero() {
		e.Time = time.Now()
	}
	if len(e.Detail) > 4000 {
		e.Detail = e.Detail[:4000] + "\n…"
	}
	b, err := json.Marshal(e)
	if err != nil {
		return
	}
	activityMu.Lock()
	defer activityMu.Unlock()
	f := a.activityFile(projectID)
	_ = os.MkdirAll(filepath.Dir(f), 0o755)
	// Keep the file from growing forever: trim to the newest ~4 MB.
	if st, err := os.Stat(f); err == nil && st.Size() > 8<<20 {
		if data, err := os.ReadFile(f); err == nil {
			cut := len(data) - 4<<20
			for cut < len(data) && data[cut] != '\n' {
				cut++
			}
			_ = os.WriteFile(f, data[cut+1:], 0o600)
		}
	}
	fh, err := os.OpenFile(f, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer fh.Close()
	_, _ = fh.Write(append(b, '\n'))
}

// readActivity returns the newest entries first (up to limit).
func (a *App) readActivity(projectID string, limit int) []ActivityEntry {
	activityMu.Lock()
	defer activityMu.Unlock()
	out := []ActivityEntry{}
	fh, err := os.Open(a.activityFile(projectID))
	if err != nil {
		return out
	}
	defer fh.Close()
	sc := bufio.NewScanner(fh)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		var e ActivityEntry
		if json.Unmarshal(sc.Bytes(), &e) == nil {
			out = append(out, e)
		}
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}
