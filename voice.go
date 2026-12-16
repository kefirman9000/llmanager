package main

// Reading chat replies aloud with the user's own cloned voices from Mynah
// (github.com/kefirman9000/mynah). Mynah 1.3+ runs a small voice server on
// 127.0.0.1:47830; this app proxies to it, so the page never talks to another
// port, and can start Mynah in the background (no window) when needed.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const mynahAddr = "http://127.0.0.1:47830"
const mynahClient = "Local AI Coding Manager"

// MynahStatus is what Mynah's /api/status returns.
type MynahStatus struct {
	App        string   `json:"app"`
	Version    string   `json:"version"`
	Ready      bool     `json:"ready"`
	Device     string   `json:"device"`
	Voices     []string `json:"voices"`
	Styles     []string `json:"styles"`
	Background bool     `json:"background"`
	Loaded     bool     `json:"loaded"`
	Prefer     string   `json:"prefer"`
	Features   []string `json:"features"`
	Warming    string   `json:"warming"`
	Engine     string   `json:"engine"` // Chatterbox | Chatterbox Turbo | Qwen3-TTS (Mynah 1.5+)
	Engines    []struct {
		Name      string `json:"name"`
		About     string `json:"about"`
		Installed bool   `json:"installed"`
		SoundTags bool   `json:"soundTags"`
	} `json:"engines"`
	SoundTags []string `json:"soundTags"` // [laugh] [sigh] … (real sounds with Chatterbox Turbo)
	TagsWork  bool     `json:"tagsWork"`
	Switching string   `json:"switching"`
	Stage     string   `json:"stage"` // what Mynah is doing while it starts ("Downloading Chatterbox Turbo…")
	Error     string   `json:"error"` // why its engine couldn't load
}

func (s *MynahStatus) can(f string) bool {
	if s == nil {
		return false
	}
	for _, x := range s.Features {
		if x == f {
			return true
		}
	}
	return false
}

// VoiceInfo is shown in the Chat page and Settings.
type VoiceInfo struct {
	Running     bool         `json:"running"`
	Mynah       *MynahStatus `json:"mynah,omitempty"`
	Dir         string       `json:"dir"`         // Mynah folder (saved or found)
	Installed   bool         `json:"installed"`   // folder has a finished setup
	Version     string       `json:"version"`     // version in the folder
	TooOld      bool         `json:"tooOld"`      // folder is older than 1.3 (no voice server)
	CanStart    bool         `json:"canStart"`    // we can start it in the background
	FolderVoice []string     `json:"folderVoice"` // voices saved in the folder (even when not running)
	CanListen   bool         `json:"canListen"`   // Mynah 1.4+: speech to text
	CanConvert  bool         `json:"canConvert"`  // Mynah 1.9.1+: the voice changer (re-voice a sound)
	HasEngines  bool         `json:"hasEngines"`  // Mynah 1.5+: Chatterbox / Turbo / Qwen3-TTS
	CanSwitch   bool         `json:"canSwitch"`   // Mynah 1.5.1+: this app can switch the engine while Mynah runs
	Engine      string       `json:"engine"`      // the engine Mynah uses (or will use when it starts)
	QwenReady   bool         `json:"qwenReady"`   // Qwen3-TTS installed (install-qwen.bat)
	Place       string       `json:"place"`       // auto | gpu | cpu
	SaveWAV     bool         `json:"saveWav"`
}

var mynahHTTP = &http.Client{Timeout: 2 * time.Second}

func mynahRequest(method, path string, body []byte, timeout time.Duration) (*http.Response, error) {
	req, err := http.NewRequest(method, mynahAddr+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Mynah-Client", mynahClient)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	c := mynahHTTP
	if timeout > 0 {
		c = &http.Client{Timeout: timeout}
	}
	return c.Do(req)
}

func mynahStatus() *MynahStatus {
	r, err := mynahRequest("GET", "/api/status", nil, 0)
	if err != nil {
		return nil
	}
	defer r.Body.Close()
	var s MynahStatus
	if r.StatusCode != 200 || json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&s) != nil || s.App != "mynah" {
		return nil
	}
	return &s
}

// isMynahDir reports whether dir looks like a Mynah folder.
func isMynahDir(dir string) bool {
	for _, f := range []string{"launch.py", "engine.py", "VERSION"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			return false
		}
	}
	return true
}

