package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// ---------- built-in chat (talks straight to Ollama) ----------

type ChatMessage struct {
	Role     string   `json:"role"`
	Content  string   `json:"content"`
	Thinking string   `json:"thinking,omitempty"`
	ThinkMs  int64    `json:"thinkMs,omitempty"`  // how long it thought, for "Thought for 12s"
	Files    []string `json:"files,omitempty"`    // names of attached files, for display
	Images   []string `json:"images,omitempty"`   // pictures (base64 JPEG/PNG) for models that can see
	Greeting bool     `json:"greeting,omitempty"` // a character's opening message
	Spoken   bool     `json:"spoken,omitempty"`   // you said this with the microphone
	Char     string   `json:"char,omitempty"`     // which character wrote this reply (greetings in group chats)
	Scene    bool     `json:"scene,omitempty"`    // a group-chat reply: lines like "[Name] text"
}

type Chat struct {
	ID          string            `json:"id"`
	Title       string            `json:"title"`
	Model       string            `json:"model"`
	Updated     time.Time         `json:"updated"`
	Voice       string            `json:"voice,omitempty"`       // voice for reading this chat aloud ("win:…" or "mynah:…")
	Char        string            `json:"character,omitempty"`   // character id (see characters.go)
	Cast        []string          `json:"cast,omitempty"`        // more characters in a group chat (ids; "" = the plain assistant)
	CastVoices  map[string]string `json:"castVoices,omitempty"`  // each group member's voice in this chat
	Summary     string            `json:"summary,omitempty"`     // the AI's summary of older messages (when the chat got long)
	SummaryUpTo int               `json:"summaryUpTo,omitempty"` // messages before this index are covered by Summary
	Messages    []ChatMessage     `json:"messages,omitempty"`
}

var chatIDRe = regexp.MustCompile(`^[a-f0-9]{8,32}$`)

func (a *App) chatDir() string { return filepath.Join(a.dataDir, "chats") }

func (a *App) listChats() []Chat {
	out := []Chat{}
	entries, _ := os.ReadDir(a.chatDir())
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(a.chatDir(), e.Name()))
		if err != nil {
			continue
		}
		var c Chat
		if json.Unmarshal(b, &c) == nil {
			c.Messages = nil
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Updated.After(out[j].Updated) })
	return out
}

func (a *App) getChat(id string) (*Chat, error) {
	if !chatIDRe.MatchString(id) {
		return nil, errors.New("bad chat id")
	}
	b, err := os.ReadFile(filepath.Join(a.chatDir(), id+".json"))
	if err != nil {
		return nil, errors.New("chat not found")
	}
	var c Chat
	return &c, json.Unmarshal(b, &c)
}

func (a *App) saveChat(c *Chat) error {
	if c.ID == "" {
		c.ID = newToken()
	}
	if !chatIDRe.MatchString(c.ID) {
		return errors.New("bad chat id")
	}
	if c.Title == "" {
		for _, m := range c.Messages {
			if m.Role == "user" {
				t := strings.Join(strings.Fields(m.Content), " ")
				if r := []rune(t); len(r) > 60 {
					t = string(r[:60]) + "…"
				}
				c.Title = t
				break
			}
		}
	}
	c.Updated = time.Now()
	_ = os.MkdirAll(a.chatDir(), 0o755)
	b, _ := json.Marshal(c)
	return os.WriteFile(filepath.Join(a.chatDir(), c.ID+".json"), b, 0o600)
}

func (a *App) deleteChat(id string) error {
	if !chatIDRe.MatchString(id) {
		return errors.New("bad chat id")
	}
	return os.Remove(filepath.Join(a.chatDir(), id+".json"))
}

const chatSystemPrompt = "You are a helpful assistant running locally on the user's own computer. " +
	"You are especially good at programming: explain clearly, keep answers focused, and put code in fenced code blocks with the language name."

