package main

// Built-in coding assistant: a tool-using agent loop on top of Ollama's
// /api/chat. It can look at, search, create and edit files inside one
// project folder, and run commands there. Changes and commands wait for the
// user's approval unless they choose otherwise.

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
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

// AgentItem is one row in the transcript the UI shows.
type AgentItem struct {
	ID       string   `json:"id"`
	Kind     string   `json:"kind"` // user | assistant | tool | error | info
	Text     string   `json:"text,omitempty"`
	Thinking string   `json:"thinking,omitempty"`
	Files    []string `json:"files,omitempty"`
	// tool rows
	Tool    string `json:"tool,omitempty"`
	Summary string `json:"summary,omitempty"`
	Detail  string `json:"detail,omitempty"` // diff, command, etc.
	Output  string `json:"output,omitempty"`
	Status  string `json:"status,omitempty"` // pending | running | done | rejected | error
	Path    string `json:"path,omitempty"`   // file a tool changed
	Plan    bool   `json:"plan,omitempty"`   // a plan waiting for the user's go-ahead
	Risk    string `json:"risk,omitempty"`   // why a command needs extra care
	RiskLvl string `json:"riskLevel,omitempty"`
	// timing for the live "Thinking… / Thought for 12s" display (Unix ms)
	Started    int64   `json:"started,omitempty"`
	ThinkStart int64   `json:"thinkStart,omitempty"`
	ThinkMs    int64   `json:"thinkMs,omitempty"`
	Tokens     int     `json:"tokens,omitempty"` // words-ish the model wrote
	TokPerSec  float64 `json:"tokPerSec,omitempty"`
}

type agentMsg struct {
	Role      string          `json:"role"`
	Content   string          `json:"content"`
	ToolCalls []agentToolCall `json:"tool_calls,omitempty"`
	ToolName  string          `json:"tool_name,omitempty"`
}

type agentToolCall struct {
	Function struct {
		Name      string         `json:"name"`
		Arguments map[string]any `json:"arguments"`
	} `json:"function"`
}

type agentSession struct {
	mu        sync.Mutex
	projectID string
	root      string
	model     string
	approval  string // ask | auto-edit | auto
	msgs      []agentMsg
	items     []AgentItem
	version   int
	running   bool
	cancel    context.CancelFunc
	pending   map[string]chan bool
	seq       int

	id      string
	title   string
	created time.Time
	turns   []TurnInfo
	turn    int
	plan    bool // current run is plan-only

	pendingNote string // things to tell the assistant with the next message

	unattended bool // test bench: nobody is there to approve, so risky steps are declined
	ctxUsed    int  // tokens the conversation used on the last step
	canThink   bool // the current model can show its reasoning
}

var (
	agentMu       sync.Mutex
	agentSessions = map[string]*agentSession{}
)

func (s *agentSession) nextID() string { s.seq++; return fmt.Sprintf("i%d", s.seq) }

func (s *agentSession) add(it AgentItem) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if it.ID == "" {
		it.ID = s.nextID()
	}
	s.items = append(s.items, it)
	s.version++
	return it.ID
}

func (s *agentSession) update(id string, fn func(it *AgentItem)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.items {
		if s.items[i].ID == id {
			fn(&s.items[i])
			s.version++
			return
		}
	}
}

type AgentState struct {
	ProjectID string      `json:"projectId"`
	Model     string      `json:"model"`
	Approval  string      `json:"approval"`
	Running   bool        `json:"running"`
	Version   int         `json:"version"`
	Items     []AgentItem `json:"items"`
	SessionID string      `json:"sessionId"`
	Title     string      `json:"title"`
	Turns     []TurnInfo  `json:"turns"`
	CtxUsed   int         `json:"ctxUsed"`
	CtxMax    int         `json:"ctxMax"`
	CanThink  bool        `json:"canThink"`
}

func (s *agentSession) state() AgentState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return AgentState{ProjectID: s.projectID, Model: s.model, Approval: s.approval, Running: s.running, Version: s.version, Items: append([]AgentItem{}, s.items...),
		SessionID: s.id, Title: s.title, Turns: append([]TurnInfo{}, s.turns...), CtxUsed: s.ctxUsed, CanThink: s.canThink}
}

func (s *agentSession) remove(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.items {
		if s.items[i].ID == id {
			s.items = append(s.items[:i], s.items[i+1:]...)
			s.version++
			return
		}
	}
}

func (a *App) agentSession(projectID string, create bool) (*agentSession, error) {
	p := a.project(projectID)
	if p == nil {
		return nil, errors.New("pick a project first")
	}
	agentMu.Lock()
	defer agentMu.Unlock()
	s := agentSessions[projectID]
	if s == nil {
		// Pick up where you left off: reopen the most recent saved session.
		if list := a.listSessions(projectID); len(list) > 0 {
			if ls, err := a.loadSession(projectID, list[0].ID); err == nil {
				s = ls
				agentSessions[projectID] = s
			}
		}
	}
	if s == nil && create {
		s = newSession(projectID, p.Path)
		agentSessions[projectID] = s
	}
	if s == nil {
		return nil, nil
	}
	return s, nil
}

// ---------- actions ----------