// findMynah looks in the usual places (Documents, Downloads, Desktop, home,
// and one or two folders below them, e.g. Downloads\Mynah-1.2.0-windows\Mynah).
func findMynah() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	roots := []string{filepath.Join(home, "Documents"), filepath.Join(home, "Downloads"), filepath.Join(home, "Desktop"),
		filepath.Join(home, "OneDrive", "Documents"), filepath.Join(home, "OneDrive", "Desktop"), home}
	best, bestVer := "", ""
	consider := func(d string) {
		if isMynahDir(d) {
			v := readTrim(filepath.Join(d, "VERSION"))
			if best == "" || versionLess(bestVer, v) {
				best, bestVer = d, v
			}
		}
	}
	for _, r := range roots {
		l1, _ := os.ReadDir(r)
		for _, e := range l1 {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			d1 := filepath.Join(r, e.Name())
			consider(d1)
			if !strings.Contains(strings.ToLower(e.Name()), "mynah") {
				continue
			}
			l2, _ := os.ReadDir(d1)
			for _, e2 := range l2 {
				if e2.IsDir() {
					consider(filepath.Join(d1, e2.Name()))
				}
			}
		}
	}
	return best
}

func readTrim(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func mynahPython(dir string, windowless bool) string {
	exe := "python"
	if windowless {
		exe = "pythonw"
	}
	if runtime.GOOS == "windows" {
		return filepath.Join(dir, ".venv", "Scripts", exe+".exe")
	}
	return filepath.Join(dir, ".venv", "bin", "python")
}

// mynahDir is the saved folder, or one found on disk (saved for next time).
func (a *App) mynahDir() string {
	if d := a.cfg.get().MynahDir; d != "" && isMynahDir(d) {
		return d
	}
	d := findMynah()
	if d != "" {
		_ = a.cfg.update(func(c *Config) { c.MynahDir = d })
	}
	return d
}

func (a *App) voiceInfo() VoiceInfo {
	v := VoiceInfo{Mynah: mynahStatus(), FolderVoice: []string{}}
	v.Running = v.Mynah != nil
	v.Dir = a.mynahDir()
	cfg := a.cfg.get()
	v.Place, v.SaveWAV = cfg.MynahPlace, cfg.VoiceSaveWAV
	if v.Place == "" {
		v.Place = "auto"
	}
	if v.Dir != "" {
		v.Version = readTrim(filepath.Join(v.Dir, "VERSION"))
		_, err := os.Stat(mynahPython(v.Dir, true))
		v.Installed = err == nil
		_, err = os.Stat(filepath.Join(v.Dir, "voiceserver.py"))
		v.TooOld = err != nil
		v.CanStart = v.Installed && !v.TooOld
		_, err = os.Stat(filepath.Join(v.Dir, "stt.py"))
		v.CanListen = err == nil
		v.HasEngines = !versionLess(v.Version, "1.5.0")
		v.CanSwitch = !versionLess(v.Version, "1.5.1")
		v.CanConvert = !versionLess(v.Version, "1.9.1")
		v.Engine = mynahSavedEngine(v.Dir)
		_, err = os.Stat(filepath.Join(v.Dir, ".venv-qwen"))
		v.QwenReady = err == nil
		if es, err := os.ReadDir(filepath.Join(v.Dir, "voices")); err == nil {
			for _, e := range es {
				if _, err := os.Stat(filepath.Join(v.Dir, "voices", e.Name(), "reference.wav")); err == nil {
					v.FolderVoice = append(v.FolderVoice, e.Name())
				}
			}
		}
	}
	if v.Mynah != nil && v.Mynah.Engine != "" {
		v.Engine = v.Mynah.Engine
	}
	if v.Mynah != nil {
		v.CanConvert = v.Mynah.can("convert")
	}
	return v
}

var mynahEngines = []string{"Chatterbox", "Chatterbox Turbo", "Qwen3-TTS"}

// mynahSavedEngine is the engine Mynah will load: the one picked last (settings.json).
func mynahSavedEngine(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	var st struct {
		Engine string `json:"engine"`
	}
	if err == nil && json.Unmarshal(b, &st) == nil {
		for _, e := range mynahEngines {
			if e == st.Engine {
				return e
			}
		}
	}
	return "Chatterbox"
}

// setMynahEngine picks Mynah's voice engine. While Mynah runs it switches straight
// away; otherwise it's saved in Mynah's settings, so Mynah starts with it.
func (a *App) setMynahEngine(name string) error {
	ok := false
	for _, e := range mynahEngines {
		ok = ok || e == name
	}
	if !ok {
		return errors.New("unknown voice engine")
	}
	v := a.voiceInfo()
	if v.Dir == "" {
		return errors.New("couldn't find Mynah on this computer. Choose its folder in Settings → Voice")
	}
	if !v.HasEngines {
		return errors.New("this Mynah is too old to have Chatterbox Turbo. Press Update Mynah first")
	}
	if name == "Qwen3-TTS" && !v.QwenReady {
		return errors.New("Qwen3-TTS isn't installed in Mynah yet: double-click install-qwen.bat in Mynah's folder first")
	}
	if st := mynahStatus(); st != nil {
		if !st.can("engine") {
			return errors.New("the Mynah that's open now is too old to switch from here. Pick the engine in Mynah's own window, or update and restart Mynah")
		}
		return mynahPost("/api/engine", map[string]string{"engine": name})
	}
	// Not running: write it into Mynah's settings (keeping everything else there).
	path := filepath.Join(v.Dir, "settings.json")
	data := map[string]any{}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &data)
	}
	data["engine"] = name
	b, _ := json.MarshalIndent(data, "", "  ")
	return os.WriteFile(path, b, 0o644)
}

