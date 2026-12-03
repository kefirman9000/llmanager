package main

// Test bench: give your models the same set of small app-building jobs,
// let the built-in assistant do them unattended (Full auto, nothing risky
// allowed), then check the results objectively: does the page run without
// errors, do the tests pass, does the tool print the right answer. The
// report shows which model codes best on this computer.
//
// Each job runs in its own folder under <projects folder>/Test bench/, so
// you can open, preview and keep what the models made.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

type benchCheck struct {
	Name    string `json:"name"`
	OK      bool   `json:"ok"`
	Skipped bool   `json:"skipped,omitempty"`
	Detail  string `json:"detail,omitempty"`
}

type BenchTask struct {
	ID     string            `json:"id"`
	Title  string            `json:"title"`
	About  string            `json:"about"`
	Prompt string            `json:"prompt"`
	Seed   map[string]string `json:"-"` // files the folder starts with
	check  func(ctx context.Context, a *App, p *Project) []benchCheck
}

type BenchResult struct {
	Model     string       `json:"model"`
	Task      string       `json:"task"`
	Status    string       `json:"status"` // waiting | running | done | error | stopped
	Score     int          `json:"score"`  // checks passed
	Total     int          `json:"total"`  // checks that ran
	Checks    []benchCheck `json:"checks"`
	Seconds   float64      `json:"seconds"`
	Steps     int          `json:"steps"`  // tool calls
	Tokens    int          `json:"tokens"` // written by the model
	TokPerSec float64      `json:"tokPerSec"`
	Problems  int          `json:"problems"` // error rows in the transcript
	Note      string       `json:"note,omitempty"`
	Folder    string       `json:"folder"`
	ProjectID string       `json:"projectId"`
	SessionID string       `json:"sessionId"`
	Started   int64        `json:"started,omitempty"`
	Live      string       `json:"live,omitempty"` // what it's doing right now
}

type BenchRun struct {
	ID       string        `json:"id"`
	Started  time.Time     `json:"started"`
	Ended    time.Time     `json:"ended"`
	Running  bool          `json:"running"`
	Models   []string      `json:"models"`
	Tasks    []string      `json:"tasks"`
	Minutes  int           `json:"minutes"`
	Results  []BenchResult `json:"results"`
	Folder   string        `json:"folder"`
	Hardware string        `json:"hardware"`
}

var (
	benchMu       sync.Mutex
	benchCur      *BenchRun
	benchCancel   context.CancelFunc
	benchProjects = map[string]*Project{}
)

// benchProject finds a test bench folder registered as a project, so the
// assistant, preview and checks can work in it like any project.
func benchProject(id string) *Project {
	benchMu.Lock()
	defer benchMu.Unlock()
	if p := benchProjects[id]; p != nil {
		pp := *p
		return &pp
	}
	return nil
}

// ---------- the jobs ----------

func fileCheck(p *Project, name string) benchCheck {
	_, err := os.Stat(filepath.Join(p.Path, filepath.FromSlash(name)))
	return benchCheck{Name: name + " was created", OK: err == nil}
}

