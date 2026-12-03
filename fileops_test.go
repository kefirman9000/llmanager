package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func callTool(a *App, s *agentSession, name string, args map[string]any) string {
	var tc agentToolCall
	tc.Function.Name, tc.Function.Arguments = name, args
	return a.agentTool(context.Background(), s, tc)
}

func TestDeleteMoveTools(t *testing.T) {
	root := t.TempDir()
	a := &App{cfg: &configStore{path: filepath.Join(t.TempDir(), "c.json")}, dataDir: t.TempDir()}
	s := newSession("p1", root)
	s.approval = "auto"
	s.beginTurn("i0")
	os.MkdirAll(filepath.Join(root, "old", "sub"), 0o755)
	os.WriteFile(filepath.Join(root, "old", "a.txt"), []byte("A"), 0o644)
	os.WriteFile(filepath.Join(root, "old", "sub", "b.txt"), []byte("B"), 0o644)
	os.WriteFile(filepath.Join(root, "x.txt"), []byte("X"), 0o644)
	os.WriteFile(filepath.Join(root, ".env"), []byte("SECRET"), 0o644)

	if out := callTool(a, s, "move_file", map[string]any{"from": "x.txt", "to": "docs/y.txt"}); !strings.HasPrefix(out, "Moved") {
		t.Fatalf("move: %s", out)
	}
	if _, err := os.Stat(filepath.Join(root, "docs", "y.txt")); err != nil {
		t.Error("moved file missing")
	}
	if out := callTool(a, s, "move_file", map[string]any{"from": "old", "to": "old/sub/inner"}); !strings.Contains(out, "inside itself") {
		t.Errorf("move into itself: %s", out)
	}
	if out := callTool(a, s, "delete_file", map[string]any{"path": ".env"}); !strings.Contains(out, "protected") {
		t.Errorf("deleting a secret file: %s", out)
	}
	if out := callTool(a, s, "delete_file", map[string]any{"path": "."}); !strings.Contains(out, "whole project") {
		t.Errorf("deleting the project: %s", out)
	}
	if out := callTool(a, s, "delete_file", map[string]any{"path": "../" + filepath.Base(root)}); !strings.Contains(out, "Error") {
		t.Errorf("deleting outside: %s", out)
	}
	// Folder delete asks even in Full auto: approve it from "the user".
	go func() {
		for i := 0; i < 200; i++ {
			s.mu.Lock()
			for _, ch := range s.pending {
				ch <- true
			}
			s.mu.Unlock()
			if _, err := os.Stat(filepath.Join(root, "old")); os.IsNotExist(err) {
				return
			}
			sleepMs(10)
		}
	}()
	if out := callTool(a, s, "delete_file", map[string]any{"path": "old"}); !strings.HasPrefix(out, "Deleted old (2 file") {
		t.Fatalf("delete folder: %s", out)
	}
	// Per-file undo brings everything back.
	if _, err := a.undoFrom(s, 1); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"old/a.txt", "old/sub/b.txt", "x.txt"} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(f))); err != nil {
			t.Errorf("%s not restored", f)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "docs", "y.txt")); err == nil {
		t.Error("moved copy not removed by undo")
	}
}

func sleepMs(n int) { time.Sleep(time.Duration(n) * time.Millisecond) }