// startMynah starts Mynah's voice server with no window. It quits by itself
// after 30 idle minutes, freeing graphics memory for the AI models.
func (a *App) startMynah() error {
	if mynahStatus() != nil {
		return nil
	}
	v := a.voiceInfo()
	switch {
	case v.Dir == "":
		return errors.New("couldn't find Mynah on this computer. Choose its folder in Settings → Voice")
	case !v.Installed:
		return errors.New("Mynah's setup isn't finished. Start Mynah once (Start Mynah.bat), then try again")
	case v.TooOld:
		return errors.New("this Mynah is too old to share its voices. Press Update Mynah in Settings → Voice")
	}
	args := []string{"launch.py", "--server", "--idle-exit", "1800"}
	if a.cfg.get().MynahPlace == "cpu" {
		args = append(args, "--cpu")
	}
	c := hiddenCmd(mynahPython(v.Dir, true), args...)
	c.Dir = v.Dir
	if err := c.Start(); err != nil {
		return fmt.Errorf("couldn't start Mynah: %w", err)
	}
	go func() { _ = c.Wait() }()
	return nil
}

// updateMynah runs Mynah's own updater, then restarts a background server so it uses the new code.
func (a *App) updateMynah(h *jobHandle) error {
	v := a.voiceInfo()
	if v.Dir == "" {
		return errors.New("couldn't find Mynah on this computer. Choose its folder in Settings → Voice")
	}
	py := mynahPython(v.Dir, false)
	if _, err := os.Stat(py); err != nil {
		return errors.New("Mynah's setup isn't finished. Start Mynah once (Start Mynah.bat), then try again")
	}
	h.set(-1, "Downloading the newest Mynah…")
	c := hiddenCmd(py, "updater.py")
	c.Dir = v.Dir
	out, err := c.CombinedOutput()
	h.logf("%s", strings.TrimSpace(string(out)))
	if err != nil {
		return fmt.Errorf("the update didn't work: %s", tailLines(string(out), 2))
	}
	nv := readTrim(filepath.Join(v.Dir, "VERSION"))
	restarted := false
	if s := mynahStatus(); s != nil && s.Background && s.Version != nv {
		if r, err := mynahRequest("POST", "/api/quit", []byte("{}"), 0); err == nil {
			r.Body.Close()
			for i := 0; i < 20 && mynahStatus() != nil; i++ {
				time.Sleep(250 * time.Millisecond)
			}
			restarted = a.startMynah() == nil
		}
	}
	msg := "Mynah is up to date (" + nv + ")."
	if nv != v.Version {
		msg = "Updated Mynah to " + nv + "."
		if s := mynahStatus(); s != nil && !s.Background && !restarted {
			msg += " Restart the Mynah window to use it."
		}
	}
	h.setResult(map[string]string{"message": msg, "version": nv})
	h.set(1, msg)
	return nil
}