func (a *App) agentAction(act string, req map[string]any) (any, error) {
	pid := str(req, "projectId")
	switch act {
	case "agent-state":
		s, err := a.agentSession(pid, false)
		if err != nil {
			return nil, err
		}
		if s == nil {
			return AgentState{ProjectID: pid, Approval: "ask", Items: []AgentItem{}, CtxMax: a.ctxMax()}, nil
		}
		st := s.state()
		st.CtxMax = a.ctxMax()
		return st, nil

	case "agent-send":
		s, err := a.agentSession(pid, true)
		if err != nil {
			return nil, err
		}
		text := strings.TrimSpace(str(req, "message"))
		model := str(req, "model")
		if model == "" {
			model = a.cfg.get().DefaultModel
		}
		if !validModelName(model) {
			return nil, errors.New("download a model first (Models page)")
		}
		if text == "" {
			return nil, errors.New("type what you'd like to do")
		}
		var files []string
		if f, ok := req["files"].([]any); ok {
			for _, x := range f {
				if v, ok := x.(string); ok {
					files = append(files, v)
				}
			}
		}
		s.mu.Lock()
		if s.running {
			s.mu.Unlock()
			return nil, errors.New("the assistant is still working. Wait for it or press Stop")
		}
		s.running = true
		s.model = model
		if ap := str(req, "approval"); ap == "ask" || ap == "auto-edit" || ap == "auto" {
			s.approval = ap
		}
		if p := a.project(pid); p != nil {
			s.root = p.Path
		}
		ctx, cancel := context.WithCancel(context.Background())
		s.cancel = cancel
		s.plan, _ = req["plan"].(bool)
		s.mu.Unlock()
		uid := s.add(AgentItem{Kind: "user", Text: text, Files: files})
		a.logActivity(pid, ActivityEntry{Kind: "session", Text: "You asked: " + firstLine(text), Session: s.id})
		s.beginTurn(uid)
		s.mu.Lock()
		if s.title == "" {
			t := strings.Join(strings.Fields(text), " ")
			if r := []rune(t); len(r) > 60 {
				t = string(r[:60]) + "…"
			}
			s.title = t
		}
		s.mu.Unlock()
		go a.agentRun(ctx, s, text)
		return s.state(), nil

	case "agent-approve":
		s, err := a.agentSession(pid, false)
		if err != nil || s == nil {
			return nil, errors.New("nothing to approve")
		}
		allow, _ := req["allow"].(bool)
		id := str(req, "id")
		s.mu.Lock()
		ch := s.pending[id]
		if all, _ := req["always"].(bool); all && allow {
			if s.approval == "ask" {
				s.approval = "auto-edit"
			}
		}
		s.mu.Unlock()
		if ch == nil {
			return nil, errors.New("that step is no longer waiting")
		}
		select {
		case ch <- allow:
		default:
		}
		return nil, nil

	case "agent-stop":
		s, _ := a.agentSession(pid, false)
		if s != nil {
			s.mu.Lock()
			if s.cancel != nil {
				s.cancel()
			}
			for _, ch := range s.pending {
				select {
				case ch <- false:
				default:
				}
			}
			s.mu.Unlock()
		}
		return nil, nil

	case "agent-reset":
		s, _ := a.agentSession(pid, false)
		if s != nil {
			s.mu.Lock()
			busy := s.running
			s.mu.Unlock()
			if busy {
				return nil, errors.New("press Stop first")
			}
			a.saveSession(s)
		}
		if p := a.project(pid); p != nil {
			agentMu.Lock()
			agentSessions[pid] = newSession(pid, p.Path)
			agentMu.Unlock()
		}
		return nil, nil

	case "agent-sessions":
		return a.listSessions(pid), nil

	case "agent-load":
		cur, _ := a.agentSession(pid, false)
		if cur != nil {
			cur.mu.Lock()
			busy := cur.running
			cur.mu.Unlock()
			if busy {
				return nil, errors.New("press Stop first")
			}
			a.saveSession(cur)
		}
		s, err := a.loadSession(pid, str(req, "sessionId"))
		if err != nil {
			return nil, err
		}
		agentMu.Lock()
		agentSessions[pid] = s
		agentMu.Unlock()
		return s.state(), nil

	case "agent-delete-session":
		sid := str(req, "sessionId")
		cur, _ := a.agentSession(pid, false)
		if cur != nil && cur.id == sid {
			cur.mu.Lock()
			busy := cur.running
			cur.mu.Unlock()
			if busy {
				return nil, errors.New("press Stop first")
			}
			if p := a.project(pid); p != nil {
				agentMu.Lock()
				agentSessions[pid] = newSession(pid, p.Path)
				agentMu.Unlock()
			}
		}
		return nil, a.deleteSession(pid, sid)

	case "agent-undo":
		s, _ := a.agentSession(pid, false)
		if s == nil {
			return nil, errors.New("nothing to undo")
		}
		from := 1
		if v, ok := req["fromTurn"].(float64); ok && v >= 1 {
			from = int(v)
		}
		restored, err := a.undoFrom(s, from)
		if err != nil {
			return nil, err
		}
		if len(restored) == 0 {
			return nil, errors.New("there were no file changes to undo")
		}
		return map[string]any{"restored": restored}, nil

	case "agent-settings":
		s, err := a.agentSession(pid, true)
		if err != nil {
			return nil, err
		}
		s.mu.Lock()
		if ap := str(req, "approval"); ap == "ask" || ap == "auto-edit" || ap == "auto" {
			s.approval = ap
		}
		s.version++
		s.mu.Unlock()
		return nil, nil
	}
	return nil, fmt.Errorf("unknown action %q", act)
}

// ---------- the loop ----------

func (a *App) agentSystemPrompt(s *agentSession) string {
	shell := "sh"
	if runtime.GOOS == "windows" {
		shell = "Windows cmd.exe"
	}
	tree, _ := listTree(s.root, ".", 2, 150, func(rel string) Protection { return a.protectionFor(s.projectID, rel) })
	return fmt.Sprintf(`You are a coding assistant working inside the user's project folder on their own computer.
Project folder: %s
Operating system: %s (commands run in %s, in the project folder)

How to work:
- Look before you change: use the code map below, code_map, search and read_file to understand the code first. Read only the parts you need.
- Make focused changes. Prefer edit_file (replace an exact snippet) for existing files; use write_file for new files or full rewrites. Use delete_file and move_file to delete, move or rename (not commands), so the user can undo it.
- Paths are relative to the project folder. You cannot access files outside it.
- Use run_command to run builds, tests or scripts when it helps. Keep commands non-interactive.
- The user may reject a change or command. If so, ask what they'd prefer instead of retrying the same thing.
- When done, briefly say what you changed and how to try it. Use fenced code blocks for code in your replies.
- If the request is unclear, ask a short question instead of guessing.
- Some files are protected by the user (marked [protected] or [hidden]). Never try to change them, and never try to get around a blocked file or command; explain to the user instead.
- Never run commands that delete lots of files, change system settings, or touch anything outside the project folder unless the user clearly asked for it.
%s
Top of the project:
%s%s%s`, s.root, runtime.GOOS, shell, containmentNote(a.isolationFor(s.root)), tree, a.codeMapSection(s), a.projectGuidance(s))
}

// codeMapSection gives the assistant a short map of the code, sized to fit
// the model's working memory.
func (a *App) codeMapSection(s *agentSession) string {
	budget := 6000
	if a.ctxMax() <= 8192 {
		budget = 1500
	} else if a.ctxMax() >= 32768 {
		budget = 10000
	}
	m, _ := buildCodeMap(s.root, ".", budget, func(rel string) Protection { return a.protectionFor(s.projectID, rel) })
	if m == "" {
		return ""
	}
	return "\n\nCode map (functions, classes and types, with line numbers; use read_file with start_line to jump there):\n" + m
}

func containmentNote(level string) string {
	switch level {
	case isoOff:
		return ""
	case isoLocked:
		return "- This project is locked to its folder: commands that use paths outside it are refused, and on Windows they can't write outside it. Temp files, caches and \"global\" installs go to .sandbox/ automatically. Python packages go into the project's .venv (made automatically on the first pip install).\n"
	}
	return "- This project is contained: temp files, caches and \"global\" installs go to .sandbox/ inside the project automatically, and Python packages go into the project's .venv (made automatically on the first pip install). Don't try to install things anywhere else.\n"
}

// projectGuidance adds the user's project notes (and AGENTS.md, a common
// convention for instructions to coding assistants) to the system prompt.
func (a *App) projectGuidance(s *agentSession) string {
	var b strings.Builder
	if p := a.project(s.projectID); p != nil && strings.TrimSpace(p.Notes) != "" {
		b.WriteString("\n\nThe user's notes about this project (always follow these):\n")
		b.WriteString(strings.TrimSpace(p.Notes))
	}
	for _, name := range []string{"AGENTS.md", "agents.md"} {
		if data, err := os.ReadFile(filepath.Join(s.root, name)); err == nil {
			t := strings.TrimSpace(string(data))
			if len(t) > 6000 {
				t = t[:6000] + "\n…"
			}
			b.WriteString("\n\nInstructions from the project's " + name + ":\n" + t)
			break
		}
	}
	return b.String()
}

var readOnlyTools = func() []map[string]any {
	var out []map[string]any
	for _, t := range agentTools {
		switch t["function"].(map[string]any)["name"] {
		case "list_files", "read_file", "search", "code_map", "preview_errors":
			out = append(out, t)
		}
	}
	return out
}()

const planInstruction = "\n\n(Plan mode: look around with the read-only tools as needed, then reply with a short numbered plan of the changes you would make and which files they touch. Don't change anything yet. End by asking if the plan looks good.)"

