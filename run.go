package main

// The Run button: start the project the way it's meant to be started
// (python main.py, npm run dev, ...), show its output live, stop it, and
// spot web addresses it prints so the page can be opened.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

type runProc struct {
	mu       sync.Mutex
	cmd      *exec.Cmd
	group    *procGroup // the command and everything it starts
	command  string
	out      []byte
	running  bool
	exitCode int
	started  time.Time
	ended    time.Time
	seq      int
	cancel   context.CancelFunc
}

var (
	runMu    sync.Mutex
	runProcs = map[string]*runProc{}
)

type RunState struct {
	Command   string   `json:"command"`
	Suggested []string `json:"suggested"`
	Running   bool     `json:"running"`
	Output    string   `json:"output"`
	ExitCode  int      `json:"exitCode"`
	Started   int64    `json:"started"`
	Ended     int64    `json:"ended"`
	URLs      []string `json:"urls"`
	Seq       int      `json:"seq"`
	Preview   string   `json:"preview,omitempty"` // static page preview
}

func (r *runProc) Write(p []byte) (int, error) {
	r.mu.Lock()
	r.out = append(r.out, p...)
	if len(r.out) > 300_000 {
		r.out = append([]byte("…(earlier output cut)\n"), r.out[len(r.out)-250_000:]...)
	}
	r.seq++
	r.mu.Unlock()
	return len(p), nil
}

var urlRe = regexp.MustCompile(`https?://(?:localhost|127\.0\.0\.1|0\.0\.0\.0|\[::1?\])(?::\d+)?[^\s"'<>\x1b]*`)
var ansiRe = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)

// suggestRun guesses how to run a project from the files in it.
func suggestRun(root string) []string {
	var out []string
	has := func(n string) bool { _, err := os.Stat(filepath.Join(root, n)); return err == nil }
	py := "python3"
	if runtime.GOOS == "windows" {
		py = "python"
	}
	if has("package.json") {
		var pkg struct {
			Scripts map[string]string `json:"scripts"`
		}
		if b, err := os.ReadFile(filepath.Join(root, "package.json")); err == nil && json.Unmarshal(b, &pkg) == nil {
			for _, k := range []string{"dev", "start", "serve", "test"} {
				if _, ok := pkg.Scripts[k]; ok {
					if k == "start" || k == "test" {
						out = append(out, "npm "+k)
					} else {
						out = append(out, "npm run "+k)
					}
				}
			}
		}
		if len(out) == 0 {
			out = append(out, "node index.js")
		}
	}
	for _, f := range []string{"main.py", "app.py", "run.py", "manage.py", "server.py"} {
		if has(f) {
			if f == "manage.py" {
				out = append(out, py+" manage.py runserver")
			} else {
				out = append(out, py+" "+f)
			}
		}
	}
	if has("go.mod") {
		out = append(out, "go run .")
	}
	if has("Cargo.toml") {
		out = append(out, "cargo run")
	}
	if has("pom.xml") {
		out = append(out, "mvn -q compile exec:java")
	}
	if len(out) == 0 {
		// A lone script?
		entries, _ := os.ReadDir(root)
		var scripts []string
		for _, e := range entries {
			n := e.Name()
			switch strings.ToLower(filepath.Ext(n)) {
			case ".py":
				scripts = append(scripts, py+" "+quoteArg(n))
			case ".js":
				scripts = append(scripts, "node "+quoteArg(n))
			case ".bat", ".cmd":
				if runtime.GOOS == "windows" {
					scripts = append(scripts, quoteArg(n))
				}
			case ".sh":
				if runtime.GOOS != "windows" {
					scripts = append(scripts, "sh "+quoteArg(n))
				}
			}
		}
		sort.Strings(scripts)
		out = append(out, scripts...)
	}
	return uniq(out)
}

func quoteArg(s string) string {
	if strings.ContainsAny(s, " &()") {
		return `"` + s + `"`
	}
	return s
}