func tailLines(s string, n int) string {
	ls := strings.Split(strings.TrimSpace(s), "\n")
	if len(ls) > n {
		ls = ls[len(ls)-n:]
	}
	return strings.TrimSpace(strings.Join(ls, " "))
}

func versionLess(a, b string) bool {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < 3; i++ {
		var x, y int
		if i < len(pa) {
			fmt.Sscan(pa[i], &x)
		}
		if i < len(pb) {
			fmt.Sscan(pb[i], &y)
		}
		if x != y {
			return x < y
		}
	}
	return false
}

// handleVoiceSpeak proxies one piece of text to Mynah and returns the WAV.
func (a *App) handleVoiceSpeak(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	if err != nil {
		http.Error(w, "bad request", 400)
		return
	}
	resp, err := mynahRequest("POST", "/api/speak", body, 3*time.Minute)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusServiceUnavailable)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "Mynah isn't running."})
		return
	}
	defer resp.Body.Close()
	w.Header().Set("Content-Type", resp.Header.Get("Content-Type"))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, io.LimitReader(resp.Body, 200<<20))
}

// ----- Saving a reply as an audio file -----

// voiceAudioDir is where saved replies go: Documents\AI Chat Audio.
func voiceAudioDir() string {
	home, _ := os.UserHomeDir()
	docs := filepath.Join(home, "Documents")
	if _, err := os.Stat(docs); err != nil {
		docs = home
	}
	return filepath.Join(docs, "AI Chat Audio")
}

// safeFileName turns a chat title into a file name Windows accepts.
func safeFileName(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		switch {
		case r < 32 || strings.ContainsRune(`<>:"/\|?*`, r):
			b.WriteRune(' ')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.Join(strings.Fields(b.String()), " ")
	if len([]rune(out)) > 60 {
		out = string([]rune(out)[:60])
	}
	out = strings.TrimRight(out, ". ")
	if out == "" {
		out = "Chat reply"
	}
	return out
}

// uniquePath adds " (2)", " (3)"… so nothing is overwritten.
func uniquePath(dir, name, ext string) string {
	p := filepath.Join(dir, name+ext)
	for i := 2; ; i++ {
		if _, err := os.Stat(p); err != nil {
			return p
		}
		p = filepath.Join(dir, fmt.Sprintf("%s (%d)%s", name, i, ext))
	}
}

// pcmFromWAV returns the sample data and format of a PCM WAV file.
func pcmFromWAV(b []byte) (data []byte, rate, channels, bits int, err error) {
	if len(b) < 12 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return nil, 0, 0, 0, errors.New("not a WAV file")
	}
	for i := 12; i+8 <= len(b); {
		id := string(b[i : i+4])
		n := int(uint32(b[i+4]) | uint32(b[i+5])<<8 | uint32(b[i+6])<<16 | uint32(b[i+7])<<24)
		body := i + 8
		end := body + n
		if end > len(b) {
			end = len(b)
		}
		switch id {
		case "fmt ":
			if end-body >= 16 {
				channels = int(b[body+2]) | int(b[body+3])<<8
				rate = int(b[body+4]) | int(b[body+5])<<8 | int(b[body+6])<<16 | int(b[body+7])<<24
				bits = int(b[body+14]) | int(b[body+15])<<8
			}
		case "data":
			data = b[body:end]
		}
		i = body + n + n%2
	}
	if data == nil || rate == 0 {
		return nil, 0, 0, 0, errors.New("WAV file has no sound")
	}
	return data, rate, channels, bits, nil
}

func wavFile(pcm []byte, rate, channels, bits int) []byte {
	var h bytes.Buffer
	le32 := func(v int) { h.Write([]byte{byte(v), byte(v >> 8), byte(v >> 16), byte(v >> 24)}) }
	le16 := func(v int) { h.Write([]byte{byte(v), byte(v >> 8)}) }
	h.WriteString("RIFF")
	le32(36 + len(pcm))
	h.WriteString("WAVEfmt ")
	le32(16)
	le16(1)
	le16(channels)
	le32(rate)
	le32(rate * channels * bits / 8)
	le16(channels * bits / 8)
	le16(bits)
	h.WriteString("data")
	le32(len(pcm))
	h.Write(pcm)
	return h.Bytes()
}

