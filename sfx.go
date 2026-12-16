package main

// The Sound board on the Chat page: grunts, laughs, yells… for games and videos.
// The sounds themselves are made in the page (a built-in voice synthesizer, or
// a Mynah / Windows voice, then effects). Here: Windows voices as WAV (the page
// can't record speechSynthesis), and saving finished sounds to a folder.

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// sfxDir is where Sound board sounds go: Documents\Game Voice Sounds.
func sfxDir() string {
	home, _ := os.UserHomeDir()
	docs := filepath.Join(home, "Documents")
	if _, err := os.Stat(docs); err != nil {
		docs = home
	}
	return filepath.Join(docs, "Game Voice Sounds")
}

func jsonError(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

// handleWinWAV speaks a short text with a Windows voice and returns the WAV.
func (a *App) handleWinWAV(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Text   string  `json:"text"`
		Voice  string  `json:"voice"`
		Speed  float64 `json:"speed"`
		Strict bool    `json:"strict"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&req); err != nil || strings.TrimSpace(req.Text) == "" {
		jsonError(w, 400, "nothing to say")
		return
	}
	if req.Speed <= 0 {
		req.Speed = 1
	}
	tmp, err := os.CreateTemp("", "aicm-sfx-*.wav")
	if err != nil {
		jsonError(w, 500, err.Error())
		return
	}
	path := tmp.Name()
	tmp.Close()
	defer os.Remove(path)
	if err := windowsSpeech(req.Text, req.Voice, req.Speed, path, req.Strict); err != nil {
		jsonError(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	b, err := os.ReadFile(path)
	if err != nil {
		jsonError(w, 500, err.Error())
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(b)
}

// handleVoiceConvert sends a short sound (WAV) to Mynah's voice changer:
// ?voice=NAME -> the same sound in that voice.
func (a *App) handleVoiceConvert(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 40<<20))
	if err != nil {
		jsonError(w, 400, "the sound is too big")
		return
	}
	st := mynahStatus()
	if st == nil {
		jsonError(w, http.StatusServiceUnavailable, "Mynah isn't running.")
		return
	}
	if !st.can("convert") {
		jsonError(w, http.StatusServiceUnavailable, "Re-voicing needs Mynah 1.9.1 or newer: Settings → Voice → Update Mynah.")
		return
	}
	// The first time, Mynah downloads its voice changer (about 1 GB).
	resp, err := mynahRequest("POST", "/api/convert?voice="+url.QueryEscape(r.URL.Query().Get("voice")), body, 30*time.Minute)
	if err != nil {
		jsonError(w, http.StatusServiceUnavailable, "Mynah stopped answering.")
		return
	}
	defer resp.Body.Close()
	w.Header().Set("Content-Type", resp.Header.Get("Content-Type"))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, io.LimitReader(resp.Body, 100<<20))
}

// sfxName makes a file or folder name safe ("Orc grunt 03"), without the
// ".wav" (added here) and without any folder parts.
func sfxName(s, def string) string {
	s = strings.TrimSuffix(strings.TrimSpace(s), ".wav")
	s = strings.ReplaceAll(strings.ReplaceAll(s, "/", " "), "\\", " ")
	s = strings.TrimLeft(safeFileName(s), ". ")
	if s == "" || s == "Chat reply" {
		return def
	}
	return s
}

// handleSfxSave saves one WAV the page made: POST body = the WAV,
// ?name=orc grunt 01&pack=Orc (pack = a subfolder, optional).
func (a *App) handleSfxSave(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<20))
	if err != nil {
		jsonError(w, 400, "the sound is too big")
		return
	}
	if _, _, _, _, err := pcmFromWAV(b); err != nil {
		jsonError(w, 400, err.Error())
		return
	}
	dir := sfxDir()
	if p := strings.TrimSpace(r.URL.Query().Get("pack")); p != "" {
		dir = filepath.Join(dir, sfxName(p, "Sound pack"))
	}
	if sub := strings.TrimSpace(r.URL.Query().Get("sub")); sub != "" { // a character's folder inside the pack
		dir = filepath.Join(dir, sfxName(sub, "Character"))
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		jsonError(w, 500, err.Error())
		return
	}
	name := sfxName(r.URL.Query().Get("name"), "sound")
	path := filepath.Join(dir, name+".wav")
	if r.URL.Query().Get("replace") != "1" {
		path = uniquePath(dir, name, ".wav")
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		jsonError(w, 500, err.Error())
		return
	}
	writeJSON(w, map[string]string{"path": path, "name": filepath.Base(path), "dir": dir})
}

// openSfxDir opens the sounds folder (or a pack inside it).
func openSfxDir(pack string) error {
	dir := sfxDir()
	if pack = strings.TrimSpace(pack); pack != "" {
		dir = filepath.Join(dir, sfxName(pack, "Sound pack"))
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return errors.New("couldn't make the folder " + dir)
	}
	return openPath(dir)
}

// WinVoice is a voice Windows can save to a file (System.Speech), with its language,
// e.g. en-IN for English with an Indian accent.
type WinVoice struct {
	Name    string `json:"name"`
	Culture string `json:"culture"`
	Gender  string `json:"gender"`
}

// windowsVoiceList lists the installed System.Speech voices (Windows only).
func windowsVoiceList() ([]WinVoice, error) {
	out := []WinVoice{}
	if runtime.GOOS != "windows" {
		return out, nil
	}
	script := `Add-Type -AssemblyName System.Speech
$s = New-Object System.Speech.Synthesis.SpeechSynthesizer
$s.GetInstalledVoices() | Where-Object { $_.Enabled } | ForEach-Object { $_.VoiceInfo.Name + "|" + $_.VoiceInfo.Culture.Name + "|" + $_.VoiceInfo.Gender }`
	b, err := hiddenCmd("powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", script).Output()
	if err != nil {
		return out, errors.New("couldn't list the Windows voices")
	}
	for _, line := range strings.Split(string(b), "\n") {
		p := strings.Split(strings.TrimSpace(line), "|")
		if len(p) == 3 && p[0] != "" {
			out = append(out, WinVoice{Name: p[0], Culture: p[1], Gender: p[2]})
		}
	}
	return out, nil
}