var agentTools = []map[string]any{
	tool("list_files", "List files and folders in the project (skips node_modules, .git and similar).", map[string]any{
		"path":  prop("string", "Folder relative to the project root. Default \".\""),
		"depth": prop("integer", "How many levels deep to list (1-4). Default 2"),
	}),
	tool("code_map", "List the functions, classes and types in the project's code files, with line numbers. Faster than reading files to find where something is.", map[string]any{
		"path": prop("string", "Folder (or file) relative to the project root. Default \".\""),
	}),
	tool("preview_errors", "Show JavaScript errors, failed file loads and console errors from the web pages the user has open in the preview. Use when the user says a page is broken or blank.", map[string]any{}),
	tool("read_file", "Read a text file. Returns numbered lines.", map[string]any{
		"path":       prop("string", "File path relative to the project root"),
		"start_line": prop("integer", "First line to read (1-based, optional)"),
		"end_line":   prop("integer", "Last line to read (optional)"),
	}, "path"),
	tool("search", "Search text files in the project for a word or regular expression. Returns matching lines with file names and line numbers.", map[string]any{
		"pattern": prop("string", "Text or regular expression to find"),
		"path":    prop("string", "Folder to search in (optional)"),
	}, "pattern"),
	tool("write_file", "Create a new file or completely replace an existing file's contents.", map[string]any{
		"path":    prop("string", "File path relative to the project root"),
		"content": prop("string", "The full file contents"),
	}, "path", "content"),
	tool("edit_file", "Replace an exact piece of text in a file with new text. old_text must appear exactly once.", map[string]any{
		"path":     prop("string", "File path relative to the project root"),
		"old_text": prop("string", "Exact existing text to replace, including whitespace"),
		"new_text": prop("string", "Replacement text"),
	}, "path", "old_text", "new_text"),
	tool("delete_file", "Delete a file, or a folder and everything in it. Can be undone.", map[string]any{
		"path": prop("string", "File or folder relative to the project root"),
	}, "path"),
	tool("move_file", "Move or rename a file or folder inside the project. Can be undone.", map[string]any{
		"from": prop("string", "Current path relative to the project root"),
		"to":   prop("string", "New path relative to the project root"),
	}, "from", "to"),
	tool("run_command", "Run a shell command in the project folder and return its output. Use for builds, tests, installing packages or running scripts. Times out after 2 minutes. Anything it starts in the background (servers, watchers) is stopped when it finishes; for those, ask the user to use the Run button.", map[string]any{
		"command": prop("string", "The command to run"),
	}, "command"),
}

func tool(name, desc string, props map[string]any, required ...string) map[string]any {
	if required == nil {
		required = []string{}
	}
	return map[string]any{"type": "function", "function": map[string]any{
		"name": name, "description": desc,
		"parameters": map[string]any{"type": "object", "properties": props, "required": required},
	}}
}

func prop(typ, desc string) map[string]any { return map[string]any{"type": typ, "description": desc} }

func (a *App) agentRun(ctx context.Context, s *agentSession, userText string) {
	s.mu.Lock()
	turn := s.turn
	s.mu.Unlock()
	// Snapshot the whole project first, so Undo can also revert what
	// commands change, not just the assistant's own edits.
	a.snapshotTurn(s, turn)
	defer func() {
		if r := recover(); r != nil {
			s.add(AgentItem{Kind: "error", Text: fmt.Sprintf("Unexpected problem: %v", r)})
		}
		if changed := a.changedSince(s, turn); len(changed) > 0 {
			s.mu.Lock()
			if turn >= 1 && turn <= len(s.turns) {
				s.turns[turn-1].Files = uniq(append(s.turns[turn-1].Files, changed...))
			}
			s.mu.Unlock()
		}
		s.mu.Lock()
		s.running = false
		s.cancel = nil
		s.version++
		s.mu.Unlock()
		a.saveSession(s)
	}()
	if err := a.startOllamaAndWait(30 * time.Second); err != nil {
		s.add(AgentItem{Kind: "error", Text: err.Error()})
		return
	}
	sp := a.agentSystemPrompt(s) // refreshed every message so notes edits apply right away
	s.mu.Lock()
	if len(s.msgs) == 0 {
		s.msgs = append(s.msgs, agentMsg{Role: "system", Content: sp})
	} else if s.msgs[0].Role == "system" {
		s.msgs[0].Content = sp
	}
	if s.pendingNote != "" {
		userText = s.pendingNote + "\n" + userText
		s.pendingNote = ""
	}
	if s.plan {
		userText += planInstruction
	}
	s.msgs = append(s.msgs, agentMsg{Role: "user", Content: userText})
	s.mu.Unlock()

	s.mu.Lock()
	s.canThink = a.modelCan(s.model, "thinking")
	s.mu.Unlock()
	seen := map[string]int{}
	checks := 0
	for step := 0; step < 40; step++ {
		if ctx.Err() != nil {
			s.add(AgentItem{Kind: "info", Text: "Stopped."})
			return
		}
		s.mu.Lock()
		var trimmed int
		s.msgs, trimmed = compactMsgs(s.msgs, a.ctxMax())
		s.mu.Unlock()
		if trimmed > 0 {
			s.add(AgentItem{Kind: "info", Text: fmt.Sprintf("Shortened %d older results so the conversation still fits in the model's working memory.", trimmed)})
		}
		reply, err := a.agentChat(ctx, s)
		if err != nil {
			if ctx.Err() != nil {
				s.add(AgentItem{Kind: "info", Text: "Stopped."})
			} else {
				s.add(AgentItem{Kind: "error", Text: err.Error()})
			}
			return
		}
		s.mu.Lock()
		s.msgs = append(s.msgs, reply)
		plan := s.plan
		s.mu.Unlock()
		if len(reply.ToolCalls) == 0 {
			if plan {
				s.markPlan()
				return
			}
			// Check the changed files; if something's broken, hand the
			// errors back so the assistant fixes them before finishing.
			if checks < maxCheckRounds && a.selfCheck(ctx, s, turn) {
				checks++
				continue
			}
			return
		}
		for _, tc := range reply.ToolCalls {
			k := toolKey(tc)
			seen[k]++
			if seen[k] == 3 {
				// The same call over and over usually means the model is stuck.
				s.mu.Lock()
				s.msgs = append(s.msgs, agentMsg{Role: "tool", ToolName: tc.Function.Name,
					Content: "You've made this exact call several times already and got the same result. Stop repeating it. Try a different approach, or explain to the user what's blocking you and ask how to continue."})
				s.mu.Unlock()
				continue
			}
			if seen[k] > 3 {
				s.add(AgentItem{Kind: "info", Text: "The assistant kept repeating the same step, so it was paused. Say what you'd like it to try instead."})
				return
			}
			out := a.agentTool(ctx, s, tc)
			s.mu.Lock()
			s.msgs = append(s.msgs, agentMsg{Role: "tool", Content: out, ToolName: tc.Function.Name})
			s.mu.Unlock()
		}
	}
	s.add(AgentItem{Kind: "info", Text: "Paused after many steps. Say \"continue\" to keep going."})
}