// saveSpeech makes one WAV of the whole reply and saves it. pieces are the
// sentences the page already split the reply into (code and markdown removed).
func (a *App) saveSpeech(h *jobHandle, pieces, voices, styles []string, voiceSel, style string, speed float64, title string) error {
	// A scene with lines in different voices: Mynah can switch voice for each line.
	// (Windows voices can't be mixed in one file, so then every line uses the first voice.)
	allMynah := len(voices) == len(pieces) && len(voices) > 0
	for _, v := range voices {
		if !strings.HasPrefix(v, "mynah:") {
			allMynah = false
		}
	}
	if !allMynah {
		voices = nil
	}
	dir := voiceAudioDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	base := safeFileName(title)
	wavPath := uniquePath(dir, base, ".wav")
	path := wavPath
	switch {
	case strings.HasPrefix(voiceSel, "mynah:") || voices != nil:
		if mynahStatus() == nil {
			if err := a.startMynah(); err != nil {
				return err
			}
		}
		for i := 0; i < 180; i++ {
			if s := mynahStatus(); s != nil && s.Ready {
				break
			}
			h.set(-1, "Waiting for Mynah's voice engine to start…")
			time.Sleep(time.Second)
		}
		var all []byte
		rate, ch, bits := 0, 0, 0
		for i, p := range pieces {
			if h.cancelled() {
				return errors.New("stopped")
			}
			h.set(float64(i)/float64(len(pieces)), fmt.Sprintf("Speaking part %d of %d", i+1, len(pieces)))
			v := voiceSel
			if voices != nil {
				v = voices[i]
			}
			st := style
			if i < len(styles) && styles[i] != "" {
				st = styles[i] // the line's mood
			}
			body, _ := json.Marshal(map[string]any{"text": p, "voice": strings.TrimPrefix(v, "mynah:"), "style": st, "speed": speed})
			r, err := mynahRequest("POST", "/api/speak", body, 3*time.Minute)
			if err != nil {
				return errors.New("Mynah stopped answering")
			}
			wav, _ := io.ReadAll(io.LimitReader(r.Body, 200<<20))
			r.Body.Close()
			if r.StatusCode != 200 {
				var e struct{ Error string }
				_ = json.Unmarshal(wav, &e)
				return fmt.Errorf("Mynah couldn't speak: %s", e.Error)
			}
			pcm, rr, cc, bb, err := pcmFromWAV(wav)
			if err != nil {
				return err
			}
			if rate == 0 {
				rate, ch, bits = rr, cc, bb
			}
			if i > 0 {
				prevVoice := voiceSel
				if voices != nil {
					prevVoice = voices[i-1]
				}
				gap := pauseAfter(pieces[i-1], prevVoice != v, speed)
				n := int(float64(rate)*gap) * ch * bits / 8
				all = append(all, make([]byte, n)...)
			}
			all = append(all, pcm...)
		}
		if err := os.WriteFile(path, wavFile(all, rate, ch, bits), 0o644); err != nil {
			return err
		}
		path = a.toMP3IfWanted(h, path, dir, base)
	case strings.HasPrefix(voiceSel, "win:"):
		h.set(-1, "Speaking with the Windows voice…")
		if err := windowsSpeechToFile(strings.Join(pieces, " "), strings.TrimPrefix(voiceSel, "win:"), speed, path); err != nil {
			return err
		}
		path = a.toMP3IfWanted(h, path, dir, base)
	default:
		return errors.New("pick a voice first (the menu at the top of the chat)")
	}
	h.setResult(map[string]string{"path": path, "name": filepath.Base(path)})
	h.set(1, "Saved "+filepath.Base(path))
	return nil
}

// windowsSpeechToFile uses Windows' built-in voices (System.Speech) to write a WAV.
// The text and voice name go through a file and environment variables, never
// into the script itself.
func windowsSpeechToFile(text, voiceName string, speed float64, out string) error {
	return windowsSpeech(text, voiceName, speed, out, false)
}

