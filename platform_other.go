//go:build !windows

// Non-Windows support is kept simple: it exists so the app can be developed
// and tested on Linux/macOS. Windows is the real target.
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

func appDataDir() string {
	if d := os.Getenv("AICM_DATA_DIR"); d != "" {
		return d
	}
	d, err := os.UserConfigDir()
	if err != nil {
		d = os.TempDir()
	}
	return filepath.Join(d, appID)
}

func fatal(msg string) {
	fmt.Fprintln(os.Stderr, msg)
	os.Exit(1)
}

func findOllama() (string, string) {
	if p, err := exec.LookPath("ollama"); err == nil {
		return p, ""
	}
	for _, p := range []string{"/usr/local/bin/ollama", "/usr/bin/ollama", "/Applications/Ollama.app/Contents/Resources/ollama"} {
		if _, err := os.Stat(p); err == nil {
			return p, ""
		}
	}
	return "", ""
}

func startOllama(cli, _ string, env []string) error {
	cmd := exec.Command(cli, "serve")
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Start()
}

func stopOllama() error {
	return exec.Command("pkill", "-f", "ollama serve").Run()
}

func installOllama(ctx context.Context, h *jobHandle) error {
	_ = openURL("https://ollama.com/download")
	return errors.New("automatic install is only available on Windows. The Ollama download page has been opened for you")
}

func findOpenCode() string {
	if p, err := exec.LookPath("opencode"); err == nil {
		return p
	}
	home, _ := os.UserHomeDir()
	p := filepath.Join(home, ".opencode", "bin", "opencode")
	if _, err := os.Stat(p); err == nil {
		return p
	}
	return ""
}

func findVSCode() string {
	p, _ := exec.LookPath("code")
	return p
}

func openInVSCode(path string) error {
	c := findVSCode()
	if c == "" {
		return errors.New("VS Code isn't installed")
	}
	return exec.Command(c, path).Start()
}

func launchAgent(o LaunchOpts) error {
	extra := ""
	if o.ConfigOnly {
		extra = " --config"
	}
	script := fmt.Sprintf("cd %q && %q launch opencode --model %q%s; echo; read -p 'Press Enter to close…'", o.Dir, o.Ollama, o.Model, extra)
	for _, term := range [][]string{
		{"x-terminal-emulator", "-e", "bash", "-c", script},
		{"gnome-terminal", "--", "bash", "-c", script},
		{"konsole", "-e", "bash", "-c", script},
		{"xterm", "-e", "bash", "-c", script},
	} {
		if p, err := exec.LookPath(term[0]); err == nil {
			cmd := exec.Command(p, term[1:]...)
			cmd.Env = o.Env
			cmd.Dir = o.Dir
			return cmd.Start()
		}
	}
	if runtime.GOOS == "darwin" {
		return exec.Command("osascript", "-e", fmt.Sprintf(`tell app "Terminal" to do script %q`, script)).Start()
	}
	return errors.New("no terminal app found")
}

func pickFolder(title string) (string, error) {
	if p, err := exec.LookPath("zenity"); err == nil {
		out, err := exec.Command(p, "--file-selection", "--directory", "--title="+title).Output()
		if err != nil {
			return "", errors.New("no folder chosen")
		}
		return strings.TrimSpace(string(out)), nil
	}
	return "", errors.New("folder picker not available here. Type the folder path instead")
}

func systemInfo() SysInfo {
	si := SysInfo{OS: runtime.GOOS}
	if f, err := os.Open("/proc/meminfo"); err == nil {
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			fs := strings.Fields(sc.Text())
			if len(fs) >= 2 && fs[0] == "MemTotal:" {
				kb, _ := strconv.ParseFloat(fs[1], 64)
				si.RAMGB = kb / (1 << 20)
			}
		}
		f.Close()
	}
	if p, err := exec.LookPath("nvidia-smi"); err == nil {
		out, err := exec.Command(p, "--query-gpu=name,memory.total", "--format=csv,noheader,nounits").Output()
		if err == nil {
			for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
				parts := strings.Split(line, ",")
				if len(parts) == 2 {
					mb, _ := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
					if mb/1024 > si.VRAMGB {
						si.VRAMGB, si.GPU = mb/1024, strings.TrimSpace(parts[0])
					}
				}
			}
		}
	}
	// Test hooks.
	if v := os.Getenv("AICM_FAKE_VRAM"); v != "" {
		si.VRAMGB, _ = strconv.ParseFloat(v, 64)
		si.GPU = "Test GPU"
	}
	if v := os.Getenv("AICM_FAKE_RAM"); v != "" {
		si.RAMGB, _ = strconv.ParseFloat(v, 64)
	}
	return si
}

func diskFree(path string) (int64, error) {
	for path != "" {
		var st syscall.Statfs_t
		if err := syscall.Statfs(path, &st); err == nil {
			return int64(st.Bavail) * int64(st.Bsize), nil
		}
		parent := filepath.Dir(path)
		if parent == path {
			break
		}
		path = parent
	}
	return 0, errors.New("unknown")
}

func ollamaModelsDir() string {
	if d := os.Getenv("OLLAMA_MODELS"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".ollama", "models")
}

// Env vars aren't persisted outside Windows; the config file covers it.
func setUserEnv(name, value string) error {
	if value == "" {
		return os.Unsetenv(name)
	}
	return os.Setenv(name, value)
}
func getUserEnv(name string) string { return os.Getenv(name) }

func setAutostart(on bool) error {
	if on {
		return errors.New("start with computer is only available on Windows")
	}
	return nil
}

func createShortcuts(exe, icon string) error {
	return errors.New("shortcuts are only available on Windows")
}
func isInstalled() bool                       { return false }
func installSelf(icon string) (string, error) { return "", errors.New("only available on Windows") }
func uninstallSelf() error                    { return errors.New("only available on Windows") }
func openPath(p string) error                 { return openURL(p) }
func notify(title, msg string)                {}

func openURL(u string) error {
	if runtime.GOOS == "darwin" {
		return exec.Command("open", u).Start()
	}
	return exec.Command("xdg-open", u).Start()
}

func openAppWindow(url, dataDir string) error {
	for _, b := range []string{"google-chrome", "chromium", "chromium-browser", "microsoft-edge"} {
		if p, err := exec.LookPath(b); err == nil {
			return exec.Command(p, "--app="+url, "--user-data-dir="+filepath.Join(dataDir, "window"), "--window-size=1180,800").Start()
		}
	}
	fmt.Println("Open", url)
	return openURL(url)
}

// findBrowser returns a Chromium-based browser for checking pages.
func findBrowser() string {
	for _, b := range []string{"google-chrome", "chromium", "chromium-browser", "microsoft-edge"} {
		if p, err := exec.LookPath(b); err == nil {
			return p
		}
	}
	return ""
}

func runTray(a *App) { <-a.quit }

func hiddenCmd(name string, args ...string) *exec.Cmd {
	c := exec.Command(name, args...)
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return c
}

func setExplorerMenu(on bool) error { return errors.New("only available on Windows") }
func setExplorerMenuFor(exe string, on bool) error {
	return errors.New("only available on Windows")
}

func setOllamaTrayAutostart(on bool) {}

func killTree(pid int) error { return syscall.Kill(-pid, syscall.SIGTERM) }

func installedExe() string { return "" }
