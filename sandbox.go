package main

// Project containment: keep everything a project's commands do inside the
// project folder.
//
// Three levels, chosen per project:
//
//   - "contained" (default): commands run with an environment that points
//     every temp folder, package cache, global-install folder and Python
//     user folder into <project>/.sandbox, Python packages go into the
//     project's own .venv (pip refuses to install anywhere else), and
//     commands that mention a path outside the project always ask first.
//   - "locked": everything above, plus commands that mention a path outside
//     the project are refused, and (on Windows) commands run at low
//     integrity so Windows itself stops them writing anywhere except the
//     project folder.
//   - "off": the old behaviour (commands use your normal environment).

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

const (
	isoContained = "contained"
	isoLocked    = "locked"
	isoOff       = "off"
	sandboxDir   = ".sandbox"
)

func normIsolation(v string) string {
	switch v {
	case isoLocked, isoOff:
		return v
	}
	return isoContained
}

// isolationFor returns the containment level for a project folder.
func (a *App) isolationFor(root string) string {
	for _, p := range a.cfg.get().Projects {
		if sameDir(p.Path, root) {
			return normIsolation(p.Isolation)
		}
	}
	return isoContained
}

func sameDir(a, b string) bool {
	aa, _ := filepath.Abs(a)
	bb, _ := filepath.Abs(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(filepath.Clean(aa), filepath.Clean(bb))
	}
	return filepath.Clean(aa) == filepath.Clean(bb)
}

// ensureSandbox creates <root>/.sandbox with the folders the environment
// points at, and a .gitignore so none of it ends up in Git.
func ensureSandbox(root string) (string, error) {
	sb := filepath.Join(root, sandboxDir)
	for _, d := range []string{"tmp", "cache", "global", "home", "appdata/Roaming", "appdata/Local", "config", "data"} {
		if err := os.MkdirAll(filepath.Join(sb, filepath.FromSlash(d)), 0o755); err != nil {
			return "", err
		}
	}
	gi := filepath.Join(sb, ".gitignore")
	if _, err := os.Stat(gi); err != nil {
		_ = os.WriteFile(gi, []byte("# Made by Local AI Coding Manager: temp files and caches for this project.\n*\n"), 0o644)
	}
	readme := filepath.Join(sb, "README.txt")
	if _, err := os.Stat(readme); err != nil {
		_ = os.WriteFile(readme, []byte("This folder holds temp files, download caches and tools that commands in this\r\n"+
			"project installed, so they don't spread across your computer.\r\n"+
			"It's safe to delete; it will be recreated when needed.\r\n"), 0o644)
	}
	return sb, nil
}

// venvDir returns the project's Python virtual environment, if it has one.
func venvDir(root string) string {
	for _, n := range []string{".venv", "venv", "env"} {
		d := filepath.Join(root, n)
		if _, err := os.Stat(filepath.Join(d, "pyvenv.cfg")); err == nil {
			return d
		}
	}
	return ""
}

func venvBin(venv string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(venv, "Scripts")
	}
	return filepath.Join(venv, "bin")
}