// handleChatStream relays Ollama's streaming /api/chat to the page as NDJSON.
func (a *App) handleChatStream(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "POST only", 405)
		return
	}
	var req struct {
		Model    string        `json:"model"`
		Messages []ChatMessage `json:"messages"`
		Think    *bool         `json:"think"`
		Char     string        `json:"character"`
		Speaker  *string       `json:"speaker"`  // group chats: "__scene__" (one reply with everyone's lines)
		Cast     []string      `json:"cast"`     // everyone in the group, in order
		Continue bool          `json:"continue"` // group chats: keep the scene going without a new message
		Summary  string        `json:"summary"`  // summary of older messages that aren't sent any more
		Strict   bool          `json:"strict"`   // the last reply broke character: remind more firmly
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<20)).Decode(&req); err != nil || !validModelName(req.Model) {
		http.Error(w, "bad request", 400)
		return
	}
	system := chatSystemPrompt
	if ch := a.character(req.Char); ch != nil {
		system = ch.systemPrompt()
	}
	group := req.Speaker != nil && len(req.Cast) > 1
	if group {
		system = a.scenePrompt(req.Cast)
	}
	opts := a.cfg.get().ChatOpts
	var sounds []string
	if !opts.NoSounds {
		if opts.GameSounds {
			sounds = gameSoundTags // the Sound board plays them with any voice
		} else if ok, tags := a.soundTagsLive(); ok {
			sounds = tags
		}
	}
	system += opts.rules(group, sounds)
	if sum := strings.TrimSpace(req.Summary); sum != "" {
		system += "\n\nSummary of the earlier part of this conversation (the older messages themselves are no longer shown to you):\n" + sum
	}
	msgs := []map[string]any{{"role": "system", "content": system}}
	if group {
		msgs = append(msgs, a.sceneHistory(req.Messages)...)
		if req.Continue || len(msgs) == 1 || msgs[len(msgs)-1]["role"] != "user" {
			msgs = append(msgs, map[string]any{"role": "user", "content": "(Keep the conversation going: let the characters talk to each other for a little while, then stop at a natural point where the user might want to join in.)"})
		}
	}
	for _, m := range req.Messages {
		if group {
			break
		}
		if (m.Role == "user" || m.Role == "assistant") && (strings.TrimSpace(m.Content) != "" || len(m.Images) > 0) {
			mm := map[string]any{"role": m.Role, "content": m.Content}
			if len(m.Images) > 0 && m.Role == "user" {
				imgs := make([]string, 0, len(m.Images))
				for _, im := range m.Images {
					if i := strings.Index(im, "base64,"); i >= 0 {
						im = im[i+7:] // accept data: URLs too
					}
					imgs = append(imgs, im)
				}
				mm["images"] = imgs
			}
			msgs = append(msgs, mm)
		}
	}
	a.addReminder(msgs, req.Char, req.Cast, group, req.Strict)
	a.makeRoomForModel(req.Model)
	body := map[string]any{"model": req.Model, "messages": msgs, "stream": true}
	if req.Think != nil && (!*req.Think || a.modelCan(req.Model, "thinking")) {
		body["think"] = *req.Think
	}
	o := map[string]any{}
	if n := a.cfg.get().ContextLength; n > 0 {
		o["num_ctx"] = n
	}
	if t, ok := opts.temperature(); ok {
		o["temperature"] = t
	}
	if len(o) > 0 {
		body["options"] = o
	}
	b, _ := json.Marshal(body)
	up, _ := http.NewRequestWithContext(r.Context(), "POST", a.ollama.base+"/api/chat", bytes.NewReader(b))
	up.Header.Set("Content-Type", "application/json")
	resp, err := a.ollama.hc.Do(up)
	if err != nil {
		writeNDJSONError(w, "The AI engine isn't running. Start it from the Health page.")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		e := apiError(resp)
		// Models without reasoning support reject the think flag; retry once without it.
		if req.Think != nil && strings.Contains(strings.ToLower(e.Error()), "think") {
			delete(body, "think")
			b, _ = json.Marshal(body)
			up2, _ := http.NewRequestWithContext(r.Context(), "POST", a.ollama.base+"/api/chat", bytes.NewReader(b))
			up2.Header.Set("Content-Type", "application/json")
			if resp2, err2 := a.ollama.hc.Do(up2); err2 == nil && resp2.StatusCode == 200 {
				defer resp2.Body.Close()
				relayStream(w, resp2)
				return
			}
		}
		writeNDJSONError(w, e.Error())
		return
	}
	relayStream(w, resp)
}

