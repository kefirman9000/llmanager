package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const minLaunchVersion = "0.15.0" // first Ollama with `ollama launch`

var theApp *App

type App struct {
	dataDir  string
	token    string
	iconPath string
	port     int
	noWindow bool

	previewPort int
	previewKey  string

	cfg    *configStore
	ollama *ollamaClient
	jobs   *jobManager

	lastPing    atomic.Int64
	pendingOpen atomic.Value
	pendingPage atomic.Value
	pagePing    atomic.Int64 // last time a window talked to us (UnixNano)
	notice      atomic.Value // map[string]string shown once by the UI
	quit        chan struct{}
	quitOnce    sync.Once

	mu            sync.Mutex
	latestOllama  string
	latestChecked time.Time
	sys           *SysInfo
}

func newApp(dataDir, token, iconPath string, port int) *App {
	a := &App{
		dataDir: dataDir, token: token, iconPath: iconPath, port: port,
		cfg: loadConfig(dataDir), ollama: newOllamaClient(), jobs: newJobManager(),
		quit: make(chan struct{}),
	}
	a.jobs.notify = func(t, m string) { notify(t, m) }
	return a
}

func (a *App) url() string { return fmt.Sprintf("http://127.0.0.1:%d/", a.port) }

func (a *App) showWindow() {
	go a.checkUpdateIfStale(30 * time.Minute)
	if a.noWindow {
		return
	}
	if err := openAppWindow(a.url(), a.dataDir); err != nil {
		a.jobs.log("error", "Couldn't open the window: %v", err)
	}
}

func (a *App) requestQuit() { a.quitOnce.Do(func() { close(a.quit) }) }

func (a *App) startup() {
	a.startPreviewServer()
	go a.updateLoop()
	go a.autoCleanup()
	go func() {
		si := systemInfo()
		a.mu.Lock()
		a.sys = &si
		a.mu.Unlock()
	}()
	go a.checkLatestOllama()
	c := a.cfg.get()
	if c.StartOllamaOnOpen {
		go func() {
			if cli, appExe := findOllama(); cli != "" || appExe != "" {
				if _, err := a.ollama.Version(2 * time.Second); err != nil {
					a.jobs.log("info", "Starting the AI engine (Ollama)…")
					if err := a.startOllamaAndWait(30 * time.Second); err != nil {
						a.jobs.log("error", "%v", err)
					}
				}
			}
		}()
	}
	// Quit when the window is closed if the user doesn't want a tray icon.
	go func() {
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-a.quit:
				return
			case <-t.C:
				last := a.lastPing.Load()
				if last != 0 && !a.cfg.get().KeepInTray && time.Since(time.Unix(0, last)) > 20*time.Second && !a.anyJobRunning() {
					a.requestQuit()
					return
				}
			}
		}
	}()
}

func (a *App) shutdown() {
	stopWebSessions()
	stopAllRuns()
	agentMu.Lock()
	list := []*agentSession{}
	for _, s := range agentSessions {
		list = append(list, s)
	}
	agentMu.Unlock()
	for _, s := range list {
		a.saveSession(s)
	}
}

func (a *App) anyJobRunning() bool {
	for _, j := range a.jobs.list() {
		if j.Status == "running" {
			return true
		}
	}
	return false
}

func (a *App) sysInfo() SysInfo {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.sys == nil {
		return SysInfo{OS: runtime.GOOS}
	}
	return *a.sys
}

// checkLatestOllama looks up the newest Ollama release (at most every 6h).
func (a *App) checkLatestOllama() {
	if a.cfg.get().Offline {
		return
	}
	a.mu.Lock()
	if time.Since(a.latestChecked) < 6*time.Hour {
		a.mu.Unlock()
		return
	}
	a.latestChecked = time.Now()
	a.mu.Unlock()
	c := &http.Client{Timeout: 10 * time.Second}
	req, _ := http.NewRequest("GET", "https://api.github.com/repos/ollama/ollama/releases/latest", nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := c.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	var r struct {
		Tag string `json:"tag_name"`
	}
	if json.NewDecoder(resp.Body).Decode(&r) == nil && r.Tag != "" {
		a.mu.Lock()
		a.latestOllama = strings.TrimPrefix(r.Tag, "v")
		a.mu.Unlock()
	}
}

// ---------- status ----------

type HealthCheck struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Level    string `json:"level"` // ok | warn | bad | info
	Text     string `json:"text"`
	Fix      string `json:"fix,omitempty"`
	FixLabel string `json:"fixLabel,omitempty"`
}

type ModelView struct {
	Name     string        `json:"name"`
	Title    string        `json:"title"`
	Size     int64         `json:"size"`
	SizeText string        `json:"sizeText"`
	Params   string        `json:"params"`
	Loaded   bool          `json:"loaded"`
	OnGPU    float64       `json:"onGpu"`
	Default  bool          `json:"default"`
	Catalog  *CatalogModel `json:"catalog,omitempty"`
	Thinks   bool          `json:"thinks"` // can show its reasoning
	Vision   bool          `json:"vision"` // can look at pictures
	Tools    bool          `json:"tools"`  // can work on files (built-in assistant)
}

type Status struct {
	App struct {
		Version   string `json:"version"`
		Installed bool   `json:"installed"`
		Exe       string `json:"exe"`
		OS        string `json:"os"`
	} `json:"app"`
	Update UpdateInfo `json:"update"`
	Ollama struct {
		Installed       bool   `json:"installed"`
		Path            string `json:"path"`
		Running         bool   `json:"running"`
		Version         string `json:"version"`
		Latest          string `json:"latest"`
		UpdateAvailable bool   `json:"updateAvailable"`
		LaunchSupported bool   `json:"launchSupported"`
		ModelsDir       string `json:"modelsDir"`
		ContextEnv      string `json:"contextEnv"`
	} `json:"ollama"`
	Agent struct {
		Name      string `json:"name"`
		Installed bool   `json:"installed"`
		Path      string `json:"path"`
	} `json:"agent"`
	System      SysInfo           `json:"system"`
	DiskFree    int64             `json:"diskFree"`
	Models      []ModelView       `json:"models"`
	Catalog     []CatalogModel    `json:"catalog"`
	Recommended CatalogModel      `json:"recommended"`
	ChatCatalog []CatalogModel    `json:"chatCatalog"`
	RecChat     CatalogModel      `json:"recChat"`
	RecContext  int               `json:"recContext"`
	Config      Config            `json:"config"`
	Health      []HealthCheck     `json:"health"`
	Ready       bool              `json:"ready"`
	HasVSCode   bool              `json:"hasVSCode"`
	WebSessions int               `json:"webSessions"`
	PendingOpen string            `json:"pendingOpen"`
	PendingPage string            `json:"pendingPage"`
	Notice      map[string]string `json:"notice,omitempty"`
	ProjectRisk map[string]string `json:"projectRisk"`
	Offline     bool              `json:"offline"`
	NetActivity []string          `json:"netActivity"`
	SysReady    bool              `json:"sysReady"`
}