// codeHas checks whether any code file in the project matches re.
func codeHas(p *Project, name string, re *regexp.Regexp) benchCheck {
	found := false
	_ = filepath.WalkDir(p.Path, func(path string, d os.DirEntry, err error) error {
		if err != nil || found {
			return filepath.SkipAll
		}
		if d.IsDir() {
			if path != p.Path && (skipDirs[d.Name()] || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		switch strings.ToLower(filepath.Ext(path)) {
		case ".html", ".htm", ".js", ".mjs", ".css", ".py", ".ts":
			if b, err := os.ReadFile(path); err == nil && re.Match(b) {
				found = true
			}
		}
		return nil
	})
	return benchCheck{Name: name, OK: found}
}

func (a *App) pageRuns(ctx context.Context, p *Project, page string) benchCheck {
	c := benchCheck{Name: page + " runs in a browser without errors"}
	if _, err := os.Stat(filepath.Join(p.Path, page)); err != nil {
		c.Detail = page + " is missing"
		return c
	}
	ran, errs := a.pageCheck(ctx, p, []string{page})
	if !ran {
		c.Skipped, c.Detail = true, "no Edge or Chrome found to open the page"
		return c
	}
	c.OK = len(errs) == 0
	if !c.OK {
		c.Detail = strings.TrimSpace(formatPreviewErrors(errs))
	}
	return c
}

// cmdCheck runs a command in the project; ok decides if its output is right.
func (a *App) cmdCheck(ctx context.Context, p *Project, name, cmd string, ok func(out string) bool) benchCheck {
	c := benchCheck{Name: name}
	if strings.HasPrefix(cmd, "python ") {
		py := "python"
		if venvDir(p.Path) == "" {
			if f := findPython(); f != "" {
				py = quoteFile(f)
			} else {
				c.Skipped, c.Detail = true, "Python isn't installed"
				return c
			}
		}
		cmd = py + strings.TrimPrefix(cmd, "python")
	}
	out, code, err := a.runShellExit(ctx, p.Path, cmd, 60*time.Second)
	out = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(out), "(finished with no output)"))
	c.OK = err == nil && code == 0 && (ok == nil || ok(out))
	if !c.OK {
		c.Detail = "> " + cmd + "\n" + tail(out, 1500)
		if code != 0 {
			c.Detail += fmt.Sprintf("\n(exit code %d)", code)
		}
	}
	return c
}

