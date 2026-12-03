package main

// Saved assistant sessions and undo checkpoints.
//
// Every message you send starts a "turn". Before the assistant changes a file
// for the first time in a turn, the original is copied into the session's
// checkpoint folder (or noted as "didn't exist"). Undoing a turn puts every
// file it touched back the way it was, newest turn first.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type TurnInfo struct {
	N      int      `json:"n"`
	ItemID string   `json:"itemId"` // the user message that started it
	Files  []string `json:"files"`  // files changed (relative)
	Undone bool     `json:"undone"`
}

type savedSession struct {
	ID       string      `json:"id"`
	Title    string      `json:"title"`
	Created  time.Time   `json:"created"`
	Updated  time.Time   `json:"updated"`
	Model    string      `json:"model"`
	Approval string      `json:"approval"`
	Msgs     []agentMsg  `json:"msgs"`
	Items    []AgentItem `json:"items"`
	Turns    []TurnInfo  `json:"turns"`
	Seq      int         `json:"seq"`
}

type SessionSummary struct {
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	Updated time.Time `json:"updated"`
	Changes int       `json:"changes"`
}

func (a *App) sessionDir(projectID string) string {
	return filepath.Join(a.dataDir, "sessions", projectID)
}

func (a *App) checkpointDir(projectID, sessionID string, turn int) string {
	return filepath.Join(a.dataDir, "checkpoints", projectID, sessionID, fmt.Sprint(turn))
}

// saveSession writes the session to disk (call without s.mu held).
func (a *App) saveSession(s *agentSession) {
	s.mu.Lock()
	if len(s.items) == 0 {
		s.mu.Unlock()
		return
	}
	ss := savedSession{ID: s.id, Title: s.title, Created: s.created, Updated: time.Now(), Model: s.model, Approval: s.approval,
		Msgs: s.msgs, Items: s.items, Turns: s.turns, Seq: s.seq}
	pid := s.projectID
	s.mu.Unlock()
	b, err := json.Marshal(ss)
	if err != nil {
		return
	}
	dir := a.sessionDir(pid)
	_ = os.MkdirAll(dir, 0o755)
	tmp := filepath.Join(dir, ss.ID+".json.tmp")
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, filepath.Join(dir, ss.ID+".json"))
	}
}

func (a *App) listSessions(projectID string) []SessionSummary {
	out := []SessionSummary{}
	entries, _ := os.ReadDir(a.sessionDir(projectID))
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(a.sessionDir(projectID), e.Name()))
		if err != nil {
			continue
		}
		var ss savedSession
		if json.Unmarshal(b, &ss) != nil {
			continue
		}
		n := 0
		for _, t := range ss.Turns {
			if !t.Undone {
				n += len(t.Files)
			}
		}
		out = append(out, SessionSummary{ID: ss.ID, Title: ss.Title, Updated: ss.Updated, Changes: n})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Updated.After(out[j].Updated) })
	return out
}

func (a *App) loadSession(projectID, sessionID string) (*agentSession, error) {
	if !chatIDRe.MatchString(sessionID) {
		return nil, errors.New("bad session")
	}
	b, err := os.ReadFile(filepath.Join(a.sessionDir(projectID), sessionID+".json"))
	if err != nil {
		return nil, errors.New("session not found")
	}
	var ss savedSession
	if err := json.Unmarshal(b, &ss); err != nil {
		return nil, err
	}
	p := a.project(projectID)
	if p == nil {
		return nil, errors.New("project not found")
	}
	s := &agentSession{projectID: projectID, root: p.Path, id: ss.ID, title: ss.Title, created: ss.Created, model: ss.Model,
		approval: ss.Approval, msgs: ss.Msgs, items: ss.Items, turns: ss.Turns, seq: ss.Seq, pending: map[string]chan bool{}}
	if s.approval == "" {
		s.approval = "ask"
	}
	// Anything that was mid-way when the app closed is no longer running.
	for i := range s.items {
		if s.items[i].Status == "running" || s.items[i].Status == "pending" {
			s.items[i].Status = "rejected"
		}
	}
	return s, nil
}

func (a *App) deleteSession(projectID, sessionID string) error {
	if !chatIDRe.MatchString(sessionID) {
		return errors.New("bad session")
	}
	_ = os.RemoveAll(filepath.Join(a.dataDir, "checkpoints", projectID, sessionID))
	return os.Remove(filepath.Join(a.sessionDir(projectID), sessionID+".json"))
}

func newSession(projectID, root string) *agentSession {
	return &agentSession{projectID: projectID, root: root, id: newToken(), created: time.Now(), approval: "ask", pending: map[string]chan bool{}}
}

// beginTurn records a new turn for the user message itemID.
func (s *agentSession) beginTurn(itemID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.turn = len(s.turns) + 1
	s.turns = append(s.turns, TurnInfo{N: s.turn, ItemID: itemID})
}