// agentChat streams one model turn into the transcript. The reply's
// reasoning ("thinking") streams live into its own block, with timing, the
// way Claude shows it.
func (a *App) agentChat(ctx context.Context, s *agentSession) (agentMsg, error) {
	s.mu.Lock()
	tools := agentTools
	if s.plan {
		tools = readOnlyTools
	}
	body := map[string]any{"model": s.model, "messages": s.msgs, "tools": tools, "stream": true}
	think := s.canThink
	s.mu.Unlock()
	if think {
		body["think"] = true
	}
	opts := map[string]any{}
	if n := a.cfg.get().ContextLength; n > 0 {
		opts["num_ctx"] = n
	}
	if len(opts) > 0 {
		body["options"] = opts
	}
	// Show the reply bubble straight away, so the user sees a live
	// "Reading…" timer while the model takes in the conversation.
	now := time.Now().UnixMilli()
	itemID := s.add(AgentItem{Kind: "assistant", Status: "running", Started: now})
	dropIfEmpty := func() {
		s.mu.Lock()
		empty := false
		for _, it := range s.items {
			if it.ID == itemID {
				empty = strings.TrimSpace(it.Text) == "" && strings.TrimSpace(it.Thinking) == ""
			}
		}
		s.mu.Unlock()
		if empty {
			s.remove(itemID)
		} else {
			s.update(itemID, func(it *AgentItem) { it.Status = "done" })
		}
	}
	resp, err := a.postChat(ctx, body)
	if err != nil && think && strings.Contains(strings.ToLower(err.Error()), "think") {
		// The model turned out not to support reasoning output.
		delete(body, "think")
		s.mu.Lock()
		s.canThink = false
		s.mu.Unlock()
		resp, err = a.postChat(ctx, body)
	}
	if err != nil {
		s.remove(itemID)
		if strings.Contains(strings.ToLower(err.Error()), "does not support tools") {
			return agentMsg{}, fmt.Errorf("the model %s can't use tools, so it can't work on files. Pick another model, like one from the Recommended list", s.model)
		}
		return agentMsg{}, err
	}
	defer resp.Body.Close()
	var out agentMsg
	out.Role = "assistant"
	var content, thinking strings.Builder
	var split thinkSplitter
	var thinkStart, thinkMs int64
	var tokens int
	var tps float64
	lastPush := time.Time{}
	push := func(force bool) {
		if !force && time.Since(lastPush) < 80*time.Millisecond {
			return
		}
		lastPush = time.Now()
		c, t := content.String(), thinking.String()
		ts, tm := thinkStart, thinkMs
		s.update(itemID, func(it *AgentItem) { it.Text, it.Thinking, it.ThinkStart, it.ThinkMs = c, t, ts, tm })
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64*1024), 8*1024*1024)
	for sc.Scan() {
		var chunk struct {
			Message struct {
				Content   string          `json:"content"`
				Thinking  string          `json:"thinking"`
				ToolCalls []agentToolCall `json:"tool_calls"`
			} `json:"message"`
			Error           string `json:"error"`
			Done            bool   `json:"done"`
			PromptEvalCount int    `json:"prompt_eval_count"`
			EvalCount       int    `json:"eval_count"`
			EvalDuration    int64  `json:"eval_duration"`
		}
		if json.Unmarshal(sc.Bytes(), &chunk) != nil {
			continue
		}
		if chunk.Error != "" {
			dropIfEmpty()
			return out, errors.New(chunk.Error)
		}
		c, t := split.Feed(chunk.Message.Content)
		t = chunk.Message.Thinking + t
		if t != "" && thinkStart == 0 {
			thinkStart = time.Now().UnixMilli()
		}
		if (c != "" || len(chunk.Message.ToolCalls) > 0) && thinkStart != 0 && thinkMs == 0 {
			thinkMs = max(time.Now().UnixMilli()-thinkStart, 1)
		}
		content.WriteString(c)
		thinking.WriteString(t)
		out.ToolCalls = append(out.ToolCalls, chunk.Message.ToolCalls...)
		if chunk.Done {
			tokens = chunk.EvalCount
			if chunk.EvalDuration > 0 {
				tps = float64(chunk.EvalCount) / (float64(chunk.EvalDuration) / 1e9)
			}
			if used := chunk.PromptEvalCount + chunk.EvalCount; used > 0 {
				s.mu.Lock()
				s.ctxUsed = used
				s.mu.Unlock()
			}
		}
		push(false)
	}
	if err := sc.Err(); err != nil && ctx.Err() == nil {
		dropIfEmpty()
		return out, fmt.Errorf("lost connection to the AI engine: %v", err)
	}
	c, t := split.Flush()
	content.WriteString(c)
	thinking.WriteString(t)
	if thinkStart != 0 && thinkMs == 0 {
		thinkMs = max(time.Now().UnixMilli()-thinkStart, 1)
	}
	out.Content = content.String()
	// Smaller models sometimes type a tool call as JSON instead of making it.
	if len(out.ToolCalls) == 0 {
		if calls := textToolCalls(out.Content, knownTool); len(calls) > 0 {
			out.ToolCalls = calls
			out.Content = ""
			content.Reset()
		}
	}
	push(true)
	s.update(itemID, func(it *AgentItem) { it.Tokens, it.TokPerSec = tokens, tps })
	dropIfEmpty()
	return out, nil
}

// postChat sends a chat request to Ollama and returns the streaming response.
func (a *App) postChat(ctx context.Context, body map[string]any) (*http.Response, error) {
	if m, ok := body["model"].(string); ok {
		a.makeRoomForModel(m)
	}
	b, _ := json.Marshal(body)
	req, _ := newJSONRequest(ctx, a.ollama.base+"/api/chat", b)
	resp, err := a.ollama.hc.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("couldn't reach the AI engine. Is it running? (Health page)")
	}
	if resp.StatusCode != 200 {
		defer resp.Body.Close()
		return nil, apiError(resp)
	}
	return resp, nil
}

// ctxMax is the model's working memory in tokens, as best we know it.
var (
	ctxMaxMu   sync.Mutex
	ctxMaxVal  int
	ctxMaxTime time.Time
)

func (a *App) ctxMax() int {
	if n := a.cfg.get().ContextLength; n > 0 {
		return n
	}
	ctxMaxMu.Lock()
	defer ctxMaxMu.Unlock()
	if time.Since(ctxMaxTime) < 10*time.Second && ctxMaxVal > 0 {
		return ctxMaxVal
	}
	ctxMaxVal, ctxMaxTime = a.ctxMaxLookup(), time.Now()
	return ctxMaxVal
}

func (a *App) ctxMaxLookup() int {
	if rs, err := a.ollama.Running(); err == nil {
		for _, r := range rs {
			if r.Context > 0 {
				return r.Context
			}
		}
	}
	var n int
	fmt.Sscan(getUserEnv("OLLAMA_CONTEXT_LENGTH"), &n)
	if n > 0 {
		return n
	}
	return 4096
}

func newJSONRequest(ctx context.Context, url string, body []byte) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	return req, nil
}

// ---------- tools ----------

const maxToolOut = 24000

func argStr(m map[string]any, k string) string {
	switch v := m[k].(type) {
	case string:
		return v
	case nil:
		return ""
	default:
		b, _ := json.Marshal(v)
		return string(b)
	}
}

func argInt(m map[string]any, k string, def int) int {
	switch v := m[k].(type) {
	case float64:
		return int(v)
	case string:
		var n int
		if _, err := fmt.Sscan(v, &n); err == nil {
			return n
		}
	}
	return def
}