func (a *App) status() Status {
	var s Status
	cfg := a.cfg.get()
	s.Config = cfg
	s.App.Version = appVersion
	s.App.Installed = isInstalled()
	s.App.Exe, _ = os.Executable()
	s.App.OS = runtime.GOOS

	cli, appExe := findOllama()
	s.Ollama.Installed = cli != "" || appExe != ""
	s.Ollama.Path = cli
	if v, err := a.ollama.Version(1500 * time.Millisecond); err == nil {
		s.Ollama.Running, s.Ollama.Version = true, v
		s.Ollama.Installed = true
	}
	a.mu.Lock()
	s.Ollama.Latest = a.latestOllama
	a.mu.Unlock()
	if s.Ollama.Version != "" {
		s.Ollama.LaunchSupported = versionAtLeast(s.Ollama.Version, minLaunchVersion)
		s.Ollama.UpdateAvailable = s.Ollama.Latest != "" && !versionAtLeast(s.Ollama.Version, s.Ollama.Latest)
	}
	s.Ollama.ModelsDir = ollamaModelsDir()
	s.Ollama.ContextEnv = getUserEnv("OLLAMA_CONTEXT_LENGTH")
	s.DiskFree, _ = diskFree(s.Ollama.ModelsDir)

	s.Agent.Name = "OpenCode"
	s.Agent.Path = findOpenCode()
	s.Agent.Installed = s.Agent.Path != ""
	s.HasVSCode = findVSCode() != ""
	s.WebSessions = webSessionCount()
	if v, ok := a.pendingOpen.Load().(string); ok {
		s.PendingOpen = v
	}
	if v, ok := a.pendingPage.Load().(string); ok {
		s.PendingPage = v
	}
	if v, ok := a.notice.Load().(map[string]string); ok && len(v) > 0 {
		s.Notice = v
	}
	s.Update = a.updateStatus()
	s.ProjectRisk = map[string]string{}
	for _, p := range cfg.Projects {
		if lvl, why := folderRisk(p.Path); lvl != "" {
			s.ProjectRisk[p.ID] = why
		}
	}
	s.Offline = cfg.Offline
	s.NetActivity = []string{}
	for _, j := range a.jobs.list() {
		if j.Status == "running" && (j.Kind == "pull" || j.Kind == "ollama-install") {
			s.NetActivity = append(s.NetActivity, j.Title)
		}
	}

	s.System = a.sysInfo()
	a.mu.Lock()
	s.SysReady = a.sys != nil
	a.mu.Unlock()
	s.Catalog = rateCatalog(s.System.VRAMGB, s.System.RAMGB)
	s.Recommended = recommend(s.System.VRAMGB, s.System.RAMGB)
	s.ChatCatalog = rateChatCatalog(s.System.VRAMGB, s.System.RAMGB)
	s.RecChat = recommendChat(s.System.VRAMGB, s.System.RAMGB)
	s.RecContext = 32768
	if s.System.VRAMGB >= 20 || (s.System.Unified && s.System.RAMGB >= 32) || (cfg.FastMemory && s.System.VRAMGB >= 12) {
		s.RecContext = 65536
	}

	s.Models = []ModelView{}
	if s.Ollama.Running {
		loaded := map[string]RunningModel{}
		if run, err := a.ollama.Running(); err == nil {
			for _, m := range run {
				loaded[m.Name] = m
			}
		}
		if ms, err := a.ollama.Models(); err == nil {
			for _, m := range ms {
				v := ModelView{Name: m.Name, Title: m.Name, Size: m.Size, SizeText: humanBytes(m.Size), Params: m.Details.ParameterSize, Default: m.Name == cfg.DefaultModel,
					Thinks: a.modelCan(m.Name, "thinking"), Tools: a.modelCan(m.Name, "tools"), Vision: a.modelCan(m.Name, "vision")}
				if c := catalogEntry(m.Name); c != nil {
					cc := *c
					cc.Fit, cc.FitText = fitFor(cc, s.System.VRAMGB, s.System.RAMGB)
					v.Catalog, v.Title = &cc, cc.Title
				}
				if r, ok := loaded[m.Name]; ok {
					v.Loaded = true
					if r.Size > 0 {
						v.OnGPU = float64(r.SizeVRAM) / float64(r.Size)
					}
				}
				s.Models = append(s.Models, v)
			}
		}
	}
	s.Health = a.health(&s)
	s.Ready = s.Ollama.Running && s.Ollama.LaunchSupported && a.defaultModelInstalled(&s)
	return s
}

func (a *App) defaultModelInstalled(s *Status) bool {
	for _, m := range s.Models {
		if m.Name == s.Config.DefaultModel || m.Name == s.Config.DefaultModel+":latest" {
			return true
		}
	}
	return false
}

func (a *App) health(s *Status) []HealthCheck {
	var out []HealthCheck
	add := func(h HealthCheck) { out = append(out, h) }

	switch {
	case !s.Ollama.Installed:
		add(HealthCheck{ID: "engine", Title: "AI engine (Ollama)", Level: "bad", Text: "Not installed yet. This is the free program that runs AI models on your computer.", Fix: "install-ollama", FixLabel: "Install it"})
	case !s.Ollama.Running:
		add(HealthCheck{ID: "engine", Title: "AI engine (Ollama)", Level: "bad", Text: "Installed, but not running.", Fix: "start-ollama", FixLabel: "Start it"})
	case !s.Ollama.LaunchSupported:
		add(HealthCheck{ID: "engine", Title: "AI engine (Ollama)", Level: "bad", Text: fmt.Sprintf("Version %s is too old to start the coding assistant. Version %s or newer is needed.", s.Ollama.Version, minLaunchVersion), Fix: "update-ollama", FixLabel: "Update it"})
	case s.Ollama.UpdateAvailable && !s.Offline:
		add(HealthCheck{ID: "engine", Title: "AI engine (Ollama)", Level: "warn", Text: fmt.Sprintf("Running version %s. Version %s is available.", s.Ollama.Version, s.Ollama.Latest), Fix: "update-ollama", FixLabel: "Update"})
	default:
		add(HealthCheck{ID: "engine", Title: "AI engine (Ollama)", Level: "ok", Text: "Running, version " + s.Ollama.Version + "."})
	}

	if s.Ollama.Running {
		switch {
		case len(s.Models) == 0:
			add(HealthCheck{ID: "models", Title: "AI model", Level: "bad", Text: "No models downloaded yet. For this computer we suggest " + s.Recommended.Title + fmt.Sprintf(" (about %.0f GB).", s.Recommended.SizeGB), Fix: "pull-recommended", FixLabel: "Download it"})
		case !a.defaultModelInstalled(s):
			add(HealthCheck{ID: "models", Title: "AI model", Level: "warn", Text: "You have models, but none is picked as the default.", Fix: "pick-default", FixLabel: "Use " + s.Models[0].Title})
		default:
			add(HealthCheck{ID: "models", Title: "AI model", Level: "ok", Text: "Default: " + s.Config.DefaultModel})
		}
	} else {
		add(HealthCheck{ID: "models", Title: "AI model", Level: "info", Text: "We'll check your models once the AI engine is running."})
	}

	ctx := s.Config.ContextLength
	if ctx == 0 {
		fmt.Sscan(s.Ollama.ContextEnv, &ctx)
	}
	switch {
	case ctx == 0:
		add(HealthCheck{ID: "context", Title: "Working memory", Level: "warn", Text: fmt.Sprintf("Using Ollama's small default. The coding assistant works much better with a bigger working memory (%dk suggested for your computer).", s.RecContext/1024), Fix: "set-context-rec", FixLabel: "Set it"})
	case ctx < 32768:
		add(HealthCheck{ID: "context", Title: "Working memory", Level: "warn", Text: fmt.Sprintf("Set to %dk. The coding assistant can lose track of your project below 32k.", ctx/1024), Fix: "set-context-rec", FixLabel: fmt.Sprintf("Use %dk", s.RecContext/1024)})
	default:
		add(HealthCheck{ID: "context", Title: "Working memory", Level: "ok", Text: fmt.Sprintf("%dk tokens.", ctx/1024)})
	}

	if s.System.VRAMGB >= 4 || s.System.Unified {
		if s.Config.FastMemory {
			add(HealthCheck{ID: "fastmem", Title: "Fast memory", Level: "ok", Text: "On: flash attention and an 8-bit memory cache let a bigger working memory fit on your graphics card."})
		} else {
			add(HealthCheck{ID: "fastmem", Title: "Fast memory", Level: "info", Text: "Off. Turning it on roughly halves the graphics memory the working memory needs, so bigger projects fit and replies stay fast. Answers are practically the same.", Fix: "fast-memory-on", FixLabel: "Turn on"})
		}
	}

	if s.Agent.Installed {
		add(HealthCheck{ID: "agent", Title: "Coding assistant (OpenCode)", Level: "ok", Text: "Installed."})
	} else {
		lvl := "info"
		if s.Ollama.Running && a.defaultModelInstalled(s) {
			lvl = "warn"
		}
		add(HealthCheck{ID: "agent", Title: "Coding assistant (OpenCode)", Level: lvl, Text: "Not installed yet. It's needed to work on project files (the Chat page works without it). One-time setup, about a minute.", Fix: "install-opencode", FixLabel: "Install"})
	}

	if s.DiskFree > 0 {
		free := float64(s.DiskFree) / (1 << 30)
		switch {
		case free < 10:
			add(HealthCheck{ID: "disk", Title: "Disk space", Level: "bad", Text: fmt.Sprintf("Only %.0f GB free where models are stored. Most models need 7 to 25 GB.", free)})
		case free < 30:
			add(HealthCheck{ID: "disk", Title: "Disk space", Level: "warn", Text: fmt.Sprintf("%.0f GB free. Enough for one more mid-size model.", free)})
		default:
			add(HealthCheck{ID: "disk", Title: "Disk space", Level: "ok", Text: fmt.Sprintf("%.0f GB free.", free)})
		}
	}

	if s.System.GPU == "" && s.System.OS == "windows" {
		add(HealthCheck{ID: "gpu", Title: "Graphics card", Level: "info", Text: "No dedicated graphics card found. Models will run on the processor, so stick to smaller ones."})
	} else if s.System.GPU != "" && s.System.VRAMGB < 2 {
		add(HealthCheck{ID: "gpu", Title: "Graphics card", Level: "info", Text: s.System.GPU + " shares your system memory, so models run on the processor. Smaller models will feel best."})
	} else if s.System.GPU != "" {
		add(HealthCheck{ID: "gpu", Title: "Graphics card", Level: "ok", Text: fmt.Sprintf("%s with %.0f GB of memory.", s.System.GPU, s.System.VRAMGB)})
	}
	return out
}