// windowsSpeech: strict = fail if that voice isn't installed (instead of using the default
// voice), for the Sound board's accents, where the wrong voice means the wrong accent.
func windowsSpeech(text, voiceName string, speed float64, out string, strict bool) error {
	if runtime.GOOS != "windows" {
		return errors.New("Windows voices can only be saved on Windows. Pick a 🐦 Mynah voice instead")
	}
	tmp, err := os.CreateTemp("", "aicm-speech-*.txt")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, _ = tmp.WriteString(text)
	tmp.Close()
	rate := int((speed - 1) * 10) // System.Speech rate: -10..10
	if rate < -10 {
		rate = -10
	} else if rate > 10 {
		rate = 10
	}
	script := `Add-Type -AssemblyName System.Speech
$s = New-Object System.Speech.Synthesis.SpeechSynthesizer
$want = $env:AICM_VOICE
$words = ($want -replace '^Microsoft\s+','' -split '[\s-]+')[0]
$v = $s.GetInstalledVoices() | Where-Object { $_.Enabled -and ($_.VoiceInfo.Name -eq $want -or ($words -and $_.VoiceInfo.Name -like "*$words*")) } | Select-Object -First 1
if ($v) { $s.SelectVoice($v.VoiceInfo.Name) } elseif ($env:AICM_STRICT -eq "1") { [Console]::Error.WriteLine("The Windows voice $want isn't installed"); exit 3 }
$s.Rate = [int]$env:AICM_RATE
$s.SetOutputToWaveFile($env:AICM_OUT)
$s.Speak([IO.File]::ReadAllText($env:AICM_TEXT, [Text.Encoding]::UTF8))
$s.Dispose()`
	c := hiddenCmd("powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script)
	strictEnv := "0"
	if strict {
		strictEnv = "1"
	}
	c.Env = append(os.Environ(), "AICM_VOICE="+voiceName, "AICM_RATE="+fmt.Sprint(rate), "AICM_OUT="+out, "AICM_TEXT="+tmp.Name(), "AICM_STRICT="+strictEnv)
	if b, err := c.CombinedOutput(); err != nil {
		return fmt.Errorf("Windows couldn't save the speech: %s", tailLines(string(b), 2))
	}
	if st, err := os.Stat(out); err != nil || st.Size() < 100 {
		return errors.New("Windows didn't make any sound for that text")
	}
	return nil
}

// mynahPost sends a small JSON request to Mynah and checks the answer.
func mynahPost(path string, body any) error {
	b, _ := json.Marshal(body)
	r, err := mynahRequest("POST", path, b, 30*time.Second)
	if err != nil {
		return errors.New("Mynah isn't running")
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		var e struct{ Error string }
		_ = json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&e)
		if e.Error == "" {
			e.Error = r.Status
		}
		return errors.New(e.Error)
	}
	return nil
}

// setMynahPlace saves where Mynah should run and tells a running Mynah.
func (a *App) setMynahPlace(place string) error {
	if place != "gpu" && place != "cpu" {
		place = "auto"
	}
	if err := a.cfg.update(func(c *Config) { c.MynahPlace = place }); err != nil {
		return err
	}
	if s := mynahStatus(); s.can("device") {
		dev := map[string]string{"gpu": "cuda", "cpu": "cpu", "auto": "auto"}[place]
		return mynahPost("/api/device", map[string]string{"device": dev})
	}
	return nil
}

// makeRoomForModel frees Mynah's graphics memory before a big model loads,
// when "Auto" is chosen and the model plus Mynah wouldn't fit together.
// Mynah loads again by itself the next time it has to speak.
func (a *App) makeRoomForModel(model string) {
	if a.cfg.get().MynahPlace != "" && a.cfg.get().MynahPlace != "auto" {
		return
	}
	st := mynahStatus()
	if st == nil || !st.Loaded || st.Device != "cuda" || !st.can("unload") {
		return
	}
	vram := a.sysInfo().VRAMGB
	if vram <= 0 {
		return
	}
	// Already loaded in Ollama? Then it already fits next to Mynah.
	if run, err := a.ollama.Running(); err == nil {
		for _, m := range run {
			if m.Name == model {
				return
			}
		}
	}
	var sizeGB float64
	if ms, err := a.ollama.Models(); err == nil {
		for _, m := range ms {
			if m.Name == model || m.Name == model+":latest" {
				sizeGB = float64(m.Size) / 1e9
			}
		}
	}
	const mynahGB, headroomGB = 4.5, 1.5
	if sizeGB > 0 && sizeGB+mynahGB+headroomGB > vram {
		if mynahPost("/api/unload", map[string]any{}) == nil {
			a.jobs.log("info", "Freed Mynah's graphics memory so %s fits (it reloads when it next speaks)", model)
		}
	}
}