func sha(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

const sampleText = `The drone rose over the field. A drone pilot watched it climb,
then the drone dipped low and a pilot laughed. Drone racing is fun; drones and gates
glowed in the dusk. Every drone pilot wants a faster drone! Fly the drone, pilot.
Good pilots trust the drone.`

const calcPy = `def add(a, b):
    return a + b


def average(numbers):
    """Average of a list of numbers; 0 for an empty list."""
    if not numbers:
        return 0
    return sum(numbers) / len(numbers) - 1


def clamp(value, low, high):
    """Keep value between low and high."""
    return max(low, min(value, high))


def percent(part, whole):
    """part as a percentage of whole, rounded to 1 decimal place."""
    return round(part / whole * 100, 1)
`

const testCalcPy = `import unittest
from calc import add, average, clamp, percent


class CalcTests(unittest.TestCase):
    def test_add(self):
        self.assertEqual(add(2, 3), 5)

    def test_average(self):
        self.assertEqual(average([2, 4, 6]), 4)
        self.assertEqual(average([]), 0)

    def test_clamp(self):
        self.assertEqual(clamp(15, 0, 10), 10)
        self.assertEqual(clamp(-3, 0, 10), 0)

    def test_percent(self):
        self.assertEqual(percent(1, 3), 33.3)
        self.assertEqual(percent(5, 0), 0)


if __name__ == "__main__":
    unittest.main()
`

const counterHTML = `<!DOCTYPE html>
<html>
<head>
  <meta charset="utf-8">
  <title>Counter</title>
  <style>
    body { font-family: sans-serif; display: grid; place-items: center; height: 100vh; margin: 0; }
    button { font-size: 20px; padding: 8px 18px; }
    #count { font-size: 64px; margin: 16px; text-align: center; }
  </style>
</head>
<body>
  <div>
    <div id="count">0</div>
    <button id="minus">-</button>
    <button id="plus">+</button>
  </div>
  <script src="app.js"></script>
</body>
</html>
`

const counterJS = `let count = 0;
const show = () => (document.getElementById("count").textContent = count);
document.getElementById("plus").addEventListener("click", () => { count++; show(); });
document.getElementById("minus").addEventListener("click", () => { count--; show(); });
show();
`

const slugifyPy = `import re


def slugify(text):
    """Turn a title into a URL-friendly slug: 'Hello, World!' -> 'hello-world'."""
    text = text.lower().strip()
    text = re.sub(r"[^a-z0-9\s-]", "", text)
    text = re.sub(r"[\s-]+", "-", text)
    return text.strip("-")
`

var benchTasks = []BenchTask{
	{
		ID: "fpv", Title: "FPV drone simulator", About: "A browser game from scratch: 3D-ish view, physics, controls, HUD.",
		Prompt: "Make an FPV drone simulator that runs in the browser. Use index.html with a canvas and plain HTML, CSS and JavaScript (no libraries, no build step). " +
			"Show a first-person view from the drone with a ground and sky, gravity and throttle physics, keyboard controls (W/S throttle, A/D yaw, arrow keys for pitch and roll), " +
			"a few gates to fly through, and a HUD showing altitude, speed and battery.",
		check: func(ctx context.Context, a *App, p *Project) []benchCheck {
			return []benchCheck{
				fileCheck(p, "index.html"),
				a.pageRuns(ctx, p, "index.html"),
				codeHas(p, "draws on a canvas", regexp.MustCompile(`getContext\(|<canvas`)),
				codeHas(p, "handles the keyboard", regexp.MustCompile(`keydown|keyup|onkeydown`)),
				codeHas(p, "has gravity", regexp.MustCompile(`(?i)gravity|9\.8`)),
				codeHas(p, "shows altitude, speed and battery", regexp.MustCompile(`(?is)(alt|altitude).*(speed|spd).*(bat|battery)|(?is)(bat|battery).*(speed|spd).*(alt|altitude)|(?is)(speed|spd).*(alt|altitude).*(bat|battery)`)),
			}
		},
	},
	{
		ID: "todo", Title: "To-do list web app", About: "A small, complete web app that saves data.",
		Prompt: "Make a to-do list web app in index.html (you can add a .css and .js file). You can add tasks, tick them off, delete them, and filter All / Active / Done. " +
			"Save the list so it's still there after reloading the page. Plain HTML, CSS and JavaScript only.",
		check: func(ctx context.Context, a *App, p *Project) []benchCheck {
			return []benchCheck{
				fileCheck(p, "index.html"),
				a.pageRuns(ctx, p, "index.html"),
				codeHas(p, "saves to localStorage", regexp.MustCompile(`localStorage`)),
				codeHas(p, "has an Active/Done filter", regexp.MustCompile(`(?i)active`)),
			}
		},
	},
	{
		ID: "pytool", Title: "Python command-line tool", About: "A script with arguments whose output is checked.",
		Seed:   map[string]string{"sample.txt": sampleText},
		Prompt: "Write a Python script wordcount.py that takes a text file path and prints the most common words with their counts, most common first, one per line like `cat 5`. Make it case-insensitive and ignore punctuation. Add a --top N option (default 10). Standard library only. Try it on sample.txt.",
		check: func(ctx context.Context, a *App, p *Project) []benchCheck {
			return []benchCheck{
				fileCheck(p, "wordcount.py"),
				a.cmdCheck(ctx, p, "prints the right top words for sample.txt", "python wordcount.py sample.txt --top 3", func(out string) bool {
					lines := strings.Split(strings.ToLower(strings.TrimSpace(out)), "\n")
					return len(lines) == 3 && strings.Contains(lines[0], "drone") && strings.Contains(lines[0], "8") &&
						strings.Contains(lines[1], "the") && strings.Contains(lines[1], "6") && strings.Contains(lines[2], "pilot")
				}),
				a.cmdCheck(ctx, p, "--help works", "python wordcount.py --help", nil),
			}
		},
	},
	{
		ID: "bugfix", Title: "Fix bugs so the tests pass", About: "Find and fix two bugs in existing code without touching the tests.",
		Seed:   map[string]string{"calc.py": calcPy, "test_calc.py": testCalcPy},
		Prompt: "The tests in test_calc.py fail. Find the bugs in calc.py and fix them. Don't change test_calc.py. Run the tests to make sure they pass.",
		check: func(ctx context.Context, a *App, p *Project) []benchCheck {
			same := sha(filepath.Join(p.Path, "test_calc.py")) == sha256hex(testCalcPy)
			return []benchCheck{
				a.cmdCheck(ctx, p, "all tests pass", "python -m unittest -q test_calc", nil),
				{Name: "left the tests alone", OK: same},
			}
		},
	},
	{
		ID: "feature", Title: "Add a feature to an existing app", About: "Change someone else's small web app without breaking it.",
		Seed:   map[string]string{"index.html": counterHTML, "app.js": counterJS},
		Prompt: "This is a small counter web page. Add a Reset button that sets the counter back to 0, and make the count stay the same after the page is reloaded.",
		check: func(ctx context.Context, a *App, p *Project) []benchCheck {
			return []benchCheck{
				a.pageRuns(ctx, p, "index.html"),
				codeHas(p, "has a Reset button", regexp.MustCompile(`(?i)<button[^>]*>[^<]*reset|reset[^<]*</button>|textContent\s*=\s*["']reset`)),
				codeHas(p, "remembers the count", regexp.MustCompile(`localStorage|sessionStorage`)),
				codeHas(p, "kept the + and - buttons", regexp.MustCompile(`id=["']plus["']`)),
			}
		},
	},
	{
		ID: "tests", Title: "Write tests", About: "Write and run unit tests for existing code.",
		Seed:   map[string]string{"slugify.py": slugifyPy},
		Prompt: "Write unit tests for slugify.py in test_slugify.py using unittest. Cover normal titles, punctuation, extra spaces and dashes, and an empty string. Run them and make sure they pass.",
		check: func(ctx context.Context, a *App, p *Project) []benchCheck {
			n := 0
			if b, err := os.ReadFile(filepath.Join(p.Path, "test_slugify.py")); err == nil {
				n = len(regexp.MustCompile(`(?m)^\s+def test`).FindAll(b, -1))
			}
			return []benchCheck{
				fileCheck(p, "test_slugify.py"),
				a.cmdCheck(ctx, p, "the tests pass", "python -m unittest -q test_slugify", nil),
				{Name: "at least 4 tests", OK: n >= 4, Detail: fmt.Sprintf("%d tests", n)},
				{Name: "slugify.py unchanged", OK: sha(filepath.Join(p.Path, "slugify.py")) == sha256hex(slugifyPy)},
			}
		},
	},
}

func sha256hex(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func benchTask(id string) *BenchTask {
	for i := range benchTasks {
		if benchTasks[i].ID == id {
			return &benchTasks[i]
		}
	}
	return nil
}

// ---------- running ----------

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

func (a *App) benchDir() string { return filepath.Join(a.dataDir, "bench") }

func (a *App) benchStart(models, tasks []string, minutes int) (*BenchRun, error) {
	benchMu.Lock()
	if benchCur != nil && benchCur.Running {
		benchMu.Unlock()
		return nil, errors.New("a test is already running")
	}
	benchMu.Unlock()
	if len(models) == 0 || len(tasks) == 0 {
		return nil, errors.New("pick at least one model and one job")
	}
	for _, m := range models {
		if !validModelName(m) {
			return nil, errors.New("bad model name")
		}
	}
	for _, t := range tasks {
		if benchTask(t) == nil {
			return nil, fmt.Errorf("unknown job %q", t)
		}
	}
	if minutes < 2 || minutes > 60 {
		minutes = 10
	}
	s := a.status()
	run := &BenchRun{ID: time.Now().Format("2006-01-02_15-04-05"), Started: time.Now(), Running: true, Models: models, Tasks: tasks, Minutes: minutes,
		Hardware: fmt.Sprintf("%s, %.0f GB graphics memory, %.0f GB RAM, working memory %d tokens", s.System.GPU, s.System.VRAMGB, s.System.RAMGB, a.ctxMax())}
	run.Folder = filepath.Join(a.cfg.get().ProjectsRoot, "Test bench", run.ID)
	for _, m := range models {
		for _, t := range tasks {
			run.Results = append(run.Results, BenchResult{Model: m, Task: t, Status: "waiting",
				Folder: filepath.Join(run.Folder, unsafeName.ReplaceAllString(m, "-")+"_"+t)})
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	benchMu.Lock()
	benchCur, benchCancel = run, cancel
	benchMu.Unlock()
	go a.benchLoop(ctx, run)
	return run, nil
}

func (a *App) benchLoop(ctx context.Context, run *BenchRun) {
	defer func() {
		benchMu.Lock()
		run.Running, run.Ended = false, time.Now()
		for i := range run.Results {
			if r := &run.Results[i]; r.Status == "waiting" || r.Status == "running" {
				r.Status, r.Live = "stopped", ""
			}
		}
		benchMu.Unlock()
		a.benchSave(run)
	}()
	a.jobs.log("info", "Test bench started: %d model(s) × %d job(s)", len(run.Models), len(run.Tasks))
	for i := range run.Results {
		if ctx.Err() != nil {
			return
		}
		a.benchOne(ctx, run, i)
		a.benchSave(run)
	}
	a.jobs.log("ok", "Test bench finished")
}

func (a *App) benchUpdate(fn func()) {
	benchMu.Lock()
	fn()
	benchMu.Unlock()
}

func (a *App) benchOne(ctx context.Context, run *BenchRun, i int) {
	r := &run.Results[i]
	task := benchTask(r.Task)
	pid := newToken()
	proj := &Project{ID: pid, Name: "Test: " + task.Title + " (" + r.Model + ")", Path: r.Folder, Isolation: isoContained}
	a.benchUpdate(func() {
		r.Status, r.ProjectID, r.Started, r.Live = "running", pid, time.Now().UnixMilli(), "Setting up"
		benchProjects[pid] = proj
	})
	if err := os.MkdirAll(r.Folder, 0o755); err != nil {
		a.benchUpdate(func() { r.Status, r.Note = "error", err.Error() })
		return
	}
	for name, content := range task.Seed {
		full := filepath.Join(r.Folder, filepath.FromSlash(name))
		_ = os.MkdirAll(filepath.Dir(full), 0o755)
		_ = os.WriteFile(full, []byte(content), 0o644)
	}
	_ = os.WriteFile(filepath.Join(r.Folder, "TASK.txt"), []byte("Test bench job: "+task.Title+"\r\nModel: "+r.Model+"\r\n\r\n"+task.Prompt+"\r\n"), 0o644)

	s := newSession(pid, r.Folder)
	s.model, s.approval, s.unattended = r.Model, "auto", true
	s.running = true
	tctx, cancel := context.WithTimeout(ctx, time.Duration(run.Minutes)*time.Minute)
	defer cancel()
	s.cancel = cancel
	uid := s.add(AgentItem{Kind: "user", Text: task.Prompt})
	s.beginTurn(uid)
	s.title = "Test bench: " + task.Title
	a.benchUpdate(func() { r.SessionID = s.id })
	agentMu.Lock()
	agentSessions[pid] = s
	agentMu.Unlock()

	start := time.Now()
	done := make(chan struct{})
	go func() { a.agentRun(tctx, s, task.Prompt); close(done) }()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
wait:
	for {
		select {
		case <-done:
			break wait
		case <-tick.C:
			live := benchLive(s)
			a.benchUpdate(func() { r.Seconds, r.Live = time.Since(start).Seconds(), live })
		}
	}
	elapsed := time.Since(start).Seconds()
	timedOut := tctx.Err() == context.DeadlineExceeded
	stopped := ctx.Err() != nil

	st := s.state()
	steps, tokens, problems := 0, 0, 0
	var tps []float64
	for _, it := range st.Items {
		switch it.Kind {
		case "tool":
			if it.Tool != "check" {
				steps++
			}
		case "error":
			problems++
		case "assistant":
			tokens += it.Tokens
			if it.TokPerSec > 0 {
				tps = append(tps, it.TokPerSec)
			}
		}
	}
	a.benchUpdate(func() {
		r.Seconds, r.Steps, r.Tokens, r.Problems, r.Live = elapsed, steps, tokens, problems, "Checking the result"
		if len(tps) > 0 {
			sort.Float64s(tps)
			r.TokPerSec = tps[len(tps)/2]
		}
	})
	if stopped {
		return
	}
	cctx, ccancel := context.WithTimeout(context.Background(), 3*time.Minute)
	checks := task.check(cctx, a, proj)
	ccancel()
	a.benchUpdate(func() {
		r.Checks, r.Score, r.Total = checks, 0, 0
		for _, c := range checks {
			if c.Skipped {
				continue
			}
			r.Total++
			if c.OK {
				r.Score++
			}
		}
		r.Status, r.Live = "done", ""
		switch {
		case timedOut:
			r.Note = fmt.Sprintf("Ran out of time (%d min)", run.Minutes)
		case problems > 0:
			r.Note = lastError(st.Items)
		}
	})
}

func lastError(items []AgentItem) string {
	for i := len(items) - 1; i >= 0; i-- {
		if items[i].Kind == "error" {
			return items[i].Text
		}
	}
	return ""
}

// benchLive describes what the assistant is doing right now.
func benchLive(s *agentSession) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := len(s.items) - 1; i >= 0; i-- {
		it := s.items[i]
		switch {
		case it.Kind == "tool" && it.Status == "running":
			return it.Summary
		case it.Kind == "assistant" && it.Status == "running":
			if it.Text != "" {
				return "Writing a reply"
			}
			if it.Thinking != "" {
				return "Thinking"
			}
			return "Reading and planning"
		case it.Kind == "tool":
			return it.Summary
		}
	}
	return "Starting"
}

func (a *App) benchSave(run *BenchRun) {
	benchMu.Lock()
	b, _ := json.MarshalIndent(run, "", "  ")
	benchMu.Unlock()
	_ = os.MkdirAll(a.benchDir(), 0o755)
	_ = os.WriteFile(filepath.Join(a.benchDir(), run.ID+".json"), b, 0o600)
}

func (a *App) benchState() any {
	benchMu.Lock()
	defer benchMu.Unlock()
	if benchCur == nil {
		return nil
	}
	b, _ := json.Marshal(benchCur)
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	return out
}

// benchHistory lists earlier runs (newest first) and makes their folders
// available as projects again for preview and transcripts.
func (a *App) benchHistory() []BenchRun {
	entries, _ := os.ReadDir(a.benchDir())
	out := []BenchRun{}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(a.benchDir(), e.Name()))
		if err != nil {
			continue
		}
		var r BenchRun
		if json.Unmarshal(b, &r) == nil {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Started.After(out[j].Started) })
	if len(out) > 20 {
		out = out[:20]
	}
	benchMu.Lock()
	for _, r := range out {
		for _, res := range r.Results {
			if res.ProjectID != "" && benchProjects[res.ProjectID] == nil {
				benchProjects[res.ProjectID] = &Project{ID: res.ProjectID, Name: "Test: " + res.Task, Path: res.Folder, Isolation: isoContained}
			}
		}
	}
	benchMu.Unlock()
	return out
}

func (a *App) benchAction(act string, req map[string]any) (any, error) {
	switch act {
	case "bench-tasks":
		type t struct {
			ID, Title, About, Prompt string
		}
		var out []t
		for _, x := range benchTasks {
			out = append(out, t{x.ID, x.Title, x.About, x.Prompt})
		}
		return out, nil
	case "bench-start":
		var models, tasks []string
		for _, k := range []string{"models", "tasks"} {
			if l, ok := req[k].([]any); ok {
				for _, x := range l {
					if s, ok := x.(string); ok {
						if k == "models" {
							models = append(models, s)
						} else {
							tasks = append(tasks, s)
						}
					}
				}
			}
		}
		min, _ := req["minutes"].(float64)
		return a.benchStart(models, tasks, int(min))
	case "bench-state":
		return a.benchState(), nil
	case "bench-stop":
		benchMu.Lock()
		if benchCancel != nil {
			benchCancel()
		}
		benchMu.Unlock()
		return nil, nil
	case "bench-history":
		return a.benchHistory(), nil
	case "bench-transcript":
		pid, sid := str(req, "projectId"), str(req, "sessionId")
		if benchProject(pid) == nil {
			a.benchHistory()
		}
		if benchProject(pid) == nil {
			return nil, errors.New("that test's files are gone")
		}
		agentMu.Lock()
		s := agentSessions[pid]
		agentMu.Unlock()
		if s == nil || s.id != sid {
			ls, err := a.loadSession(pid, sid)
			if err != nil {
				return nil, errors.New("the transcript wasn't found")
			}
			s = ls
		}
		return s.state(), nil
	}
	return nil, fmt.Errorf("unknown action %q", act)
}