// relayStream passes Ollama's stream on to the page. Reasoning that a model
// writes inline as <think>…</think> is moved to the "thinking" field, so the
// page can show it as live thinking instead of as part of the answer.
func relayStream(w http.ResponseWriter, resp *http.Response) {
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-store")
	fl, _ := w.(http.Flusher)
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	var split thinkSplitter
	for sc.Scan() {
		line := sc.Bytes()
		var chunk map[string]any
		if json.Unmarshal(line, &chunk) == nil {
			if m, ok := chunk["message"].(map[string]any); ok {
				c, _ := m["content"].(string)
				t, _ := m["thinking"].(string)
				nc, nt := split.Feed(c)
				if done, _ := chunk["done"].(bool); done {
					fc, ft := split.Flush()
					nc, nt = nc+fc, nt+ft
				}
				if nc != c || nt != "" {
					m["content"], m["thinking"] = nc, t+nt
					if b, err := json.Marshal(chunk); err == nil {
						line = b
					}
				}
			}
		}
		_, _ = w.Write(append(line, '\n'))
		if fl != nil {
			fl.Flush()
		}
	}
}

func writeNDJSONError(w http.ResponseWriter, msg string) {
	w.Header().Set("Content-Type", "application/x-ndjson")
	b, _ := json.Marshal(map[string]string{"error": msg})
	_, _ = w.Write(append(b, '\n'))
}

// ---------- OpenCode's graphical interface (`opencode web`) ----------

type webSession struct {
	port   int
	cmd    *exec.Cmd
	dir    string
	exited chan struct{}
}

var (
	webMu       sync.Mutex
	webSessions = map[string]*webSession{} // key: project folder
)

// opencodeConfig builds the provider config OpenCode needs to use Ollama.
// It's passed via OPENCODE_CONFIG_CONTENT (the same way `ollama launch`
// does it), so the user's own opencode.json is never touched.
func (a *App) opencodeConfig(model string) string {
	ctx := a.cfg.get().ContextLength
	if ctx == 0 {
		fmt.Sscan(getUserEnv("OLLAMA_CONTEXT_LENGTH"), &ctx)
	}
	if ctx == 0 {
		ctx = 32768
	}
	models := map[string]any{}
	add := func(name string) {
		title := name
		if c := catalogEntry(name); c != nil {
			title = c.Title
		}
		models[name] = map[string]any{"name": title + " (local)", "limit": map[string]int{"context": ctx, "output": 8192}}
	}
	if ms, err := a.ollama.Models(); err == nil {
		for _, m := range ms {
			add(m.Name)
		}
	}
	add(model)
	cfg := map[string]any{
		"$schema": "https://opencode.ai/config.json",
		"provider": map[string]any{
			"ollama": map[string]any{
				"npm":     "@ai-sdk/openai-compatible",
				"name":    "Ollama (this computer)",
				"options": map[string]any{"baseURL": a.ollama.base + "/v1"},
				"models":  models,
			},
		},
		"model":       "ollama/" + model,
		"small_model": "ollama/" + model,
		"share":       "disabled",
	}
	if a.cfg.get().Offline {
		cfg["autoupdate"] = false
	}
	b, _ := json.Marshal(cfg)
	return string(b)
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

func waitForPort(port int, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 500*time.Millisecond); err == nil {
			c.Close()
			return true
		}
		time.Sleep(400 * time.Millisecond)
	}
	return false
}

func closed(c chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}

var errNeedsOpenCode = errors.New("needs-opencode")