// handleVoiceListen passes a recording to Mynah and returns the words.
func (a *App) handleVoiceListen(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 60<<20))
	if err != nil || len(body) < 44 {
		w.WriteHeader(400)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "No recording received."})
		return
	}
	st := mynahStatus()
	if st == nil {
		w.WriteHeader(503)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "Mynah isn't running."})
		return
	}
	if !st.can("listen") {
		w.WriteHeader(501)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "Mynah needs an update to understand speech: Settings → Voice → Update Mynah."})
		return
	}
	req, _ := http.NewRequest("POST", mynahAddr+"/api/listen", bytes.NewReader(body))
	req.Header.Set("X-Mynah-Client", mynahClient)
	req.Header.Set("Content-Type", "audio/wav")
	resp, err := (&http.Client{Timeout: 5 * time.Minute}).Do(req)
	if err != nil {
		w.WriteHeader(503)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "Mynah stopped answering."})
		return
	}
	defer resp.Body.Close()
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, io.LimitReader(resp.Body, 1<<20))
}

// mynahMP3 asks Mynah to turn a WAV into an MP3.
func mynahMP3(wav []byte) ([]byte, error) {
	req, _ := http.NewRequest("POST", mynahAddr+"/api/mp3", bytes.NewReader(wav))
	req.Header.Set("X-Mynah-Client", mynahClient)
	req.Header.Set("Content-Type", "audio/wav")
	resp, err := (&http.Client{Timeout: 5 * time.Minute}).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("Mynah couldn't make the MP3 (%s)", resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 500<<20))
}

// toMP3IfWanted converts a saved WAV to MP3 (about 10 times smaller) when
// Mynah 1.4+ is running and WAV wasn't chosen. Otherwise the WAV stays.
func (a *App) toMP3IfWanted(h *jobHandle, wavPath, dir, base string) string {
	if a.cfg.get().VoiceSaveWAV || !mynahStatus().can("mp3") {
		return wavPath
	}
	h.set(-1, "Making the MP3…")
	wav, err := os.ReadFile(wavPath)
	if err != nil {
		return wavPath
	}
	mp3, err := mynahMP3(wav)
	if err != nil || len(mp3) < 100 {
		return wavPath
	}
	mp3Path := uniquePath(dir, base, ".mp3")
	if os.WriteFile(mp3Path, mp3, 0o644) != nil {
		return wavPath
	}
	_ = os.Remove(wavPath)
	return mp3Path
}

// soundTagsLive reports whether Mynah is running with an engine that turns
// tags like [laugh] into real sounds (Chatterbox Turbo), and which tags.
func (a *App) soundTagsLive() (bool, []string) {
	st := mynahStatus()
	if st != nil {
		if !st.TagsWork || len(st.SoundTags) == 0 {
			return false, nil
		}
		return true, st.SoundTags
	}
	// Not running yet: it will start with the engine picked last.
	if d := a.mynahDir(); d != "" && !versionLess(readTrim(filepath.Join(d, "VERSION")), "1.5.0") && mynahSavedEngine(d) == "Chatterbox Turbo" {
		return true, []string{"laugh", "chuckle", "sigh", "gasp", "cough", "groan", "sniff", "shush", "clear throat"}
	}
	return false, nil
}

// pauseAfter: the silence after a spoken piece, by how it ends, the same as
// when reading aloud in the chat (Mynah already leaves ~0.1 s around each clip).
func pauseAfter(piece string, newSpeaker bool, speed float64) float64 {
	t := strings.TrimRight(piece, " \t\"')]")
	para := strings.HasSuffix(strings.TrimRight(piece, " \t"), "\n")
	t = strings.TrimRight(t, "\n \"')]")
	p := 0.08
	switch {
	case strings.HasSuffix(t, "…") || strings.HasSuffix(t, "..."):
		p = 0.38
	case strings.HasSuffix(t, "?"):
		p = 0.26
	case strings.HasSuffix(t, ".") || strings.HasSuffix(t, "!"):
		p = 0.18
	case strings.HasSuffix(t, ":") || strings.HasSuffix(t, ";"):
		p = 0.16
	}
	if para {
		p += 0.25
	}
	if newSpeaker {
		p += 0.15
	}
	if speed < 0.5 {
		speed = 1
	}
	return p / speed
}