func (a *App) agentTool(ctx context.Context, s *agentSession, tc agentToolCall) string {
	args := tc.Function.Arguments
	if args == nil {
		args = map[string]any{}
	}
	name := tc.Function.Name
	switch name {
	case "list_files":
		p := argStr(args, "path")
		if p == "" {
			p = "."
		}
		id := s.add(AgentItem{Kind: "tool", Tool: name, Summary: "Looked at files in " + p, Status: "running"})
		out, err := listTree(s.root, p, clamp(argInt(args, "depth", 2), 1, 4), 400, func(rel string) Protection { return a.protectionFor(s.projectID, rel) })
		return finishTool(s, id, out, err)

	case "preview_errors":
		id := s.add(AgentItem{Kind: "tool", Tool: name, Summary: "Looked at errors in the preview", Status: "running"})
		errs, _ := errLogFor(s.projectID).list("")
		if len(errs) == 0 {
			return finishTool(s, id, "No errors reported from the preview. (Pages only report errors while they're open in the preview; ask the user to open or reload the page if needed.)", nil)
		}
		return finishTool(s, id, formatPreviewErrors(errs), nil)

	case "code_map":
		p := argStr(args, "path")
		if p == "" {
			p = "."
		}
		id := s.add(AgentItem{Kind: "tool", Tool: name, Summary: "Mapped the code in " + p, Status: "running"})
		prot := func(rel string) Protection { return a.protectionFor(s.projectID, rel) }
		var out string
		var err error
		if full, e := safeJoin(s.root, p); e == nil {
			if st, e := os.Stat(full); e == nil && !st.IsDir() {
				if prot(relTo(s.root, full)).Hidden {
					return finishTool(s, id, "", errors.New("that file is protected and hidden from you"))
				}
				syms := fileSymbolList(full, rulesFor(strings.ToLower(filepath.Ext(full))))
				out = relTo(s.root, full) + ": " + strings.Join(syms, ", ")
				if len(syms) == 0 {
					out = "No functions or classes found in " + p
				}
				return finishTool(s, id, out, nil)
			}
		}
		out, err = buildCodeMap(s.root, p, 20000, prot)
		if err == nil && out == "" {
			out = "No code files with functions or classes found there."
		}
		return finishTool(s, id, out, err)

	case "read_file":
		p := argStr(args, "path")
		st, en := argInt(args, "start_line", 0), argInt(args, "end_line", 0)
		sum := "Read " + p
		if st > 0 || en > 0 {
			sum += fmt.Sprintf(" (lines %d–%d)", max(st, 1), en)
		}
		id := s.add(AgentItem{Kind: "tool", Tool: name, Summary: sum, Status: "running"})
		if full, err := safeJoin(s.root, p); err == nil {
			if pr := a.protectionFor(s.projectID, relTo(s.root, full)); pr.Hidden {
				s.update(id, func(it *AgentItem) {
					it.Status = "blocked"
					it.Risk = "Protected file: hidden from the assistant (" + pr.Why + ")"
				})
				return "This file is protected by the user and hidden from you (" + pr.Why + "). Don't try to read it another way. If you need something from it, ask the user."
			}
		}
		out, err := readNumbered(s.root, p, st, en)
		return finishTool(s, id, out, err)

	case "search":
		pat := argStr(args, "pattern")
		id := s.add(AgentItem{Kind: "tool", Tool: name, Summary: "Searched for “" + pat + "”", Status: "running"})
		out, err := searchFiles(ctx, s.root, argStr(args, "path"), pat, func(rel string) Protection { return a.protectionFor(s.projectID, rel) })
		return finishTool(s, id, out, err)

	case "write_file", "edit_file":
		p := argStr(args, "path")
		full, err := safeJoin(s.root, p)
		if err != nil {
			id := s.add(AgentItem{Kind: "tool", Tool: name, Summary: "Change " + p})
			return finishTool(s, id, "", err)
		}
		if pr := a.protectionFor(s.projectID, relTo(s.root, full)); pr.Locked {
			id := s.add(AgentItem{Kind: "tool", Tool: name, Summary: "Change " + p, Status: "blocked", Risk: "Protected: " + pr.Why})
			a.logActivity(s.projectID, ActivityEntry{Kind: "blocked", Text: "Blocked a change to protected file " + relTo(s.root, full), Path: relTo(s.root, full), Session: s.id})
			_ = id
			return "This file is protected by the user (" + pr.Why + "), so you can't change it. Tell the user what you wanted to change and why, and let them decide."
		}
		old, readErr := os.ReadFile(full)
		exists := readErr == nil
		var newContent string
		if name == "write_file" {
			newContent = argStr(args, "content")
		} else {
			if !exists {
				id := s.add(AgentItem{Kind: "tool", Tool: name, Summary: "Edit " + p})
				return finishTool(s, id, "", fmt.Errorf("%s doesn't exist. Use write_file to create it", p))
			}
			oldText, newText := argStr(args, "old_text"), argStr(args, "new_text")
			src := string(old)
			// Tolerate Windows line endings in the file.
			if !strings.Contains(src, oldText) && strings.Contains(src, "\r\n") {
				oldText = strings.ReplaceAll(oldText, "\n", "\r\n")
				newText = strings.ReplaceAll(newText, "\n", "\r\n")
			}
			n := strings.Count(src, oldText)
			if oldText == "" || n == 0 {
				id := s.add(AgentItem{Kind: "tool", Tool: name, Summary: "Edit " + p})
				return finishTool(s, id, "", errors.New("old_text was not found in the file. Read the file again and copy the exact text"))
			}
			if n > 1 {
				id := s.add(AgentItem{Kind: "tool", Tool: name, Summary: "Edit " + p})
				return finishTool(s, id, "", fmt.Errorf("old_text appears %d times. Include more surrounding lines so it's unique", n))
			}
			newContent = strings.Replace(src, oldText, newText, 1)
		}
		verb := "Edit " + p
		if !exists {
			verb = "Create " + p
		} else if name == "write_file" {
			verb = "Rewrite " + p
		}
		diff := unifiedDiff(string(old), newContent, 3)
		id := s.add(AgentItem{Kind: "tool", Tool: name, Summary: verb, Detail: diff, Status: "pending", Path: relTo(s.root, full)})
		if !a.agentAsk(ctx, s, id, s.approvalFor("edit")) {
			return "The user rejected this change. Ask them what they'd like instead."
		}
		s.update(id, func(it *AgentItem) { it.Status = "running" })
		if err := a.checkpoint(s, relTo(s.root, full), full); err != nil {
			return finishTool(s, id, "", err)
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return finishTool(s, id, "", err)
		}
		if err := os.WriteFile(full, []byte(newContent), 0o644); err != nil {
			return finishTool(s, id, "", err)
		}
		s.update(id, func(it *AgentItem) { it.Status = "done" })
		kind := "edit"
		if !exists {
			kind = "create"
		}
		a.logActivity(s.projectID, ActivityEntry{Kind: kind, Text: verb, Path: relTo(s.root, full), Session: s.id, Detail: diff})
		return fmt.Sprintf("Saved %s (%d lines).", p, strings.Count(newContent, "\n")+1)

	case "delete_file":
		return a.toolDelete(ctx, s, argStr(args, "path"))

	case "move_file":
		return a.toolMove(ctx, s, argStr(args, "from"), argStr(args, "to"))

	case "run_command":
		cmdText := strings.TrimSpace(argStr(args, "command"))
		level := a.isolationFor(s.root)
		risk := classifyCommandAt(cmdText, s.root, level)
		if risk.Level == "block" {
			s.add(AgentItem{Kind: "tool", Tool: name, Summary: "Blocked a dangerous command", Detail: cmdText, Status: "blocked", Risk: risk.Reason, RiskLvl: "block"})
			a.logActivity(s.projectID, ActivityEntry{Kind: "blocked", Text: "Blocked a dangerous command: " + risk.Reason, Session: s.id, Detail: cmdText})
			return "This command was blocked for safety: " + risk.Reason + " It will never be run. Don't try to get around this; find a safer way or explain to the user what you need."
		}
		need := s.approvalFor("command")
		item := AgentItem{Kind: "tool", Tool: name, Summary: "Run a command", Detail: cmdText, Status: "pending"}
		switch {
		case risk.Level == "danger":
			need = true // always ask, whatever the setting
			item.Risk, item.RiskLvl = risk.Reason, "danger"
		case risk.Level == "network" && a.cfg.get().Offline:
			need = true
			item.Risk, item.RiskLvl = risk.Reason+" Offline mode is on, so this would go online anyway.", "network"
		}
		id := s.add(item)
		if cmdText == "" {
			return finishTool(s, id, "", errors.New("empty command"))
		}
		if !a.agentAsk(ctx, s, id, need) {
			return "The user chose not to run this command. Ask them how they'd like to proceed."
		}
		s.update(id, func(it *AgentItem) { it.Status = "running"; it.Summary = "Ran a command" })
		out, err := a.runShell(ctx, s.root, cmdText, 2*time.Minute)
		a.logActivity(s.projectID, ActivityEntry{Kind: "command", Text: "Ran: " + firstLine(cmdText), Session: s.id, Detail: cmdText + "\n\n" + tail(out, 1500)})
		return finishTool(s, id, out, err)
	}
	id := s.add(AgentItem{Kind: "tool", Tool: name, Summary: "Unknown tool " + name})
	return finishTool(s, id, "", fmt.Errorf("there's no tool called %q", name))
}