// checkpoint backs up a file before the first change to it in this turn.
func (a *App) checkpoint(s *agentSession, rel, full string) error {
	s.mu.Lock()
	if s.turn == 0 || s.turn > len(s.turns) {
		s.mu.Unlock()
		return nil
	}
	t := &s.turns[s.turn-1]
	for _, f := range t.Files {
		if f == rel {
			s.mu.Unlock()
			return nil
		}
	}
	dir := a.checkpointDir(s.projectID, s.id, t.N)
	s.mu.Unlock()

	manifest := map[string]bool{}
	mpath := filepath.Join(dir, "manifest.json")
	if b, err := os.ReadFile(mpath); err == nil {
		_ = json.Unmarshal(b, &manifest)
	}
	if _, err := os.Stat(full); err == nil {
		dst := filepath.Join(dir, "files", filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := copyFile(full, dst); err != nil {
			return fmt.Errorf("couldn't make a backup before changing %s: %v", rel, err)
		}
		manifest[rel] = true
	} else {
		manifest[rel] = false
	}
	_ = os.MkdirAll(dir, 0o755)
	b, _ := json.Marshal(manifest)
	if err := os.WriteFile(mpath, b, 0o600); err != nil {
		return err
	}
	s.mu.Lock()
	t = &s.turns[s.turn-1]
	t.Files = append(t.Files, rel)
	s.version++
	s.mu.Unlock()
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// undoFrom restores every file changed in turn `from` and later.
func (a *App) undoFrom(s *agentSession, from int) ([]string, error) {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return nil, errors.New("press Stop first")
	}
	turns := append([]TurnInfo{}, s.turns...)
	root, pid, sid := s.root, s.projectID, s.id
	s.mu.Unlock()

	// Preferred: put the whole project back to the snapshot taken before
	// the earliest turn being undone (covers changes made by commands too).
	snapTurn := 0
	for _, t := range turns {
		if t.N >= from && !t.Undone {
			snapTurn = t.N
			break
		}
	}
	if snapTurn > 0 {
		dir := a.snapDir(pid, sid)
		if restored, problems, err := a.restoreSnapshot(root, pid, dir, snapTurn); err == nil {
			s.mu.Lock()
			for j := range s.turns {
				if s.turns[j].N >= from {
					s.turns[j].Undone = true
				}
			}
			s.mu.Unlock()
			if len(restored) > 0 {
				list := strings.Join(restored, ", ")
				s.mu.Lock()
				s.msgs = append(s.msgs, agentMsg{Role: "user", Content: "(The user undid your recent work. The project is back to how it was before; these files changed back: " + list + ". Re-read files before making new changes.)"})
				s.mu.Unlock()
				s.add(AgentItem{Kind: "info", Text: "Put the project back to how it was. Restored: " + list})
				a.logActivity(pid, ActivityEntry{Kind: "undo", Text: "Undid changes to " + list, Session: sid})
			}
			a.saveSession(s)
			if len(problems) > 0 {
				return restored, fmt.Errorf("couldn't restore: %s (is a program using them?)", strings.Join(problems, ", "))
			}
			return restored, nil
		}
		// No usable snapshot (older session, or project too big): fall back
		// to the per-file backups below.
	}

	var restored []string
	var problems []string
	expired := false
	for i := len(turns) - 1; i >= 0; i-- {
		t := turns[i]
		if t.N < from || t.Undone || len(t.Files) == 0 {
			continue
		}
		dir := a.checkpointDir(pid, sid, t.N)
		manifest := map[string]bool{}
		b, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
		if err != nil {
			expired = true
		} else {
			_ = json.Unmarshal(b, &manifest)
		}
		for _, rel := range t.Files {
			full, err := safeJoin(root, rel)
			if err != nil {
				continue
			}
			existed, known := manifest[rel]
			switch {
			case !known:
				problems = append(problems, rel)
			case existed:
				if err := os.MkdirAll(filepath.Dir(full), 0o755); err == nil {
					if err := copyFile(filepath.Join(dir, "files", filepath.FromSlash(rel)), full); err != nil {
						problems = append(problems, rel)
						continue
					}
				}
				restored = append(restored, rel)
			default:
				if err := os.Remove(full); err != nil && !os.IsNotExist(err) {
					problems = append(problems, rel)
					continue
				}
				restored = append(restored, rel)
			}
		}
		s.mu.Lock()
		for j := range s.turns {
			if s.turns[j].N == t.N {
				s.turns[j].Undone = true
			}
		}
		s.mu.Unlock()
	}
	restored = uniq(restored)
	if len(restored) > 0 {
		note := "(The user undid your recent changes. These files are back to how they were before: " + strings.Join(restored, ", ") + ". Re-read them before making new changes.)"
		s.mu.Lock()
		s.msgs = append(s.msgs, agentMsg{Role: "user", Content: note})
		s.mu.Unlock()
		s.add(AgentItem{Kind: "info", Text: "Undid changes to " + strings.Join(restored, ", ") + ". Commands the assistant ran can't be undone."})
		a.logActivity(pid, ActivityEntry{Kind: "undo", Text: "Undid changes to " + strings.Join(restored, ", "), Session: sid})
	}
	a.saveSession(s)
	if len(problems) > 0 {
		if expired {
			return restored, fmt.Errorf("the backups for some of these changes were cleaned up (old undo backups are removed after a while; see Storage), so these couldn't be restored: %s", strings.Join(uniq(problems), ", "))
		}
		return restored, fmt.Errorf("couldn't restore: %s", strings.Join(uniq(problems), ", "))
	}
	return restored, nil
}

func uniq(xs []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, x := range xs {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}
