package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOutsidePathDetection(t *testing.T) {
	root := t.TempDir()
	cases := map[string]string{
		"cd .. && ls":                    "danger",
		"cat ../secret.txt":              "danger",
		"python ..\\..\\x.py":            "danger",
		"type %USERPROFILE%\\notes.txt":  "danger",
		"copy a.txt %APPDATA%\\x":        "danger",
		"dir $env:LOCALAPPDATA":          "danger",
		"ls $HOME/Desktop":               "danger",
		"ls ~ ":                          "danger",
		"copy x \\\\server\\share\\x":    "danger",
		"echo loading...":                "",
		"python src/../main.py":          "",
		"node ./scripts/build.js":        "",
		"git log --oneline HEAD~3..HEAD": "",
		"python -c \"print('a..b')\"":    "",
	}
	for cmd, want := range cases {
		if got := classifyCommandAt(cmd, root, isoContained).Level; got != want {
			t.Errorf("%q: got %q want %q", cmd, got, want)
		}
	}
	// Locked projects refuse instead of asking.
	if got := classifyCommandAt("cat ../x", root, isoLocked).Level; got != "block" {
		t.Errorf("locked: got %q want block", got)
	}
	// Contained projects keep global installs inside, so no extra warning.
	if got := classifyCommandAt("npm install -g typescript", root, isoContained).Level; got != "network" {
		t.Errorf("contained npm -g: got %q want network", got)
	}
}

func TestSafeJoinSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Skip("symlinks not available")
	}
	// A new file through a link that leads outside must be refused.
	if _, err := safeJoin(root, "link/new/file.txt"); err == nil {
		t.Error("write through symlink to outside was allowed")
	}
	if _, err := safeJoin(root, "sub/new.txt"); err != nil {
		t.Errorf("normal new file refused: %v", err)
	}
	if _, err := safeJoin(root, "a.txt:hidden"); err == nil {
		t.Error("alternate data stream name allowed")
	}
}

func TestSandboxEnv(t *testing.T) {
	root := t.TempDir()
	env := strings.Join(sandboxEnv(root, isoContained), "\n")
	for _, want := range []string{"TEMP=" + filepath.Join(root, ".sandbox", "tmp"), "PIP_REQUIRE_VIRTUALENV=true", "npm_config_prefix=" + filepath.Join(root, ".sandbox", "global", "npm")} {
		if !strings.Contains(env, want) {
			t.Errorf("missing %s", want)
		}
	}
	if _, err := os.Stat(filepath.Join(root, ".sandbox", ".gitignore")); err != nil {
		t.Error("sandbox .gitignore not created")
	}
	if strings.Contains(strings.Join(sandboxEnv(root, isoOff), "\n"), "PIP_REQUIRE_VIRTUALENV") {
		t.Error("off mode should not redirect")
	}
}