// filesUnder lists the files in a file or folder (relative), up to limit.
func filesUnder(root, full string, limit int) []string {
	var out []string
	_ = filepath.WalkDir(full, func(p string, d fs.DirEntry, err error) error {
		if err != nil || len(out) >= limit {
			return filepath.SkipAll
		}
		if !d.IsDir() {
			out = append(out, relTo(root, p))
		}
		return nil
	})
	return out
}

// blockedIn returns the first protected file among files, if any.
func (a *App) blockedIn(s *agentSession, files []string) (string, Protection) {
	for _, f := range files {
		if pr := a.protectionFor(s.projectID, f); pr.Locked {
			return f, pr
		}
	}
	return "", Protection{}
}

func (a *App) toolDelete(ctx context.Context, s *agentSession, p string) string {
	full, err := safeJoin(s.root, p)
	if err == nil && sameDir(full, s.root) {
		err = errors.New("can't delete the whole project folder")
	}
	if err != nil {
		id := s.add(AgentItem{Kind: "tool", Tool: "delete_file", Summary: "Delete " + p})
		return finishTool(s, id, "", err)
	}
	st, err := os.Stat(full)
	if err != nil {
		id := s.add(AgentItem{Kind: "tool", Tool: "delete_file", Summary: "Delete " + p})
		return finishTool(s, id, "", fmt.Errorf("%s doesn't exist", p))
	}
	rel := relTo(s.root, full)
	files := []string{rel}
	if st.IsDir() {
		files = filesUnder(s.root, full, 5001)
		if len(files) > 5000 {
			id := s.add(AgentItem{Kind: "tool", Tool: "delete_file", Summary: "Delete " + rel + "/"})
			return finishTool(s, id, "", errors.New("that folder has too many files to delete safely this way; ask the user to delete it"))
		}
	}
	if f, pr := a.blockedIn(s, append(files, rel)); f != "" {
		s.add(AgentItem{Kind: "tool", Tool: "delete_file", Summary: "Delete " + rel, Status: "blocked", Risk: "Protected: " + pr.Why})
		a.logActivity(s.projectID, ActivityEntry{Kind: "blocked", Text: "Blocked deleting protected " + f, Path: f, Session: s.id})
		return "That would delete a protected file (" + f + ", " + pr.Why + "), so you can't. Tell the user what you wanted to delete and why."
	}
	item := AgentItem{Kind: "tool", Tool: "delete_file", Summary: "Delete " + rel, Status: "pending", Path: rel}
	need := s.approvalFor("edit")
	if st.IsDir() {
		item.Summary = fmt.Sprintf("Delete the folder %s/ (%d files)", rel, len(files))
		shown := files
		if len(shown) > 40 {
			shown = append(append([]string{}, shown[:40]...), fmt.Sprintf("…and %d more", len(files)-40))
		}
		item.Detail = "- " + strings.Join(shown, "\n- ")
		if len(files) > 1 {
			need = true // deleting many files always asks
			item.Risk, item.RiskLvl = "Deletes a folder and everything in it. It can be undone.", "danger"
		}
	} else if b, err := os.ReadFile(full); err == nil && isProbablyText(b) && len(b) < 200<<10 {
		item.Detail = unifiedDiff(string(b), "", 0)
	}
	id := s.add(item)
	if !a.agentAsk(ctx, s, id, need) {
		return "The user chose not to delete this. Ask them what they'd prefer."
	}
	s.update(id, func(it *AgentItem) { it.Status = "running" })
	for _, f := range files {
		if fp, err := safeJoin(s.root, f); err == nil {
			if err := a.checkpoint(s, f, fp); err != nil {
				return finishTool(s, id, "", err)
			}
		}
	}
	if err := os.RemoveAll(full); err != nil {
		return finishTool(s, id, "", err)
	}
	s.update(id, func(it *AgentItem) { it.Status = "done"; it.Path = "" })
	a.logActivity(s.projectID, ActivityEntry{Kind: "edit", Text: item.Summary, Path: rel, Session: s.id})
	return fmt.Sprintf("Deleted %s (%d file(s)).", rel, len(files))
}

func (a *App) toolMove(ctx context.Context, s *agentSession, from, to string) string {
	sum := "Move " + from + " → " + to
	fail := func(err error) string {
		id := s.add(AgentItem{Kind: "tool", Tool: "move_file", Summary: sum})
		return finishTool(s, id, "", err)
	}
	src, err := safeJoin(s.root, from)
	if err != nil {
		return fail(err)
	}
	dst, err := safeJoin(s.root, to)
	if err != nil {
		return fail(err)
	}
	if sameDir(src, s.root) {
		return fail(errors.New("can't move the whole project folder"))
	}
	st, err := os.Stat(src)
	if err != nil {
		return fail(fmt.Errorf("%s doesn't exist", from))
	}
	if _, err := os.Stat(dst); err == nil {
		return fail(fmt.Errorf("%s already exists. Delete it first or pick another name", to))
	}
	if st.IsDir() && within(src, dst) {
		return fail(errors.New("can't move a folder inside itself"))
	}
	srel, drel := relTo(s.root, src), relTo(s.root, dst)
	files := []string{srel}
	if st.IsDir() {
		files = filesUnder(s.root, src, 5001)
		if len(files) > 5000 {
			return fail(errors.New("that folder has too many files to move this way"))
		}
	}
	var targets []string
	for _, f := range files {
		targets = append(targets, drel+strings.TrimPrefix(f, srel))
	}
	if f, pr := a.blockedIn(s, append(append(files, targets...), srel, drel)); f != "" {
		s.add(AgentItem{Kind: "tool", Tool: "move_file", Summary: sum, Status: "blocked", Risk: "Protected: " + pr.Why})
		return "That would move a protected file (" + f + ", " + pr.Why + "), so you can't. Tell the user what you wanted to do."
	}
	id := s.add(AgentItem{Kind: "tool", Tool: "move_file", Summary: "Move " + srel + " → " + drel, Status: "pending", Path: drel})
	if !a.agentAsk(ctx, s, id, s.approvalFor("edit")) {
		return "The user chose not to move this. Ask them what they'd prefer."
	}
	s.update(id, func(it *AgentItem) { it.Status = "running" })
	for i, f := range files {
		for _, rel := range []string{f, targets[i]} {
			if fp, err := safeJoin(s.root, rel); err == nil {
				if err := a.checkpoint(s, rel, fp); err != nil {
					return finishTool(s, id, "", err)
				}
			}
		}
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return finishTool(s, id, "", err)
	}
	if err := os.Rename(src, dst); err != nil {
		return finishTool(s, id, "", err)
	}
	s.update(id, func(it *AgentItem) { it.Status = "done" })
	a.logActivity(s.projectID, ActivityEntry{Kind: "edit", Text: "Moved " + srel + " to " + drel, Path: drel, Session: s.id})
	return fmt.Sprintf("Moved %s to %s.", srel, drel)
}

