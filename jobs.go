package main

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// Job is a long-running task shown in the UI with a progress bar.
type Job struct {
	ID       string    `json:"id"`
	Kind     string    `json:"kind"`
	Title    string    `json:"title"`
	Key      string    `json:"key,omitempty"` // e.g. model name, to show progress inline
	Status   string    `json:"status"`        // running | done | error | cancelled
	Progress float64   `json:"progress"`      // 0..1, -1 = unknown
	Detail   string    `json:"detail"`
	Error    string    `json:"error,omitempty"`
	Started  time.Time `json:"started"`
	Finished time.Time `json:"finished,omitempty"`
	Result   any       `json:"result,omitempty"`
	cancel   func()
}

type LogLine struct {
	Time  time.Time `json:"time"`
	Level string    `json:"level"`
	Text  string    `json:"text"`
}

type jobManager struct {
	mu     sync.Mutex
	jobs   map[string]*Job
	seq    int
	logs   []LogLine
	notify func(title, msg string) // tray balloon, may be nil
}

func newJobManager() *jobManager {
	return &jobManager{jobs: map[string]*Job{}}
}

func (m *jobManager) log(level, format string, a ...any) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.logs = append(m.logs, LogLine{Time: time.Now(), Level: level, Text: fmt.Sprintf(format, a...)})
	if len(m.logs) > 500 {
		m.logs = m.logs[len(m.logs)-500:]
	}
}

func (m *jobManager) logsCopy() []LogLine {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]LogLine(nil), m.logs...)
}

// running returns an active job with the same kind+key, if any.
func (m *jobManager) running(kind, key string) *Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, j := range m.jobs {
		if j.Kind == kind && j.Key == key && j.Status == "running" {
			return j
		}
	}
	return nil
}

// start runs fn in the background. fn reports progress through the handle.
func (m *jobManager) start(kind, key, title string, fn func(h *jobHandle) error) *Job {
	if j := m.running(kind, key); j != nil {
		return j
	}
	m.mu.Lock()
	m.seq++
	j := &Job{ID: fmt.Sprintf("j%d", m.seq), Kind: kind, Key: key, Title: title, Status: "running", Progress: -1, Started: time.Now()}
	m.jobs[j.ID] = j
	m.mu.Unlock()
	h := &jobHandle{m: m, j: j, stop: make(chan struct{})}
	j.cancel = func() {
		select {
		case <-h.stop:
		default:
			close(h.stop)
		}
	}
	m.log("info", "Started: %s", title)
	go func() {
		err := func() (err error) {
			defer func() {
				if r := recover(); r != nil {
					err = fmt.Errorf("unexpected problem: %v", r)
				}
			}()
			return fn(h)
		}()
		m.mu.Lock()
		j.Finished = time.Now()
		switch {
		case h.cancelled():
			j.Status = "cancelled"
			j.Detail = "Cancelled"
		case err != nil:
			j.Status = "error"
			j.Error = err.Error()
		default:
			j.Status = "done"
			j.Progress = 1
		}
		status, title, jerr := j.Status, j.Title, j.Error
		notify := m.notify
		m.mu.Unlock()
		switch status {
		case "error":
			m.log("error", "%s failed: %s", title, jerr)
			if notify != nil {
				notify("Couldn't finish: "+title, firstLine(jerr)+" (open the app for details)")
			}
		case "done":
			m.log("ok", "Finished: %s", title)
			if notify != nil && time.Since(j.Started) > 20*time.Second {
				notify("Done", title)
			}
		default:
			m.log("info", "Cancelled: %s", title)
		}
	}()
	return j
}

func (m *jobManager) cancel(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if j, ok := m.jobs[id]; ok && j.Status == "running" && j.cancel != nil {
		j.cancel()
		return true
	}
	return false
}

// list returns running jobs plus recently finished ones.
func (m *jobManager) list() []Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Job{}
	for id, j := range m.jobs {
		if j.Status != "running" && time.Since(j.Finished) > 10*time.Minute {
			delete(m.jobs, id)
			continue
		}
		c := *j
		c.cancel = nil
		out = append(out, c)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Started.After(out[b].Started) })
	return out
}

type jobHandle struct {
	m    *jobManager
	j    *Job
	stop chan struct{}
}

func (h *jobHandle) set(progress float64, detail string) {
	h.m.mu.Lock()
	h.j.Progress = progress
	h.j.Detail = detail
	h.m.mu.Unlock()
}

func (h *jobHandle) setResult(r any) {
	h.m.mu.Lock()
	h.j.Result = r
	h.m.mu.Unlock()
}

func (h *jobHandle) cancelled() bool {
	select {
	case <-h.stop:
		return true
	default:
		return false
	}
}

func (h *jobHandle) logf(format string, a ...any) { h.m.log("info", format, a...) }

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}