func (a *App) runState(projectID string) (*RunState, error) {
	p := a.project(projectID)
	if p == nil {
		return nil, errors.New("project not found")
	}
	st := &RunState{Command: p.RunCommand, Suggested: suggestRun(p.Path), URLs: []string{}}
	if _, err := os.Stat(filepath.Join(p.Path, "index.html")); err == nil {
		st.Preview = a.previewURL(projectID, "index.html")
	}
	runMu.Lock()
	r := runProcs[projectID]
	runMu.Unlock()
	if r != nil {
		r.mu.Lock()
		st.Running, st.ExitCode, st.Seq = r.running, r.exitCode, r.seq
		st.Output = ansiRe.ReplaceAllString(string(r.out), "")
		st.Started = r.started.UnixMilli()
		if !r.ended.IsZero() {
			st.Ended = r.ended.UnixMilli()
		}
		if st.Command == "" {
			st.Command = r.command
		}
		r.mu.Unlock()
		for _, u := range urlRe.FindAllString(st.Output, -1) {
			u = strings.TrimRight(strings.Replace(u, "0.0.0.0", "localhost", 1), ".,);")
			st.URLs = append(st.URLs, u)
		}
		st.URLs = uniq(st.URLs)
	}
	if st.Command == "" && len(st.Suggested) > 0 {
		st.Command = st.Suggested[0]
	}
	return st, nil
}

type confirmErr struct{ reason, level string }

func (e *confirmErr) Error() string { return e.reason }

func (a *App) runStart(projectID, command string, confirmed bool) error {
	p := a.project(projectID)
	if p == nil {
		return errors.New("project not found")
	}
	command = strings.TrimSpace(command)
	if command == "" {
		return errors.New("tell me how to run this project first (for example: python main.py)")
	}
	level := normIsolation(p.Isolation)
	risk := classifyCommandAt(command, p.Path, level)
	if risk.Level == "block" && level == isoLocked {
		return errors.New(risk.Reason + " Change this under 🔒 Safety if you really need it.")
	}
	if !confirmed && (risk.Level == "block" || risk.Level == "danger") {
		return &confirmErr{reason: risk.Reason, level: risk.Level}
	}
	_ = a.runStop(projectID)
	_ = a.cfg.update(func(c *Config) {
		for i := range c.Projects {
			if c.Projects[i].ID == projectID {
				c.Projects[i].RunCommand = command
			}
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	pre := prepareCommand(ctx, p.Path, command, level)
	// The project's containment applies; output is unbuffered, without colours.
	c, note := a.projectCommand(p.Path, command)
	r := &runProc{cmd: c, command: command, running: true, started: time.Now(), cancel: cancel}
	fmt.Fprintf(r, "%s%s> %s\n", pre, note, command)
	c.Stdout, c.Stderr = r, r
	c.WaitDelay = 3 * time.Second
	g, err := startGrouped(c)
	if err != nil {
		cancel()
		return fmt.Errorf("couldn't run that: %v", err)
	}
	r.group = g
	runMu.Lock()
	runProcs[projectID] = r
	runMu.Unlock()
	a.jobs.log("info", "Running %q in %s", command, p.Name)
	a.logActivity(projectID, ActivityEntry{Kind: "run", Text: "You ran: " + firstLine(command)})
	go func() {
		err := c.Wait()
		r.mu.Lock()
		r.running = false
		r.ended = time.Now()
		r.exitCode = 0
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			r.exitCode = ee.ExitCode()
		} else if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
			r.exitCode = -1
		}
		code := r.exitCode
		r.seq++
		r.mu.Unlock()
		if code == 0 {
			fmt.Fprintf(r, "\n(finished)\n")
		} else if ctx.Err() != nil {
			fmt.Fprintf(r, "\n(stopped)\n")
		} else {
			fmt.Fprintf(r, "\n(exited with code %d)\n", code)
		}
		cancel()
	}()
	return nil
}

func (a *App) runStop(projectID string) error {
	runMu.Lock()
	r := runProcs[projectID]
	runMu.Unlock()
	if r == nil {
		return nil
	}
	r.mu.Lock()
	running := r.running
	r.mu.Unlock()
	if r.cmd.Process != nil {
		if running {
			r.cancel()
		}
		// Also stops anything it left running after it finished.
		r.group.Close()
	}
	return nil
}

func stopAllRuns() {
	runMu.Lock()
	defer runMu.Unlock()
	for _, r := range runProcs {
		r.mu.Lock()
		r.group.Close()
		r.mu.Unlock()
	}
}