// selfCheck runs the automatic checks after a request that changed files.
// It returns true if it found problems and asked the assistant to fix them.
func (a *App) selfCheck(ctx context.Context, s *agentSession, turn int) bool {
	p := a.project(s.projectID)
	if p == nil || p.NoAutoCheck {
		return false
	}
	changed := a.changedSince(s, turn)
	if len(changed) == 0 {
		return false
	}
	id := s.add(AgentItem{Kind: "tool", Tool: "check", Summary: "Checking the changes for mistakes", Status: "running"})
	res := a.runChecks(ctx, p, changed)
	// Open changed web pages in a hidden browser and catch runtime errors.
	if pages := pagesToCheck(p.Path, changed); len(pages) > 0 && ctx.Err() == nil {
		s.update(id, func(it *AgentItem) { it.Summary = "Opening " + strings.Join(pages, ", ") + " to catch errors" })
		if ran, errs := a.pageCheck(ctx, p, pages); ran {
			res.Ran = append(res.Ran, "page errors")
			if len(errs) > 0 {
				res.OK = false
				res.Output = strings.TrimSpace(res.Output + "\n\nErrors when the page ran in a browser:\n" + formatPreviewErrors(errs))
			}
		}
	}
	if ctx.Err() != nil {
		s.remove(id)
		return false
	}
	if len(res.Ran) == 0 && res.OK {
		s.remove(id) // nothing we know how to check (e.g. only HTML or text)
		return false
	}
	what := strings.Join(uniq(res.Ran), ", ")
	if res.OK {
		s.update(id, func(it *AgentItem) {
			it.Status, it.Summary = "done", "Checked the changes ("+what+"): no problems found"
		})
		return false
	}
	s.update(id, func(it *AgentItem) {
		it.Status, it.Summary, it.Output = "error", "Checked the changes ("+what+"): found problems, asking the assistant to fix them", res.Output
	})
	a.logActivity(s.projectID, ActivityEntry{Kind: "command", Text: "Automatic check found problems", Session: s.id, Detail: tail(res.Output, 1500)})
	s.mu.Lock()
	s.msgs = append(s.msgs, agentMsg{Role: "user", Content: "(Automatic check after your changes found problems. Fix them, then briefly say what you fixed. If a problem isn't caused by your changes, say so instead.)\n\n" + tail(res.Output, 6000)})
	s.mu.Unlock()
	return true
}

// markPlan flags the latest assistant reply as a plan awaiting approval.
func (s *agentSession) markPlan() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := len(s.items) - 1; i >= 0; i-- {
		if s.items[i].Kind == "assistant" {
			s.items[i].Plan = true
			s.version++
			return
		}
		if s.items[i].Kind == "user" {
			return
		}
	}
}

func (s *agentSession) approvalFor(kind string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch s.approval {
	case "auto":
		return false
	case "auto-edit":
		return kind == "command"
	}
	return true
}

// agentAsk waits for the user to approve a step (if needed).
func (a *App) agentAsk(ctx context.Context, s *agentSession, id string, need bool) bool {
	if !need {
		return true
	}
	s.mu.Lock()
	unattended := s.unattended
	s.mu.Unlock()
	if unattended {
		s.update(id, func(it *AgentItem) {
			it.Status = "rejected"
			it.Output = "Declined automatically: nobody is watching this test run."
		})
		return false
	}
	ch := make(chan bool, 1)
	s.mu.Lock()
	s.pending[id] = ch
	s.version++
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.pending, id)
		s.mu.Unlock()
	}()
	var ok bool
	select {
	case ok = <-ch:
	case <-ctx.Done():
		ok = false
	}
	if !ok {
		s.update(id, func(it *AgentItem) { it.Status = "rejected" })
	}
	return ok
}

func finishTool(s *agentSession, id, out string, err error) string {
	if err != nil {
		s.update(id, func(it *AgentItem) { it.Status = "error"; it.Output = err.Error() })
		return "Error: " + err.Error()
	}
	if len(out) > maxToolOut {
		out = out[:maxToolOut] + "\n…(output cut off)"
	}
	ui := out
	if len(ui) > 6000 {
		ui = ui[:6000] + "\n…"
	}
	s.update(id, func(it *AgentItem) {
		it.Status = "done"
		it.Output = ui
	})
	if out == "" {
		return "(no output)"
	}
	return out
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return "…" + s[len(s)-n:]
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// safeJoin resolves a project-relative path and refuses anything outside it.
func safeJoin(root, rel string) (string, error) {
	rel = strings.TrimSpace(strings.ReplaceAll(rel, "\\", "/"))
	if rel == "" {
		return "", errors.New("missing file path")
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	var full string
	if filepath.IsAbs(filepath.FromSlash(rel)) {
		full = filepath.Clean(filepath.FromSlash(rel))
	} else {
		full = filepath.Join(rootAbs, filepath.FromSlash(rel))
	}
	if !within(rootAbs, full) {
		return "", fmt.Errorf("%s is outside the project folder", rel)
	}
	if r := relTo(rootAbs, full); r != "." {
		for _, part := range strings.Split(r, "/") {
			if strings.Contains(part, ":") {
				return "", fmt.Errorf("%s isn't an allowed file name", rel)
			}
			if runtime.GOOS == "windows" {
				base := strings.ToUpper(strings.TrimRight(strings.SplitN(part, ".", 2)[0], " "))
				if winReserved[base] {
					return "", fmt.Errorf("%s uses a name Windows reserves for devices", rel)
				}
			}
		}
	}
	// Follow symlinks and junctions for the deepest part that exists, so a
	// link inside the project can't lead outside it (even for new files).
	rr, _ := filepath.EvalSymlinks(rootAbs)
	if rr == "" {
		rr = rootAbs
	}
	for p := full; ; p = filepath.Dir(p) {
		if real, err := filepath.EvalSymlinks(p); err == nil {
			if !within(rr, real) {
				return "", fmt.Errorf("%s points outside the project folder", rel)
			}
			break
		}
		if !within(rootAbs, p) || filepath.Dir(p) == p {
			break
		}
	}
	return full, nil
}

var winReserved = map[string]bool{"CON": true, "PRN": true, "AUX": true, "NUL": true, "CONIN$": true, "CONOUT$": true,
	"COM1": true, "COM2": true, "COM3": true, "COM4": true, "COM5": true, "COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true, "LPT5": true, "LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true}

// relTo returns full relative to root, with forward slashes.
func relTo(root, full string) string {
	ra, _ := filepath.Abs(root)
	r, err := filepath.Rel(ra, full)
	if err != nil {
		return filepath.ToSlash(full)
	}
	return filepath.ToSlash(r)
}

func within(root, p string) bool {
	r, err := filepath.Rel(root, p)
	if err != nil {
		return false
	}
	return r == "." || (!strings.HasPrefix(r, ".."+string(filepath.Separator)) && r != ".." && !filepath.IsAbs(r))
}

var skipDirs = map[string]bool{sandboxDir: true, "node_modules": true, ".git": true, "__pycache__": true, ".venv": true, "venv": true, ".next": true, "dist": true, "build": true, "target": true, ".idea": true, ".vs": true, "bin": true, "obj": true}

func listTree(root, rel string, depth, limit int, prot func(string) Protection) (string, error) {
	base, err := safeJoin(root, rel)
	if err != nil {
		return "", err
	}
	st, err := os.Stat(base)
	if err != nil {
		return "", fmt.Errorf("%s doesn't exist", rel)
	}
	if !st.IsDir() {
		return "", fmt.Errorf("%s is a file, not a folder", rel)
	}
	var b strings.Builder
	count := 0
	var walk func(dir, indent string, d int)
	walk = func(dir, indent string, d int) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		sort.Slice(entries, func(i, j int) bool {
			if entries[i].IsDir() != entries[j].IsDir() {
				return entries[i].IsDir()
			}
			return strings.ToLower(entries[i].Name()) < strings.ToLower(entries[j].Name())
		})
		for _, e := range entries {
			if count >= limit {
				return
			}
			count++
			if e.IsDir() {
				if skipDirs[e.Name()] {
					fmt.Fprintf(&b, "%s%s/ (skipped)\n", indent, e.Name())
					continue
				}
				fmt.Fprintf(&b, "%s%s/\n", indent, e.Name())
				if d > 1 {
					walk(filepath.Join(dir, e.Name()), indent+"  ", d-1)
				}
			} else {
				size := ""
				if info, err := e.Info(); err == nil {
					size = " (" + humanBytes(info.Size()) + ")"
				}
				mark := ""
				if prot != nil {
					switch pr := prot(relTo(root, filepath.Join(dir, e.Name()))); {
					case pr.Hidden:
						mark, size = " [hidden]", ""
					case pr.Locked:
						mark = " [protected]"
					}
				}
				fmt.Fprintf(&b, "%s%s%s%s\n", indent, e.Name(), size, mark)
			}
		}
	}
	walk(base, "", depth)
	if count == 0 {
		return "(empty folder)", nil
	}
	if count >= limit {
		b.WriteString("…(more files not shown)\n")
	}
	return b.String(), nil
}

func isProbablyText(b []byte) bool {
	if len(b) > 8000 {
		b = b[:8000]
	}
	return !bytes.Contains(b, []byte{0})
}

func readNumbered(root, rel string, start, end int) (string, error) {
	full, err := safeJoin(root, rel)
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(full)
	if err != nil {
		return "", fmt.Errorf("couldn't read %s", rel)
	}
	if !isProbablyText(b) {
		return "", fmt.Errorf("%s isn't a text file", rel)
	}
	lines := strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
	if start < 1 {
		start = 1
	}
	if end < 1 || end > len(lines) {
		end = len(lines)
	}
	if end-start > 1500 {
		end = start + 1500
	}
	var out strings.Builder
	for i := start; i <= end && i <= len(lines); i++ {
		fmt.Fprintf(&out, "%5d  %s\n", i, lines[i-1])
	}
	if end < len(lines) {
		fmt.Fprintf(&out, "…(%d more lines; use start_line to read further)\n", len(lines)-end)
	}
	return out.String(), nil
}

func searchFiles(ctx context.Context, root, rel, pattern string, prot func(string) Protection) (string, error) {
	if pattern == "" {
		return "", errors.New("missing search text")
	}
	re, err := regexp.Compile("(?i)" + pattern)
	if err != nil {
		re = regexp.MustCompile("(?i)" + regexp.QuoteMeta(pattern))
	}
	if rel == "" {
		rel = "."
	}
	base, err := safeJoin(root, rel)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	matches, files := 0, 0
	_ = filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		if err != nil || ctx.Err() != nil || matches >= 150 || files > 5000 {
			return filepath.SkipDir
		}
		if d.IsDir() {
			if skipDirs[d.Name()] && p != base {
				return filepath.SkipDir
			}
			return nil
		}
		files++
		if prot != nil && prot(relTo(root, p)).Hidden {
			return nil
		}
		if info, err := d.Info(); err != nil || info.Size() > 2<<20 {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil || !isProbablyText(b) {
			return nil
		}
		relp, _ := filepath.Rel(root, p)
		for i, line := range strings.Split(string(b), "\n") {
			if re.MatchString(line) {
				l := strings.TrimRight(line, "\r")
				if len(l) > 240 {
					l = l[:240] + "…"
				}
				fmt.Fprintf(&out, "%s:%d: %s\n", filepath.ToSlash(relp), i+1, l)
				matches++
				if matches >= 150 {
					break
				}
			}
		}
		return nil
	})
	if matches == 0 {
		return "No matches.", nil
	}
	if matches >= 150 {
		out.WriteString("…(more matches not shown; search for something more specific)\n")
	}
	return out.String(), nil
}