// sandboxEnv builds the environment for commands run in a project.
func sandboxEnv(root, level string) []string {
	base := os.Environ()
	extra := []string{"PYTHONUNBUFFERED=1", "FORCE_COLOR=0", "NO_COLOR=1", "BROWSER=none"}
	if level == isoOff {
		return append(base, extra...)
	}
	sb, err := ensureSandbox(root)
	if err != nil {
		return append(base, extra...)
	}
	j := func(p ...string) string { return filepath.Join(append([]string{sb}, p...)...) }
	set := map[string]string{
		// Temp files
		"TEMP": j("tmp"), "TMP": j("tmp"), "TMPDIR": j("tmp"),
		// Python
		"PIP_CACHE_DIR": j("cache", "pip"), "PIP_REQUIRE_VIRTUALENV": "true", "PYTHONUSERBASE": j("global", "python"),
		"PIP_DISABLE_PIP_VERSION_CHECK": "1", "UV_CACHE_DIR": j("cache", "uv"), "UV_TOOL_DIR": j("global", "uv-tools"),
		"POETRY_CACHE_DIR": j("cache", "poetry"), "POETRY_VIRTUALENVS_IN_PROJECT": "true", "PIPENV_VENV_IN_PROJECT": "1",
		"PYTHONPYCACHEPREFIX": j("cache", "pycache"), "MPLCONFIGDIR": j("cache", "matplotlib"),
		"HF_HOME": j("cache", "huggingface"), "TORCH_HOME": j("cache", "torch"),
		// JavaScript
		"npm_config_cache": j("cache", "npm"), "npm_config_prefix": j("global", "npm"), "npm_config_update_notifier": "false",
		"YARN_CACHE_FOLDER": j("cache", "yarn"), "YARN_GLOBAL_FOLDER": j("global", "yarn"),
		"PNPM_HOME": j("global", "pnpm"), "npm_config_store_dir": j("cache", "pnpm-store"),
		"BUN_INSTALL": j("global", "bun"), "BUN_INSTALL_CACHE_DIR": j("cache", "bun"),
		"PLAYWRIGHT_BROWSERS_PATH": j("cache", "ms-playwright"), "PUPPETEER_CACHE_DIR": j("cache", "puppeteer"),
		"ELECTRON_CACHE": j("cache", "electron"), "CYPRESS_CACHE_FOLDER": j("cache", "cypress"),
		// Go, Rust, .NET, Java
		"GOPATH": j("global", "go"), "GOCACHE": j("cache", "go-build"), "GOMODCACHE": j("cache", "go-mod"),
		"CARGO_HOME": j("global", "cargo"), "RUSTUP_HOME": "", // keep the user's toolchains
		"NUGET_PACKAGES": j("cache", "nuget"), "DOTNET_CLI_HOME": j("home"), "DOTNET_CLI_TELEMETRY_OPTOUT": "1",
		"GRADLE_USER_HOME": j("cache", "gradle"),
		// General
		"XDG_CACHE_HOME": j("cache"), "XDG_CONFIG_HOME": j("config"), "XDG_DATA_HOME": j("data"), "XDG_STATE_HOME": j("data"),
		"AICM_PROJECT": root, "AICM_SANDBOX": sb,
	}
	if level == isoLocked {
		// Programs that save settings in your user folder save them here instead.
		set["HOME"] = j("home")
		set["npm_config_userconfig"] = j("config", "npmrc")
		if runtime.GOOS == "windows" {
			set["APPDATA"] = j("appdata", "Roaming")
			set["LOCALAPPDATA"] = j("appdata", "Local")
		}
	}
	// Tools installed "globally" by this project's commands run from its sandbox.
	pathAdd := []string{j("global", "npm"), j("global", "npm", "bin"), j("global", "python", "Scripts"), j("global", "python", "bin"),
		j("global", "pnpm"), j("global", "cargo", "bin"), j("global", "go", "bin"), filepath.Join(root, "node_modules", ".bin")}
	if v := venvDir(root); v != "" {
		set["VIRTUAL_ENV"] = v
		pathAdd = append([]string{venvBin(v)}, pathAdd...)
	}
	out := make([]string, 0, len(base)+len(set)+len(extra))
	pathKey, pathVal := "PATH", ""
	for _, kv := range base {
		k, v, _ := strings.Cut(kv, "=")
		if strings.EqualFold(k, "PATH") {
			pathKey, pathVal = k, v
			continue
		}
		if _, over := lookupFold(set, k); over {
			continue
		}
		if strings.EqualFold(k, "PYTHONHOME") { // would break the venv
			continue
		}
		out = append(out, kv)
	}
	for k, v := range set {
		if v == "" {
			continue
		}
		out = append(out, k+"="+v)
	}
	out = append(out, pathKey+"="+strings.Join(pathAdd, string(os.PathListSeparator))+string(os.PathListSeparator)+pathVal)
	return append(out, extra...)
}

func lookupFold(m map[string]string, k string) (string, bool) {
	if v, ok := m[k]; ok {
		return v, true
	}
	for mk, v := range m {
		if strings.EqualFold(mk, k) {
			return v, true
		}
	}
	return "", false
}

// pipInstallRe spots commands that install Python packages.
var pipInstallRe = regexp.MustCompile(`(?i)\b(pip3?|python3?(\.exe)?\s+-m\s+pip|py\s+-m\s+pip)\s+install\b`)

// prepareCommand runs before a project command: if it installs Python
// packages and the project has no virtual environment yet, make one so the
// packages stay in the project. Returns a note for the output, if any.
func prepareCommand(ctx context.Context, root, command, level string) string {
	if level == isoOff || !pipInstallRe.MatchString(command) || venvDir(root) != "" {
		return ""
	}
	py := findPython()
	if py == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	c := hiddenCmd(py, "-m", "venv", ".venv")
	c.Dir = root
	c.Env = sandboxEnv(root, isoContained)
	if out, err := c.CombinedOutput(); err != nil {
		return fmt.Sprintf("(Tried to make a private Python environment (.venv) for this project first, but it failed: %v %s)\n", err, strings.TrimSpace(string(out)))
	}
	return "(Made a private Python environment in .venv so packages install into this project only.)\n"
}

func findPython() string {
	names := []string{"python3", "python"}
	if runtime.GOOS == "windows" {
		names = []string{"python", "py", "python3"}
	}
	for _, n := range names {
		if p, err := exec.LookPath(n); err == nil {
			// Skip the Microsoft Store stub that just opens the Store.
			if strings.Contains(strings.ToLower(p), `\microsoft\windowsapps\`) {
				continue
			}
			return p
		}
	}
	return ""
}

// projectCommand builds an *exec.Cmd for a shell command in a project, with
// the project's containment applied.
func (a *App) projectCommand(root, command string) (*exec.Cmd, string) {
	level := a.isolationFor(root)
	var c *exec.Cmd
	if runtime.GOOS == "windows" {
		c = hiddenCmd("cmd.exe", "/d", "/s", "/c", command)
	} else {
		c = hiddenCmd("sh", "-c", command)
	}
	c.Dir = root
	c.Env = sandboxEnv(root, level)
	note := ""
	if level == isoLocked && lowIntegritySupported {
		if err := applyLowIntegrity(c, root); err != nil {
			note = "(Couldn't apply Windows' write protection to this command (" + err.Error() + "). It runs with the other containment rules.)\n"
		}
	}
	return c, note
}

var errNoLowIntegrity = errors.New("only available on Windows")
