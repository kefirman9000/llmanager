package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// Project is a folder the user codes in.
type Project struct {
	ID           string        `json:"id"`
	Name         string        `json:"name"`
	Path         string        `json:"path"`
	Model        string        `json:"model,omitempty"` // optional per-project model override
	RunCommand   string        `json:"runCommand,omitempty"`
	Notes        string        `json:"notes,omitempty"` // read by the assistant every session
	Protected    []ProtectRule `json:"protected,omitempty"`
	AllowSecrets bool          `json:"allowSecrets,omitempty"` // let the assistant see .env, keys, etc.
	Isolation    string        `json:"isolation,omitempty"`    // contained (default) | locked | off; see sandbox.go
	CheckCommand string        `json:"checkCommand,omitempty"` // custom self-check command (else automatic)
	NoAutoCheck  bool          `json:"noAutoCheck,omitempty"`  // don't check changes automatically
	LastOpened   time.Time     `json:"lastOpened"`
	Added        time.Time     `json:"added"`
}

// Config is everything the app remembers between runs.
type Config struct {
	DefaultModel       string    `json:"defaultModel"`
	ContextLength      int       `json:"contextLength"` // 0 = leave Ollama's default
	KeepInTray         bool      `json:"keepInTray"`
	StartWithWindows   bool      `json:"startWithWindows"`
	StartOllamaOnOpen  bool      `json:"startOllamaOnOpen"`
	UseWindowsTerminal bool      `json:"useWindowsTerminal"`
	Agent              string    `json:"agent"`      // "opencode" for now
	LaunchMode         string    `json:"launchMode"` // window | terminal
	ProjectsRoot       string    `json:"projectsRoot"`
	Projects           []Project `json:"projects"`
	FirstRunDone       bool      `json:"firstRunDone"`
	ShortcutOffered    bool      `json:"shortcutOffered"`
	ExplorerMenu       bool      `json:"explorerMenu"`
	Offline            bool      `json:"offline"`
	UndoDays           int       `json:"undoDays"` // keep undo backups this many days (0 = 30, -1 = forever)
	BuiltinChosen      bool      `json:"builtinChosen,omitempty"`
	FastMemory         bool      `json:"fastMemory,omitempty"`    // flash attention + 8-bit memory cache in Ollama
	NoUpdateCheck      bool      `json:"noUpdateCheck,omitempty"` // don't look for new versions of the app
	MynahDir           string    `json:"mynahDir,omitempty"`      // Mynah voice cloner folder (for reading chats aloud)
	MynahPlace         string    `json:"mynahPlace,omitempty"`    // auto (step aside for big models) | gpu | cpu
	VoiceSaveWAV       bool      `json:"voiceSaveWav,omitempty"`  // save reply audio as WAV instead of MP3
}

type configStore struct {
	mu   sync.Mutex
	path string
	cfg  Config
}

func defaultConfig() Config {
	home, _ := os.UserHomeDir()
	docs := filepath.Join(home, "Documents")
	if _, err := os.Stat(docs); err != nil {
		docs = home
	}
	return Config{
		KeepInTray:         true,
		StartOllamaOnOpen:  true,
		UseWindowsTerminal: true,
		Agent:              "opencode",
		ProjectsRoot:       filepath.Join(docs, "AI Coding Projects"),
	}
}

func loadConfig(dir string) *configStore {
	s := &configStore{path: filepath.Join(dir, "config.json"), cfg: defaultConfig()}
	if b, err := os.ReadFile(s.path); err == nil {
		_ = json.Unmarshal(b, &s.cfg)
	}
	if s.cfg.LaunchMode == "" || (s.cfg.LaunchMode == "window" && !s.cfg.BuiltinChosen) {
		// The built-in assistant is the default: it works offline and
		// doesn't depend on OpenCode's web interface.
		s.cfg.LaunchMode = "builtin"
		s.cfg.BuiltinChosen = true
	}
	if s.cfg.Agent == "" {
		s.cfg.Agent = "opencode"
	}
	if s.cfg.ProjectsRoot == "" {
		s.cfg.ProjectsRoot = defaultConfig().ProjectsRoot
	}
	return s
}

func (s *configStore) get() Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.cfg
	c.Projects = append([]Project{}, s.cfg.Projects...)
	sort.SliceStable(c.Projects, func(i, j int) bool {
		return c.Projects[i].LastOpened.After(c.Projects[j].LastOpened)
	})
	return c
}

// update applies fn to the config under lock and saves it.
func (s *configStore) update(fn func(c *Config)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(&s.cfg)
	b, err := json.MarshalIndent(s.cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}