// ---------- actions ----------

func str(m map[string]any, k string) string {
	if v, ok := m[k].(string); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

var needsInternet = map[string]string{
	"install-ollama": "install Ollama", "update-ollama": "update Ollama", "pull": "download models",
	"pull-recommended": "download models", "install-opencode": "install OpenCode", "open-url": "open web pages",
	"mynah-update": "update Mynah",
}

func (a *App) action(req map[string]any) (any, error) {
	act := str(req, "action")
	if what, ok := needsInternet[act]; ok && a.cfg.get().Offline {
		return nil, fmt.Errorf("offline mode is on, so the app won't %s. Turn it off in Settings (or with the switch at the bottom left) when you want to go online", what)
	}
	switch act {
	case "install-ollama", "update-ollama":
		title := "Installing the AI engine (Ollama)"
		if act == "update-ollama" {
			title = "Updating the AI engine (Ollama)"
		}
		return a.jobs.start("ollama-install", "", title, a.installOllamaJob), nil

	case "start-ollama":
		return a.jobs.start("ollama-start", "", "Starting the AI engine", func(h *jobHandle) error {
			return a.startOllamaAndWait(45 * time.Second)
		}), nil

	case "stop-ollama":
		_ = stopOllama()
		a.jobs.log("info", "Stopped the AI engine")
		return nil, nil

	case "restart-ollama":
		return a.jobs.start("ollama-start", "", "Restarting the AI engine", func(h *jobHandle) error {
			return a.restartOllama()
		}), nil

	case "pull":
		name := str(req, "model")
		if !validModelName(name) {
			return nil, errors.New("that doesn't look like a model name")
		}
		return a.pullJob(name), nil

	case "pull-recommended":
		s := a.sysInfo()
		return a.pullJob(recommend(s.VRAMGB, s.RAMGB).Name), nil

	case "cancel-job":
		a.jobs.cancel(str(req, "id"))
		return nil, nil

	case "delete-model":
		name := str(req, "model")
		if err := a.ollama.Delete(name); err != nil {
			return nil, err
		}
		a.jobs.log("info", "Deleted model %s", name)
		_ = a.cfg.update(func(c *Config) {
			if c.DefaultModel == name {
				c.DefaultModel = ""
			}
		})
		return nil, nil

	case "unload-model":
		return nil, a.ollama.Unload(str(req, "model"))

	case "test-model":
		name := str(req, "model")
		return a.jobs.start("test", name, "Testing "+name, func(h *jobHandle) error {
			h.set(-1, "Loading the model into memory (first time can take a minute)…")
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()
			go func() {
				select {
				case <-h.stop:
					cancel()
				case <-ctx.Done():
				}
			}()
			res, err := a.ollama.Test(ctx, name)
			if err != nil {
				return err
			}
			h.setResult(res)
			h.set(1, res.Verdict)
			return nil
		}), nil

	case "set-default", "pick-default":
		name := str(req, "model")
		if name == "" {
			if ms, err := a.ollama.Models(); err == nil && len(ms) > 0 {
				name = ms[0].Name
			}
		}
		if !validModelName(name) {
			return nil, errors.New("pick a model first")
		}
		return nil, a.cfg.update(func(c *Config) { c.DefaultModel = name })

	case "fast-memory", "fast-memory-on":
		on := act == "fast-memory-on"
		if v, ok := req["on"].(bool); ok && act == "fast-memory" {
			on = v
		}
		return a.jobs.start("context", "", map[bool]string{true: "Turning on fast memory", false: "Turning off fast memory"}[on], func(h *jobHandle) error {
			return a.setFastMemory(on)
		}), nil

	case "set-context", "set-context-rec":
		n := 0
		if v, ok := req["value"].(float64); ok {
			n = int(v)
		}
		if act == "set-context-rec" {
			s := a.status()
			n = s.RecContext
		}
		return a.jobs.start("context", "", "Changing working memory", func(h *jobHandle) error {
			return a.setContext(n)
		}), nil

	case "launch":
		mode := str(req, "mode")
		if mode == "" {
			mode = a.cfg.get().LaunchMode
		}
		err := a.launch(str(req, "projectId"), str(req, "model"), mode)
		if errors.Is(err, errNeedsOpenCode) {
			return map[string]bool{"needsOpenCode": true}, nil
		}
		var fb *fallbackErr
		if errors.As(err, &fb) {
			return map[string]string{"fellBack": fb.reason}, nil
		}
		return nil, err

	case "open-path":
		return a.openFolder(str(req, "path"), false)

	case "explorer-menu":
		on, _ := req["on"].(bool)
		if err := setExplorerMenu(on); err != nil {
			return nil, err
		}
		return nil, a.cfg.update(func(c *Config) { c.ExplorerMenu = on })

	case "install-opencode":
		return nil, a.installOpenCode(str(req, "model"))

	case "stop-web":
		stopWebSessions()
		return nil, nil

	case "chat-list":
		return a.listChats(), nil
	case "chat-get":
		return a.getChat(str(req, "id"))
	case "chat-save":
		var c Chat
		b, _ := json.Marshal(req["chat"])
		if err := json.Unmarshal(b, &c); err != nil {
			return nil, errors.New("bad chat")
		}
		if err := a.saveChat(&c); err != nil {
			return nil, err
		}
		c.Messages = nil
		return c, nil
	case "chat-delete":
		return nil, a.deleteChat(str(req, "id"))
	case "chat-summarize":
		var c Chat
		b, _ := json.Marshal(req["chat"])
		if err := json.Unmarshal(b, &c); err != nil {
			return nil, errors.New("bad chat")
		}
		upTo := 0
		if f, ok := req["upTo"].(float64); ok {
			upTo = int(f)
		}
		if upTo <= c.SummaryUpTo || upTo > len(c.Messages) {
			return nil, errors.New("nothing new to summarize yet")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		sum, err := a.summarizeChat(ctx, c.Model, c.Summary, c.Messages[c.SummaryUpTo:upTo])
		if err != nil {
			return nil, err
		}
		return map[string]any{"summary": sum, "upTo": upTo}, nil
	case "chat-options":
		var o ChatOptions
		b, _ := json.Marshal(req["options"])
		if err := json.Unmarshal(b, &o); err != nil {
			return nil, errors.New("bad options")
		}
		if len(o.Custom) > 8000 {
			return nil, errors.New("your rules are too long (keep them under about 1,200 words)")
		}
		if len(o.Language) > 40 {
			o.Language = o.Language[:40]
		}
		return o, a.cfg.update(func(c *Config) { c.ChatOpts = o })
	case "chat-search":
		return a.searchChats(str(req, "q")), nil
	case "chat-rename":
		return a.renameChat(str(req, "id"), str(req, "title"))
	case "chat-export":
		p, err := a.exportChat(str(req, "id"))
		if err != nil {
			return nil, err
		}
		return map[string]string{"path": p, "name": filepath.Base(p)}, nil
	case "chat-set":
		// Change a saved chat's voice or character without resending it.
		c, err := a.getChat(str(req, "id"))
		if err != nil {
			return nil, err
		}
		if v, ok := req["voice"].(string); ok {
			c.Voice = v
		}
		if v, ok := req["character"].(string); ok {
			c.Char = v
		}
		if v, ok := req["cast"].([]any); ok {
			c.Cast = c.Cast[:0]
			for _, x := range v {
				if id, ok := x.(string); ok && len(c.Cast) < 8 {
					c.Cast = append(c.Cast, id)
				}
			}
		}
		if v, ok := req["castVoices"].(map[string]any); ok {
			c.CastVoices = map[string]string{}
			for k, x := range v {
				if s, ok := x.(string); ok {
					c.CastVoices[k] = s
				}
			}
		}
		if err := a.saveChat(c); err != nil {
			return nil, err
		}
		return nil, nil

	case "char-list":
		return a.loadCharacters(), nil
	case "char-save":
		var c Character
		b, _ := json.Marshal(req["character"])
		if err := json.Unmarshal(b, &c); err != nil {
			return nil, errors.New("bad character")
		}
		return a.saveCharacter(c)
	case "char-delete":
		return nil, a.deleteCharacter(str(req, "id"))
	case "char-reset":
		// Put the starter characters back (keeps your own ones).
		cs := a.loadCharacters()
		have := map[string]bool{}
		for _, c := range cs {
			have[c.ID] = true
		}
		for _, c := range starterCharacters() {
			if !have[c.ID] {
				cs = append(cs, c)
			}
		}
		return cs, a.saveCharacters(cs)

	case "mynah-device":
		return nil, a.setMynahPlace(str(req, "place"))
	case "voice-warm":
		if st := mynahStatus(); st.can("warm") {
			return nil, mynahPost("/api/warm", map[string]string{"voice": str(req, "voice"), "style": str(req, "style")})
		}
		return nil, nil
	case "voice-save-format":
		b, _ := req["wav"].(bool)
		return nil, a.cfg.update(func(c *Config) { c.VoiceSaveWAV = b })
	case "mynah-log":
		d := a.mynahDir()
		if d == "" {
			return nil, errors.New("couldn't find Mynah")
		}
		for _, n := range []string{"log-server.txt", "log.txt"} {
			if p := filepath.Join(d, n); fileExistsPlain(p) {
				return nil, openPath(p)
			}
		}
		return nil, errors.New("Mynah hasn't written a log yet")
	case "mynah-engine":
		return a.voiceInfo(), a.setMynahEngine(str(req, "engine"))
	case "mynah-unload":
		return nil, mynahPost("/api/unload", map[string]any{})

	case "launch-here":
		// Start the assistant in the projects folder without a project.
		return nil, a.launch("", str(req, "model"), "terminal")

	case "voice-info":
		return a.voiceInfo(), nil
	case "sfx-hotkeys":
		on, _ := req["on"].(bool)
		return setHotkeys(on, str(req, "mods"))
	case "win-voices":
		return windowsVoiceList()
	case "sfx-open":
		return map[string]string{"dir": sfxDir()}, openSfxDir(str(req, "pack"))

	case "mynah-start":
		return nil, a.startMynah()

	case "mynah-update":
		return a.jobs.start("mynah-update", "", "Updating Mynah", a.updateMynah), nil

	case "voice-save":
		var pieces []string
		if arr, ok := req["pieces"].([]any); ok {
			for _, x := range arr {
				if t, ok := x.(string); ok && strings.TrimSpace(t) != "" && len(pieces) < 400 {
					pieces = append(pieces, t)
				}
			}
		}
		if len(pieces) == 0 {
			return nil, errors.New("there's nothing to say in that reply")
		}
		speed, _ := req["speed"].(float64)
		if speed < 0.5 || speed > 2 {
			speed = 1
		}
		sel, style, title := str(req, "voice"), str(req, "style"), str(req, "title")
		// Scenes: a voice for each piece (whoever says that line).
		var voices []string
		if arr, ok := req["voices"].([]any); ok && len(arr) == len(pieces) {
			for _, x := range arr {
				v, _ := x.(string)
				voices = append(voices, v)
			}
		}
		var styles []string
		if arr, ok := req["styles"].([]any); ok && len(arr) == len(pieces) {
			for _, x := range arr {
				v, _ := x.(string)
				styles = append(styles, v)
			}
		}
		return a.jobs.start("voice-save", "", "Saving the reply as audio", func(h *jobHandle) error {
			return a.saveSpeech(h, pieces, voices, styles, sel, style, speed, title)
		}), nil

	case "mynah-find":
		d := findMynah()
		if d == "" {
			return nil, errors.New("couldn't find Mynah in Documents, Downloads or Desktop. Press Choose… and pick its folder")
		}
		_ = a.cfg.update(func(c *Config) { c.MynahDir = d })
		return a.voiceInfo(), nil

	case "mynah-pick":
		p, err := pickFolder("Choose your Mynah folder")
		if err != nil || p == "" {
			return nil, err
		}
		if !isMynahDir(p) {
			if sub := filepath.Join(p, "Mynah"); isMynahDir(sub) {
				p = sub
			} else {
				return nil, errors.New("that folder doesn't look like Mynah (it should have Start Mynah.bat and launch.py in it)")
			}
		}
		_ = a.cfg.update(func(c *Config) { c.MynahDir = p })
		return a.voiceInfo(), nil

	case "pick-folder":
		p, err := pickFolder("Choose a folder")
		if err != nil {
			return nil, err
		}
		return map[string]string{"path": p}, nil

	case "add-project":
		confirm, _ := req["confirmRisky"].(bool)
		res, err := a.addProject(str(req, "path"), str(req, "name"), confirm)
		var re *riskyErr
		if errors.As(err, &re) {
			return map[string]string{"riskyFolder": re.reason, "path": re.path}, nil
		}
		return res, err

	case "new-project":
		return a.newProject(str(req, "name"))

	case "remove-project":
		id := str(req, "id")
		return nil, a.cfg.update(func(c *Config) {
			for i, p := range c.Projects {
				if p.ID == id {
					c.Projects = append(c.Projects[:i], c.Projects[i+1:]...)
					return
				}
			}
		})

	case "update-project":
		id, name, model := str(req, "id"), str(req, "name"), str(req, "model")
		if model != "" && !validModelName(model) {
			return nil, errors.New("invalid model")
		}
		return nil, a.cfg.update(func(c *Config) {
			for i := range c.Projects {
				if c.Projects[i].ID == id {
					if name != "" {
						c.Projects[i].Name = name
					}
					c.Projects[i].Model = model
				}
			}
		})

	case "open-folder", "open-vscode":
		p := a.project(str(req, "id"))
		path := ""
		if p != nil {
			path = p.Path
		} else if str(req, "which") == "models" {
			path = ollamaModelsDir()
		} else if str(req, "which") == "data" {
			path = a.dataDir
		} else if str(req, "which") == "chat-exports" {
			path = chatExportDir()
			_ = os.MkdirAll(path, 0o755)
		} else if str(req, "which") == "voice-audio" {
			path = voiceAudioDir()
			_ = os.MkdirAll(path, 0o755)
		}
		if path == "" {
			return nil, errors.New("folder not found")
		}
		if act == "open-vscode" {
			return nil, openInVSCode(path)
		}
		return nil, openPath(path)

	case "open-url":
		u := str(req, "url")
		for _, ok := range []string{"https://ollama.com/", "https://opencode.ai/", "https://github.com/", "https://vb-audio.com/"} {
			if strings.HasPrefix(u, ok) {
				return nil, openURL(u)
			}
		}
		return nil, errors.New("blocked link")

	case "open-link":
		// A link in an assistant reply; the page asks the user first.
		u := str(req, "url")
		if !linkRe.MatchString(u) {
			return nil, errors.New("that isn't a web address")
		}
		if a.cfg.get().Offline {
			return nil, errors.New("offline mode is on, so links don't open")
		}
		return nil, openURL(u)

	case "settings":
		var errOut error
		err := a.cfg.update(func(c *Config) {
			if v, ok := req["autoUpdateCheck"].(bool); ok {
				c.NoUpdateCheck = !v
			}
			if v, ok := req["keepInTray"].(bool); ok {
				c.KeepInTray = v
			}
			if v, ok := req["startOllamaOnOpen"].(bool); ok {
				c.StartOllamaOnOpen = v
			}
			if v, ok := req["useWindowsTerminal"].(bool); ok {
				c.UseWindowsTerminal = v
			}
			if v, ok := req["launchMode"].(string); ok && (v == "window" || v == "terminal" || v == "builtin") {
				c.LaunchMode = v
			}
			if v, ok := req["projectsRoot"].(string); ok && v != "" {
				c.ProjectsRoot = v
			}
			if v, ok := req["startWithWindows"].(bool); ok {
				if e := setAutostart(v); e != nil {
					errOut = e
				} else {
					c.StartWithWindows = v
				}
			}
			if v, ok := req["undoDays"].(float64); ok && v >= -1 && v <= 3650 {
				c.UndoDays = int(v)
			}
			if v, ok := req["firstRunDone"].(bool); ok {
				c.FirstRunDone = v
			}
			if v, ok := req["shortcutOffered"].(bool); ok {
				c.ShortcutOffered = v
			}
		})
		if errOut != nil {
			return nil, errOut
		}
		return nil, err

	case "set-models-dir":
		dir := str(req, "path")
		if dir == "" {
			return nil, errors.New("choose a folder")
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
		if err := setUserEnv("OLLAMA_MODELS", dir); err != nil {
			return nil, err
		}
		os.Setenv("OLLAMA_MODELS", dir)
		a.jobs.log("info", "Models will now be stored in %s", dir)
		return a.jobs.start("ollama-start", "", "Restarting the AI engine", func(h *jobHandle) error {
			return a.restartOllama()
		}), nil

	case "clear-pending":
		a.pendingOpen.Store("")
		a.pendingPage.Store("")
		if b, _ := req["notice"].(bool); b {
			a.notice.Store(map[string]string{})
		}
		return nil, nil

	case "install-self":
		newExe, err := installSelf(a.iconPath)
		if err != nil {
			return nil, err
		}
		_ = setExplorerMenuFor(newExe, true)
		_ = a.cfg.update(func(c *Config) { c.ExplorerMenu = true })
		a.jobs.log("ok", "Installed to %s with Desktop and Start menu shortcuts", filepath.Dir(newExe))
		return map[string]string{"exe": newExe}, nil

	case "create-shortcuts":
		exe, _ := os.Executable()
		return nil, createShortcuts(exe, a.iconPath)

	case "uninstall":
		_ = setAutostart(false)
		_ = setExplorerMenu(false)
		if err := uninstallSelf(); err != nil {
			return nil, err
		}
		go func() { time.Sleep(500 * time.Millisecond); a.requestQuit() }()
		return nil, nil

	case "run-state":
		return a.runState(str(req, "projectId"))
	case "run-start":
		confirmed, _ := req["confirmed"].(bool)
		err := a.runStart(str(req, "projectId"), str(req, "command"), confirmed)
		var ce *confirmErr
		if errors.As(err, &ce) {
			return map[string]string{"confirm": ce.reason, "level": ce.level}, nil
		}
		return nil, err

	case "check-command":
		p := a.project(str(req, "projectId"))
		root, level := "", isoOff
		if p != nil {
			root, level = p.Path, normIsolation(p.Isolation)
		}
		return classifyCommandAt(str(req, "command"), root, level), nil

	case "protect-set":
		id := str(req, "projectId")
		var rules []ProtectRule
		b, _ := json.Marshal(req["rules"])
		if err := json.Unmarshal(b, &rules); err != nil {
			return nil, errors.New("bad rules")
		}
		clean := []ProtectRule{}
		for _, r := range rules {
			r.Pattern = strings.TrimSpace(strings.ReplaceAll(r.Pattern, "\\", "/"))
			if r.Pattern != "" && !strings.Contains(r.Pattern, "..") {
				clean = append(clean, r)
			}
		}
		allow, _ := req["allowSecrets"].(bool)
		err := a.cfg.update(func(c *Config) {
			for i := range c.Projects {
				if c.Projects[i].ID == id {
					c.Projects[i].Protected = clean
					c.Projects[i].AllowSecrets = allow
				}
			}
		})
		if err == nil {
			parts := []string{}
			for _, r := range clean {
				parts = append(parts, r.Pattern)
			}
			a.logActivity(id, ActivityEntry{Kind: "protect", Text: "Protected files updated: " + strings.Join(parts, ", ")})
		}
		return nil, err

	case "activity":
		return a.readActivity(str(req, "projectId"), 1000), nil

	case "storage":
		return a.storageReport(), nil
	case "storage-clean":
		return a.storageClean(str(req, "what"), str(req, "projectId"))
	case "run-stop":
		return nil, a.runStop(str(req, "projectId"))
	case "open-local-url":
		u := str(req, "url")
		if urlRe.FindString(u) != u {
			return nil, errors.New("blocked link")
		}
		return nil, openURL(u)

	case "project-isolation":
		id, level := str(req, "projectId"), normIsolation(str(req, "level"))
		p := a.project(id)
		if p == nil {
			return nil, errors.New("project not found")
		}
		old := normIsolation(p.Isolation)
		err := a.cfg.update(func(c *Config) {
			for i := range c.Projects {
				if c.Projects[i].ID == id {
					c.Projects[i].Isolation = level
				}
			}
		})
		if err == nil && old != level {
			if old == isoLocked {
				go unlabelLow(p.Path)
			}
			names := map[string]string{isoContained: "Contained", isoLocked: "Locked to this folder", isoOff: "Off"}
			a.logActivity(id, ActivityEntry{Kind: "protect", Text: "Containment set to: " + names[level]})
		}
		return nil, err

	case "update-check", "update-install", "update-now":
		return a.updateAction(act, req)

	case "bench-tasks", "bench-start", "bench-state", "bench-stop", "bench-history", "bench-transcript":
		return a.benchAction(act, req)

	case "preview-errors":
		errs, seq := errLogFor(str(req, "projectId")).list("")
		return map[string]any{"errors": errs, "seq": seq, "text": formatPreviewErrors(errs)}, nil
	case "preview-errors-clear":
		errLogFor(str(req, "projectId")).clear("")
		return nil, nil

	case "project-check":
		id := str(req, "projectId")
		on, _ := req["on"].(bool)
		cmdText := strings.TrimSpace(str(req, "command"))
		_, hasCmd := req["command"]
		return nil, a.cfg.update(func(c *Config) {
			for i := range c.Projects {
				if c.Projects[i].ID == id {
					c.Projects[i].NoAutoCheck = !on
					if hasCmd {
						c.Projects[i].CheckCommand = cmdText
					}
				}
			}
		})

	case "project-notes":
		id, notes := str(req, "projectId"), str(req, "notes")
		if len(notes) > 20000 {
			return nil, errors.New("notes are too long (keep them under 20,000 characters)")
		}
		return nil, a.cfg.update(func(c *Config) {
			for i := range c.Projects {
				if c.Projects[i].ID == id {
					c.Projects[i].Notes = notes
				}
			}
		})

	case "file-write":
		mod, _ := req["modified"].(float64)
		content, _ := req["content"].(string)
		return a.fileWrite(str(req, "projectId"), str(req, "path"), content, int64(mod))
	case "file-restore":
		return a.fileRestore(str(req, "projectId"), str(req, "path"))

	case "files-list":
		return a.filesList(str(req, "projectId"), str(req, "path"))
	case "file-read":
		return a.fileRead(str(req, "projectId"), str(req, "path"))
	case "open-preview":
		u := str(req, "url")
		if a.previewPort == 0 || !strings.HasPrefix(u, fmt.Sprintf("http://127.0.0.1:%d/%s/", a.previewPort, a.previewKey)) {
			return nil, errors.New("blocked link")
		}
		return nil, openURL(u)

	case "agent-state", "agent-send", "agent-approve", "agent-stop", "agent-reset", "agent-settings",
		"agent-sessions", "agent-load", "agent-delete-session", "agent-undo":
		return a.agentAction(act, req)

	case "set-offline":
		on, _ := req["on"].(bool)
		return a.jobs.start("offline", "", map[bool]string{true: "Turning on offline mode", false: "Turning off offline mode"}[on], func(h *jobHandle) error {
			return a.setOffline(on)
		}), nil

	case "diagnostics":
		return map[string]string{"text": a.diagnostics()}, nil

	case "fix-all":
		return a.jobs.start("fix-all", "", "Setting everything up", a.fixAllJob), nil

	case "quit":
		go func() { time.Sleep(300 * time.Millisecond); a.requestQuit() }()
		return nil, nil
	}
	return nil, fmt.Errorf("unknown action %q", act)
}

var linkRe = urlLikeRe()

// diagnostics is a plain-text report the user can paste when asking for help.
func (a *App) diagnostics() string {
	s := a.status()
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s on %s\n", appName, appVersion, runtime.GOOS)
	fmt.Fprintf(&b, "Ollama: installed=%v running=%v version=%q latest=%q path=%q\n", s.Ollama.Installed, s.Ollama.Running, s.Ollama.Version, s.Ollama.Latest, s.Ollama.Path)
	fmt.Fprintf(&b, "Ollama address: %s (OLLAMA_HOST=%q)\n", a.ollama.base, os.Getenv("OLLAMA_HOST"))
	fmt.Fprintf(&b, "Models dir: %s, free %s\n", s.Ollama.ModelsDir, humanBytes(s.DiskFree))
	fmt.Fprintf(&b, "Context: config=%d env=%q fastMemory=%v\n", s.Config.ContextLength, s.Ollama.ContextEnv, s.Config.FastMemory)
	fmt.Fprintf(&b, "OpenCode: %q\n", s.Agent.Path)
	fmt.Fprintf(&b, "System: RAM %.0f GB, GPU %q %.0f GB\n", s.System.RAMGB, s.System.GPU, s.System.VRAMGB)
	names := []string{}
	for _, m := range s.Models {
		names = append(names, m.Name)
	}
	fmt.Fprintf(&b, "Models: %s (default %q)\n", strings.Join(names, ", "), s.Config.DefaultModel)
	b.WriteString("\nRecent activity:\n")
	logs := a.jobs.logsCopy()
	if len(logs) > 40 {
		logs = logs[len(logs)-40:]
	}
	for _, l := range logs {
		fmt.Fprintf(&b, "%s [%s] %s\n", l.Time.Format("15:04:05"), l.Level, l.Text)
	}
	return b.String()
}

func (a *App) project(id string) *Project {
	if id == "" {
		return nil
	}
	for _, p := range a.cfg.get().Projects {
		if p.ID == id {
			pp := p
			return &pp
		}
	}
	return benchProject(id)
}

type riskyErr struct{ reason, path string }

func (e *riskyErr) Error() string { return e.reason }

func (a *App) addProject(path, name string, confirmRisky bool) (any, error) {
	path = strings.Trim(strings.TrimSpace(path), `"'`)
	if path == "" {
		p, err := pickFolder("Choose your project folder")
		if err != nil {
			return nil, err
		}
		path = p
	}
	st, err := os.Stat(path)
	if err != nil || !st.IsDir() {
		return nil, errors.New("that folder doesn't exist")
	}
	switch lvl, why := folderRisk(path); lvl {
	case "refuse":
		return nil, errors.New(why + " Pick or create a folder just for this project instead.")
	case "warn":
		if !confirmRisky {
			if abs, err := filepath.Abs(path); err == nil {
				path = abs
			}
			return nil, &riskyErr{reason: why, path: path}
		}
	}
	abs, _ := filepath.Abs(path)
	if name == "" {
		name = filepath.Base(abs)
	}
	var proj Project
	err = a.cfg.update(func(c *Config) {
		for _, p := range c.Projects {
			if strings.EqualFold(p.Path, abs) {
				proj = p
				return
			}
		}
		proj = Project{ID: newToken(), Name: name, Path: abs, Added: time.Now(), LastOpened: time.Now()}
		c.Projects = append(c.Projects, proj)
	})
	return proj, err
}

func (a *App) newProject(name string) (any, error) {
	name = strings.TrimSpace(name)
	clean := strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>:"/\|?*`, r) || r < 32 {
			return -1
		}
		return r
	}, name)
	clean = strings.Trim(clean, " .")
	if clean == "" {
		return nil, errors.New("give your project a name")
	}
	root := a.cfg.get().ProjectsRoot
	dir := filepath.Join(root, clean)
	if _, err := os.Stat(dir); err == nil {
		return nil, fmt.Errorf("a folder called %q already exists in %s. Use Add existing folder instead", clean, root)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return a.addProject(dir, name, false)
}

// setOffline turns local-only mode on or off for this app, Ollama and OpenCode.
func (a *App) setOffline(on bool) error {
	if err := a.cfg.update(func(c *Config) { c.Offline = on }); err != nil {
		return err
	}
	val := ""
	if on {
		val = "1"
	}
	// Ollama: no cloud models or web search (documented OLLAMA_NO_CLOUD).
	if err := setUserEnv("OLLAMA_NO_CLOUD", val); err != nil {
		return err
	}
	// The Ollama tray app checks for and downloads updates; in offline mode we
	// run the plain engine instead and stop the tray app starting at sign-in.
	setOllamaTrayAutostart(!on)
	if on {
		stopWebSessions() // OpenCode's window needs the internet
		a.jobs.log("ok", "Offline mode on: no downloads, update checks or cloud models")
	} else {
		go a.checkLatestOllama()
		a.jobs.log("ok", "Offline mode off")
	}
	if _, err := a.ollama.Version(time.Second); err == nil {
		return a.restartOllama()
	}
	return nil
}

// ---------- engine control ----------

func (a *App) engineEnv() []string {
	env := os.Environ()
	set := func(k, v string) {
		if v == "" {
			return
		}
		for i, e := range env {
			if strings.HasPrefix(strings.ToUpper(e), k+"=") {
				env[i] = k + "=" + v
				return
			}
		}
		env = append(env, k+"="+v)
	}
	if n := a.cfg.get().ContextLength; n > 0 {
		set("OLLAMA_CONTEXT_LENGTH", fmt.Sprint(n))
	}
	if a.cfg.get().FastMemory {
		set("OLLAMA_FLASH_ATTENTION", "1")
		set("OLLAMA_KV_CACHE_TYPE", "q8_0")
	}
	set("OLLAMA_MODELS", getUserEnv("OLLAMA_MODELS"))
	if a.cfg.get().Offline {
		set("OLLAMA_NO_CLOUD", "1")
		set("OPENCODE_DISABLE_AUTOUPDATE", "1")
		set("OPENCODE_DISABLE_MODELS_FETCH", "1")
		set("OPENCODE_DISABLE_LSP_DOWNLOAD", "1")
		set("OPENCODE_DISABLE_SHARE", "1")
	}
	return env
}

func (a *App) startOllamaAndWait(timeout time.Duration) error {
	if _, err := a.ollama.Version(2 * time.Second); err == nil {
		return nil
	}
	cli, appExe := findOllama()
	if cli == "" && appExe == "" {
		return errors.New("the AI engine (Ollama) isn't installed yet")
	}
	if err := startOllama(cli, appExe, a.engineEnv()); err != nil {
		return fmt.Errorf("couldn't start the AI engine: %w", err)
	}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		time.Sleep(time.Second)
		if _, err := a.ollama.Version(2 * time.Second); err == nil {
			a.jobs.log("ok", "AI engine is running")
			return nil
		}
	}
	return errors.New("the AI engine didn't start. Try restarting your computer, or reinstall Ollama from the Health page")
}

