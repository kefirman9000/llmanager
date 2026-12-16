package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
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
	DefaultModel       string      `json:"defaultModel"`
	ContextLength      int         `json:"contextLength"` // 0 = leave Ollama's default
	KeepInTray         bool        `json:"keepInTray"`
	StartWithWindows   bool        `json:"startWithWindows"`
	StartOllamaOnOpen  bool        `json:"startOllamaOnOpen"`
	UseWindowsTerminal bool        `json:"useWindowsTerminal"`
	Agent              string      `json:"agent"`      // "opencode" for now
	LaunchMode         string      `json:"launchMode"` // window | terminal
	ProjectsRoot       string      `json:"projectsRoot"`
	Projects           []Project   `json:"projects"`
	FirstRunDone       bool        `json:"firstRunDone"`
	ShortcutOffered    bool        `json:"shortcutOffered"`
	ExplorerMenu       bool        `json:"explorerMenu"`
	Offline            bool        `json:"offline"`
	UndoDays           int         `json:"undoDays"` // keep undo backups this many days (0 = 30, -1 = forever)
	BuiltinChosen      bool        `json:"builtinChosen,omitempty"`
	FastMemory         bool        `json:"fastMemory,omitempty"`    // flash attention + 8-bit memory cache in Ollama
	NoUpdateCheck      bool        `json:"noUpdateCheck,omitempty"` // don't look for new versions of the app
	MynahDir           string      `json:"mynahDir,omitempty"`      // Mynah voice cloner folder (for reading chats aloud)
	MynahPlace         string      `json:"mynahPlace,omitempty"`    // auto (step aside for big models) | gpu | cpu
	ChatOpts           ChatOptions `json:"chatOptions"`             // how chat replies should be written
	VoiceSaveWAV       bool        `json:"voiceSaveWav,omitempty"`  // save reply audio as WAV instead of MP3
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

// ChatOptions shape every chat reply (not the coding assistant).
type ChatOptions struct {
	Length     string `json:"length"`     // "" (any) | short | medium | long
	Actions    string `json:"actions"`    // "" (allow) | noread (don't read them aloud) | remove (don't write them)
	Plain      bool   `json:"plain"`      // no headings, lists, tables or bold
	NoEmoji    bool   `json:"noEmoji"`    // no emoji
	Creativity string `json:"creativity"` // "" (model default) | focused | creative
	Language   string `json:"language"`   // always reply in this language ("" = whatever the user writes in)
	Custom     string `json:"custom"`     // the user's own rules for every chat
	NoSounds   bool   `json:"noSounds"`   // don't let characters laugh, sigh… (only works with Mynah's Chatterbox Turbo)
	GameSounds bool   `json:"gameSounds"` // grunts, yells, screams… made by the Sound board (any voice)
}

// Sounds the Sound board can make in a reply, with any voice. The first ones are
// also real sounds with Mynah's Chatterbox Turbo; the rest are always made by the board.
var gameSoundTags = []string{"laugh", "chuckle", "sigh", "gasp", "cough", "groan", "sniff", "shush", "clear throat",
	"grunt", "effort", "hurt", "yell", "battle cry", "scream", "growl", "roar", "moan", "pant", "sob", "whimper",
	"giggle", "evil laugh", "hmph", "sneeze"}

// rules turns the options into instructions for the model.
func (o ChatOptions) rules(scene bool, sounds []string) string {
	var r []string
	if len(sounds) > 0 && !o.NoSounds {
		tags := make([]string, len(sounds))
		for i, t := range sounds {
			tags[i] = "[" + t + "]"
		}
		r = append(r, "Your replies are read aloud by a voice that can make real sounds. Where it fits naturally, put a sound tag in the text: "+
			strings.Join(tags, " ")+". For example: \"That's hilarious [laugh] okay, okay.\" Use them sparingly, and only these exact tags.")
		if o.GameSounds {
			r = append(r, "The sounds fit action and drama: a [grunt] or [effort] when straining, [hurt] when hit, a [yell] or [battle cry] when charging in, a [scream] when terrified. Put each tag right where the sound happens.")
		}
	}
	switch o.Length {
	case "short":
		if scene {
			r = append(r, "Keep it short: 1 to 3 lines in total, each one or two sentences.")
		} else {
			r = append(r, "Keep replies short: 1 to 3 sentences, unless the user asks for more detail.")
		}
	case "medium":
		r = append(r, "Keep replies to a short paragraph or two, unless more is really needed.")
	case "long":
		r = append(r, "Give full, detailed replies.")
	}
	if o.Actions == "remove" {
		r = append(r, "Write only words that are spoken out loud: no actions, gestures, stage directions or narration (nothing in *asterisks* or (brackets)).")
	}
	if o.Plain {
		r = append(r, "Write plain conversational text: no headings, bullet lists, tables or bold. Code blocks are fine when code is needed.")
	}
	if o.NoEmoji {
		r = append(r, "Don't use emoji.")
	}
	if l := strings.TrimSpace(o.Language); l != "" {
		r = append(r, "Always reply in "+l+".")
	}
	out := ""
	if len(r) > 0 {
		out = "\n\nHow to write replies (the user's settings):\n- " + strings.Join(r, "\n- ")
	}
	if c := strings.TrimSpace(o.Custom); c != "" {
		out += "\n\nAlso follow these rules from the user in every reply:\n" + c
	}
	return out
}

func (o ChatOptions) temperature() (float64, bool) {
	switch o.Creativity {
	case "focused":
		return 0.4, true
	case "creative":
		return 1.05, true
	}
	return 0, false
}