// launchWeb starts OpenCode's web UI in the project folder and opens it in
// an app window. Re-uses a running server for the same folder.
func (a *App) launchWeb(dir, model, title string) error {
	if a.cfg.get().Offline {
		return errors.New("OpenCode's window loads its interface from the internet, so it can't run in offline mode. Use the built-in assistant (Code page) or the Terminal option")
	}
	oc := findOpenCode()
	if oc == "" {
		return errNeedsOpenCode
	}
	key := strings.ToLower(filepath.Clean(dir))
	webMu.Lock()
	s := webSessions[key]
	webMu.Unlock()
	if s != nil && !closed(s.exited) && waitForPort(s.port, time.Second) {
		return openAppWindow(fmt.Sprintf("http://127.0.0.1:%d/", s.port), filepath.Join(a.dataDir, "opencode-window"))
	}
	// `opencode serve` runs headless; if it serves the web UI we show it in
	// our own app window. Otherwise fall back to `opencode web`, which opens
	// the default browser by itself.
	start := func(sub string) (*webSession, error) {
		port, err := freePort()
		if err != nil {
			return nil, err
		}
		cmd := hiddenCmd(oc, sub, "--port", fmt.Sprint(port), "--hostname", "127.0.0.1")
		cmd.Dir = dir
		cmd.Env = append(a.engineEnv(), "OPENCODE_CONFIG_CONTENT="+a.opencodeConfig(model))
		logPath := filepath.Join(a.dataDir, "opencode.log")
		lf, lerr := os.Create(logPath)
		if lerr == nil {
			cmd.Stdout, cmd.Stderr = lf, lf
		}
		if err := cmd.Start(); err != nil {
			if lf != nil {
				lf.Close()
			}
			return nil, fmt.Errorf("couldn't start OpenCode (%s): %w", oc, err)
		}
		s := &webSession{port: port, cmd: cmd, dir: dir, exited: make(chan struct{})}
		webMu.Lock()
		webSessions[key] = s
		webMu.Unlock()
		go func() {
			_ = cmd.Wait()
			if lf != nil {
				lf.Close()
			}
			close(s.exited)
			webMu.Lock()
			if webSessions[key] == s {
				delete(webSessions, key)
			}
			webMu.Unlock()
		}()
		ok := make(chan bool, 1)
		go func() { ok <- waitForPort(port, 60*time.Second) }()
		select {
		case good := <-ok:
			if good {
				return s, nil
			}
			_ = killTree(cmd.Process.Pid)
			return nil, fmt.Errorf("OpenCode didn't start within a minute.%s", logTail(logPath))
		case <-s.exited:
			return nil, fmt.Errorf("OpenCode closed right after starting.%s", logTail(logPath))
		}
	}
	s, err := start("serve")
	if err != nil {
		return err
	}
	url := fmt.Sprintf("http://127.0.0.1:%d/", s.port)
	if servesHTML(url) {
		a.jobs.log("ok", "Opened OpenCode (%s) in %s with %s", title, dir, model)
		return openAppWindow(url, filepath.Join(a.dataDir, "opencode-window"))
	}
	_ = killTree(s.cmd.Process.Pid)
	if _, err := start("web"); err != nil {
		return err
	}
	a.jobs.log("ok", "Opened OpenCode (%s) in your browser, in %s with %s", title, dir, model)
	return nil
}

func logTail(path string) string {
	time.Sleep(300 * time.Millisecond)
	b, err := os.ReadFile(path)
	if err != nil || len(bytes.TrimSpace(b)) == 0 {
		return ""
	}
	lines := strings.Split(strings.TrimSpace(strings.ReplaceAll(string(b), "\r", "")), "\n")
	if len(lines) > 6 {
		lines = lines[len(lines)-6:]
	}
	return "\nOpenCode said:\n" + strings.Join(lines, "\n")
}

func servesHTML(url string) bool {
	c := &http.Client{Timeout: 8 * time.Second, Transport: &http.Transport{Proxy: nil}}
	resp, err := c.Get(url)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == 200 && strings.Contains(resp.Header.Get("Content-Type"), "text/html")
}

func stopWebSessions() {
	webMu.Lock()
	defer webMu.Unlock()
	for k, s := range webSessions {
		if s.cmd.Process != nil {
			_ = killTree(s.cmd.Process.Pid)
		}
		delete(webSessions, k)
	}
}