func (a *App) restartOllama() error {
	_ = stopOllama()
	for i := 0; i < 10; i++ {
		if _, err := a.ollama.Version(time.Second); err != nil {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	return a.startOllamaAndWait(45 * time.Second)
}

func (a *App) setContext(n int) error {
	if n != 0 && (n < 2048 || n > 1<<20) {
		return errors.New("that size isn't supported")
	}
	val := ""
	if n > 0 {
		val = fmt.Sprint(n)
	}
	if err := setUserEnv("OLLAMA_CONTEXT_LENGTH", val); err != nil {
		return err
	}
	if err := a.cfg.update(func(c *Config) { c.ContextLength = n }); err != nil {
		return err
	}
	a.jobs.log("info", "Working memory set to %s", map[bool]string{true: "Ollama's default", false: fmt.Sprintf("%dk tokens", n/1024)}[n == 0])
	if _, err := a.ollama.Version(time.Second); err == nil {
		return a.restartOllama()
	}
	return nil
}

// setFastMemory turns on Ollama's flash attention and an 8-bit memory cache
// for the conversation (the "KV cache"). Together they roughly halve the
// graphics memory the working memory needs, with very little effect on
// answers, so a bigger working memory fits on the card. Saved for the user's
// own Ollama too (environment variables), then the engine restarts.
func (a *App) setFastMemory(on bool) error {
	fa, kv := "", ""
	if on {
		fa, kv = "1", "q8_0"
	}
	if err := setUserEnv("OLLAMA_FLASH_ATTENTION", fa); err != nil {
		return err
	}
	if err := setUserEnv("OLLAMA_KV_CACHE_TYPE", kv); err != nil {
		return err
	}
	if err := a.cfg.update(func(c *Config) { c.FastMemory = on }); err != nil {
		return err
	}
	a.jobs.log("info", "Fast memory %s", map[bool]string{true: "on (flash attention, 8-bit memory cache)", false: "off"}[on])
	if _, err := a.ollama.Version(time.Second); err == nil {
		return a.restartOllama()
	}
	return nil
}

func (a *App) installOllamaJob(h *jobHandle) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-h.stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	if err := installOllama(ctx, h); err != nil {
		// Don't leave the user with no engine: bring the old one back.
		if cli, app := findOllama(); cli != "" || app != "" {
			_ = a.startOllamaAndWait(20 * time.Second)
		}
		return err
	}
	h.set(-1, "Starting the AI engine…")
	return a.startOllamaAndWait(60 * time.Second)
}

func (a *App) pullJob(name string) *Job {
	return a.jobs.start("pull", name, "Downloading "+name, func(h *jobHandle) error {
		if err := a.startOllamaAndWait(30 * time.Second); err != nil {
			return err
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go func() {
			select {
			case <-h.stop:
				cancel()
			case <-ctx.Done():
			}
		}()
		h.set(-1, "Starting download…")
		if err := a.ollama.Pull(ctx, name, func(p float64, t string) { h.set(p, t) }); err != nil {
			return err
		}
		// First model becomes the default automatically.
		_ = a.cfg.update(func(c *Config) {
			if c.DefaultModel == "" {
				c.DefaultModel = name
			}
		})
		return nil
	})
}

func (a *App) waitJob(j *Job, h *jobHandle) error {
	for {
		if h.cancelled() {
			a.jobs.cancel(j.ID)
			return errors.New("cancelled")
		}
		for _, x := range a.jobs.list() {
			if x.ID == j.ID {
				if x.Status != "running" {
					if x.Status == "error" {
						return errors.New(x.Error)
					}
					return nil
				}
				h.set(x.Progress, x.Title+": "+x.Detail)
			}
		}
		time.Sleep(700 * time.Millisecond)
	}
}

// fixAllJob walks through every setup step that still needs doing.
func (a *App) fixAllJob(h *jobHandle) error {
	s := a.status()
	if !s.Ollama.Installed || (s.Ollama.Running && !s.Ollama.LaunchSupported) {
		h.set(-1, "Installing the AI engine…")
		if err := a.waitJob(a.jobs.start("ollama-install", "", "Installing the AI engine (Ollama)", a.installOllamaJob), h); err != nil {
			return err
		}
	}
	if _, err := a.ollama.Version(2 * time.Second); err != nil {
		h.set(-1, "Starting the AI engine…")
		if err := a.startOllamaAndWait(45 * time.Second); err != nil {
			return err
		}
	}
	s = a.status()
	if s.Config.ContextLength == 0 && s.Ollama.ContextEnv == "" || s.Config.ContextLength > 0 && s.Config.ContextLength < 32768 {
		h.set(-1, "Giving the assistant more working memory…")
		if err := a.setContext(s.RecContext); err != nil {
			return err
		}
	}
	s = a.status()
	if len(s.Models) == 0 {
		if err := a.waitJob(a.pullJob(s.Recommended.Name), h); err != nil {
			return err
		}
	} else if !a.defaultModelInstalled(&s) {
		name := s.Models[0].Name
		_ = a.cfg.update(func(c *Config) { c.DefaultModel = name })
	}
	h.set(1, "All set")
	return nil
}

// ---------- launching the coding assistant ----------

func (a *App) launch(projectID, model, mode string) error {
	cfg := a.cfg.get()
	dir := cfg.ProjectsRoot
	title := "AI coding assistant"
	if p := a.project(projectID); p != nil {
		dir, title = p.Path, p.Name
		if model == "" {
			model = p.Model
		}
	} else if projectID != "" {
		return errors.New("project not found")
	}
	if model == "" {
		model = cfg.DefaultModel
	}
	if model == "" {
		return errors.New("download a model first (Models page)")
	}
	if !validModelName(model) {
		return errors.New("invalid model name")
	}
	if _, err := os.Stat(dir); err != nil {
		if projectID != "" {
			return fmt.Errorf("the project folder %s no longer exists", dir)
		}
		_ = os.MkdirAll(dir, 0o755)
	}
	if err := a.startOllamaAndWait(30 * time.Second); err != nil {
		return err
	}
	if mode == "builtin" {
		if projectID == "" {
			return errors.New("pick a project first. The built-in assistant works inside a project folder")
		}
		a.pendingPage.Store("code")
		a.pendingOpen.Store(projectID)
		a.touchProject(projectID)
		go a.showWindow()
		return nil
	}
	if mode == "window" {
		err := a.launchWeb(dir, model, title)
		if err == nil {
			a.touchProject(projectID)
			return nil
		}
		if errors.Is(err, errNeedsOpenCode) {
			return err
		}
		// The chat-style window failed: fall back to the terminal, which
		// is the classic `ollama launch opencode` and almost always works.
		a.jobs.log("error", "OpenCode window didn't open: %v", err)
		if terr := a.launch(projectID, model, "terminal"); terr != nil {
			return fmt.Errorf("%v\nThe terminal version didn't start either: %v", err, terr)
		}
		return &fallbackErr{reason: err.Error()}
	}
	cli, _ := findOllama()
	if cli == "" {
		return errors.New("couldn't find the ollama command. Reinstall the AI engine from the Health page")
	}
	if err := launchAgent(LaunchOpts{
		Ollama: cli, Model: model, Dir: dir, Title: title,
		Env: a.engineEnv(), UseWT: cfg.UseWindowsTerminal, ScriptDir: filepath.Join(a.dataDir, "launch"),
	}); err != nil {
		return err
	}
	a.jobs.log("ok", "Started the coding assistant in %s with %s", dir, model)
	a.touchProject(projectID)
	return nil
}

func (a *App) touchProject(projectID string) {
	if projectID == "" {
		return
	}
	_ = a.cfg.update(func(c *Config) {
		for i := range c.Projects {
			if c.Projects[i].ID == projectID {
				c.Projects[i].LastOpened = time.Now()
			}
		}
	})
}

type fallbackErr struct{ reason string }

func (e *fallbackErr) Error() string { return "opened in the terminal instead: " + e.reason }

// openFolder handles a folder (or file) given on the command line: from
// Explorer's right-click menu or dropped onto the app's icon. It becomes a
// project and, if everything is ready, the coding assistant starts in it.
func (a *App) openFolder(path string, fromCLI bool) (any, error) {
	path = strings.Trim(strings.TrimSpace(path), `"`)
	st, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("couldn't find %s", path)
	}
	if !st.IsDir() {
		path = filepath.Dir(path)
	}
	res, err := a.addProject(path, "", false)
	var re *riskyErr
	if errors.As(err, &re) {
		// Don't add a very broad folder silently: ask in the window.
		a.notice.Store(map[string]string{"kind": "risky", "reason": re.reason, "path": re.path})
		go a.showWindow()
		return map[string]string{"riskyFolder": re.reason, "path": re.path}, nil
	}
	if err != nil {
		return nil, err
	}
	p := res.(Project)
	s := a.status()
	if !s.Ready {
		a.pendingOpen.Store(p.ID)
		go a.showWindow()
		return p, nil
	}
	if err := a.launch(p.ID, "", a.cfg.get().LaunchMode); err != nil {
		var fb *fallbackErr
		if !errors.As(err, &fb) {
			a.jobs.log("error", "Couldn't start coding in %s: %v", path, err)
			a.pendingOpen.Store(p.ID)
			go a.showWindow()
			if fromCLI {
				notify("Couldn't start coding", firstLine(err.Error()))
			}
		}
	}
	return p, nil
}

// installOpenCode opens a terminal where `ollama launch` installs and
// configures OpenCode (it asks the user to confirm the install).
func (a *App) installOpenCode(model string) error {
	cfg := a.cfg.get()
	if model == "" {
		model = cfg.DefaultModel
	}
	if !validModelName(model) {
		return errors.New("download a model first (Models page)")
	}
	if err := a.startOllamaAndWait(30 * time.Second); err != nil {
		return err
	}
	cli, _ := findOllama()
	if cli == "" {
		return errors.New("the AI engine isn't installed")
	}
	_ = os.MkdirAll(cfg.ProjectsRoot, 0o755)
	a.jobs.log("info", "Opened the OpenCode installer")
	return launchAgent(LaunchOpts{Ollama: cli, Model: model, Dir: cfg.ProjectsRoot, Title: "Install OpenCode",
		Env: a.engineEnv(), UseWT: cfg.UseWindowsTerminal, ScriptDir: filepath.Join(a.dataDir, "launch"), ConfigOnly: true})
}

type LaunchOpts struct {
	Ollama, Model, Dir, Title string
	Env                       []string
	UseWT                     bool
	ScriptDir                 string
	ConfigOnly                bool
}

type SysInfo struct {
	OS      string  `json:"os"`
	RAMGB   float64 `json:"ramGB"`
	VRAMGB  float64 `json:"vramGB"`
	GPU     string  `json:"gpu"`
	CPU     string  `json:"cpu"`
	Unified bool    `json:"unified"`
}