func (a *App) runShell(ctx context.Context, dir, command string, timeout time.Duration) (string, error) {
	out, code, err := a.runShellExit(ctx, dir, command, timeout)
	if err == nil && code != 0 {
		out = fmt.Sprintf("%s\n(exit code %d)", out, code)
	}
	return out, err
}

// runShellExit runs a command in a project and returns its output and exit code.
func (a *App) runShellExit(ctx context.Context, dir, command string, timeout time.Duration) (string, int, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	pre := prepareCommand(ctx, dir, command, a.isolationFor(dir))
	c, note := a.projectCommand(dir, command)
	var buf bytes.Buffer
	buf.WriteString(pre + note)
	c.Stdout, c.Stderr = &buf, &buf
	c.Stdin = nil
	// If the command leaves programs running that still hold its output
	// open, don't wait for them; they're stopped below.
	c.WaitDelay = 2 * time.Second
	g, err := startGrouped(c)
	if err != nil {
		return "", -1, err
	}
	defer g.Close() // stops anything the command left running
	done := make(chan error, 1)
	go func() { done <- c.Wait() }()
	select {
	case err = <-done:
	case <-ctx.Done():
		g.Close()
		<-done
		out := buf.String()
		if ctx.Err() == context.DeadlineExceeded {
			return out + fmt.Sprintf("\n(The command took longer than %s and was stopped, along with everything it started. If it's a server or watcher, ask the user to start it with the Run button instead.)", timeout), -1, nil
		}
		return out, -1, errors.New("stopped")
	}
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil
	}
	if n := g.Running(); n > 0 {
		buf.WriteString(fmt.Sprintf("\n(This command left %d program(s) running in the background; they were stopped. To keep a server running, ask the user to use the Run button.)", n))
	}
	out := buf.String()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return out, ee.ExitCode(), nil
		}
		return out, -1, err
	}
	if strings.TrimSpace(out) == "" {
		out = "(finished with no output)"
	}
	return out, 0, nil
}

// unifiedDiff makes a small line diff for showing proposed changes.
func unifiedDiff(a, b string, ctxLines int) string {
	al := strings.Split(strings.ReplaceAll(a, "\r\n", "\n"), "\n")
	bl := strings.Split(strings.ReplaceAll(b, "\r\n", "\n"), "\n")
	if a == "" {
		al = nil
	}
	if len(al)*len(bl) > 4_000_000 {
		return fmt.Sprintf("(large change: %d lines → %d lines)", len(al), len(bl))
	}
	// LCS table
	n, m := len(al), len(bl)
	dp := make([][]int32, n+1)
	for i := range dp {
		dp[i] = make([]int32, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if al[i] == bl[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	type op struct {
		k    byte
		text string
	}
	var ops []op
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case al[i] == bl[j]:
			ops = append(ops, op{' ', al[i]})
			i++
			j++
		case dp[i+1][j] >= dp[i][j+1]:
			ops = append(ops, op{'-', al[i]})
			i++
		default:
			ops = append(ops, op{'+', bl[j]})
			j++
		}
	}
	for ; i < n; i++ {
		ops = append(ops, op{'-', al[i]})
	}
	for ; j < m; j++ {
		ops = append(ops, op{'+', bl[j]})
	}
	// keep only changes with context
	keep := make([]bool, len(ops))
	for k, o := range ops {
		if o.k != ' ' {
			for x := max(0, k-ctxLines); x <= min(len(ops)-1, k+ctxLines); x++ {
				keep[x] = true
			}
		}
	}
	var out strings.Builder
	lines := 0
	for k, o := range ops {
		if !keep[k] {
			if k > 0 && keep[k-1] {
				out.WriteString("@@\n")
			}
			continue
		}
		out.WriteByte(o.k)
		out.WriteString(o.text)
		out.WriteByte('\n')
		lines++
		if lines > 600 {
			out.WriteString("…(diff cut off)\n")
			break
		}
	}
	res := strings.TrimSuffix(out.String(), "@@\n")
	if res == "" {
		return "(no changes)"
	}
	return res
}