func webSessionCount() int {
	webMu.Lock()
	defer webMu.Unlock()
	return len(webSessions)
}

// ---------- group chats: several characters in one conversation ----------

func (a *App) speakerName(id string) string {
	if ch := a.character(id); ch != nil {
		return ch.Name
	}
	return "Assistant"
}

// ---------- scenes: one reply that holds every character's lines ----------

const sceneSpeaker = "__scene__"

// scenePrompt asks for a reply written as "[Name] line" for each character,
// following each one's own instructions.
func (a *App) scenePrompt(cast []string) string {
	var b strings.Builder
	var names []string
	b.WriteString("You are writing a group conversation between the user and these characters. Play all of them.\n\n")
	for _, id := range cast {
		name := a.speakerName(id)
		names = append(names, name)
		b.WriteString("[" + name + "]\n")
		if ch := a.character(id); ch != nil {
			if in := strings.TrimSpace(ch.Instructions); in != "" {
				b.WriteString(in + "\n")
			}
			if ex := ch.exampleLines(); len(ex) > 0 {
				b.WriteString("How " + ch.Name + " talks, for example: " + strings.Join(ex, " / ") + "\n")
			}
			if ch.StayInRole {
				b.WriteString("(Always stays in character.)\n")
			}
		} else {
			b.WriteString("A friendly, helpful assistant.\n")
		}
		b.WriteString("\n")
	}
	b.WriteString("How to write your reply (the app depends on this):\n")
	b.WriteString("- Start every line with the speaker's name in square brackets, then what they say. For example:\n")
	for i, n := range names {
		if i > 2 {
			break
		}
		b.WriteString("  [" + n + "] …\n")
	}
	b.WriteString("- Only use these names: " + strings.Join(names, ", ") + ". Never write lines for the user.\n")
	b.WriteString("- Each character follows their own instructions above and keeps their own personality.\n")
	b.WriteString("- The characters can answer the user, talk to each other, agree or disagree. Not everyone has to speak every time.\n")
	b.WriteString("- Keep lines natural and fairly short, like real conversation. Usually 2 to 6 lines in total.\n")
	b.WriteString("- Nothing outside the bracketed lines. Actions can go in *asterisks* inside a line.\n")
	b.WriteString("- When the feeling matters, add a mood after the name and it changes how the line is spoken: [" + names[0] + ", angry] … " +
		"Moods: calm, whispering, sad, tired, happy, excited, surprised, curious, sarcastic, nervous, scared, angry, shouting, furious, terrified, crying. Leave it out for ordinary lines.\n")
	b.WriteString("- Code, if any, goes in fenced code blocks inside the line of whoever writes it.")
	return b.String()
}

// sceneHistory: the user's messages, and earlier replies as "[Name] line" text.
func (a *App) sceneHistory(in []ChatMessage) []map[string]any {
	var out []map[string]any
	for _, m := range in {
		if strings.TrimSpace(m.Content) == "" && len(m.Images) == 0 {
			continue
		}
		role, content := m.Role, m.Content
		switch {
		case m.Role == "user":
		case m.Role == "assistant" && m.Scene:
		case m.Role == "assistant":
			// A greeting or an older one-character reply: tag it with its speaker.
			content = "[" + a.speakerName(m.Char) + "] " + m.Content
		default:
			continue
		}
		if n := len(out); n > 0 && out[n-1]["role"] == role && len(m.Images) == 0 {
			out[n-1]["content"] = out[n-1]["content"].(string) + "\n" + content
			continue
		}
		mm := map[string]any{"role": role, "content": content}
		if len(m.Images) > 0 {
			imgs := make([]string, 0, len(m.Images))
			for _, im := range m.Images {
				if i := strings.Index(im, "base64,"); i >= 0 {
					im = im[i+7:]
				}
				imgs = append(imgs, im)
			}
			mm["images"] = imgs
		}
		out = append(out, mm)
	}
	return out
}

// ---------- summarizing long chats ----------

// summarizeChat asks the model for a short summary of msgs (plus any earlier
// summary), so long chats keep the gist after the model's memory fills up.
func (a *App) summarizeChat(ctx context.Context, model, previous string, msgs []ChatMessage) (string, error) {
	if !validModelName(model) {
		return "", errors.New("pick a model first")
	}
	var t strings.Builder
	if previous != "" {
		t.WriteString("Earlier summary:\n" + previous + "\n\nWhat was said after that:\n")
	}
	for _, m := range msgs {
		who := "User"
		if m.Role == "assistant" {
			who = "Assistant"
			if m.Char != "" && !m.Scene {
				who = a.speakerName(m.Char)
			}
		}
		c := fileListRe.ReplaceAllString(m.Content, "(attached files) ")
		if len(c) > 6000 {
			c = c[:6000] + " …"
		}
		t.WriteString(who + ": " + c + "\n\n")
	}
	body := map[string]any{
		"model":  model,
		"stream": false,
		"think":  false,
		"messages": []map[string]string{
			{"role": "system", "content": "You write summaries of conversations so they can be continued later. Keep: names and who is who, " +
				"facts the user shared about themselves, decisions, promises, open questions, where any story, game or task currently stands, " +
				"and any rules or preferences the user asked for. Write plain notes, under 250 words. No introduction."},
			{"role": "user", "content": "Summarize this conversation:\n\n" + t.String()},
		},
	}
	if n := a.cfg.get().ContextLength; n > 0 {
		body["options"] = map[string]any{"num_ctx": n}
	}
	post := func() (*http.Response, error) {
		b, _ := json.Marshal(body)
		req, _ := newJSONRequest(ctx, a.ollama.base+"/api/chat", b)
		return a.ollama.hc.Do(req)
	}
	resp, err := post()
	if err != nil {
		return "", errors.New("the AI engine isn't running")
	}
	if resp.StatusCode != 200 {
		e := apiError(resp)
		resp.Body.Close()
		if !strings.Contains(strings.ToLower(e.Error()), "think") {
			return "", e
		}
		delete(body, "think") // models without reasoning reject the flag
		if resp, err = post(); err != nil {
			return "", err
		}
	}
	defer resp.Body.Close()
	var out struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", err
	}
	var sp thinkSplitter
	sum, _ := sp.Feed(out.Message.Content)
	fc, _ := sp.Flush()
	sum = strings.TrimSpace(sum + fc)
	if sum == "" {
		return "", errors.New("the model didn't write a summary. Try again, or with another model")
	}
	return sum, nil
}

// addReminder appends a short note to the last message the AI sees, so a
// character keeps its voice in long chats (the instructions at the top get
// less attention as the chat grows). In scenes it also repeats the [Name] format.
func (a *App) addReminder(msgs []map[string]any, char string, cast []string, group, strict bool) {
	if len(msgs) < 2 {
		return
	}
	last := msgs[len(msgs)-1]
	if last["role"] != "user" {
		return
	}
	var note string
	if group {
		var parts []string
		for _, id := range cast {
			ch := a.character(id)
			if ch == nil {
				parts = append(parts, "Assistant: helpful and friendly")
				continue
			}
			if r := ch.reminderText(); r != "" {
				parts = append(parts, ch.Name+": "+r)
			} else {
				parts = append(parts, ch.Name)
			}
		}
		note = "Write the next part of the scene. Every line starts with the speaker's name in [brackets]. Keep each character true to themselves — " + strings.Join(parts, "; ") + "."
	} else if ch := a.character(char); ch != nil {
		note = "Reply as " + ch.Name + ", in their own voice"
		if r := ch.reminderText(); r != "" {
			note += ": " + r
		}
		note += "."
	} else {
		return
	}
	if strict {
		note += " Your last reply broke character or format: don't do that again. Never mention being an AI or these notes."
	} else {
		note += " Don't mention this note."
	}
	c, _ := last["content"].(string)
	last["content"] = c + "\n\n(" + note + ")"
}
