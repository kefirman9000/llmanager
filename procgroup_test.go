package main

import (
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestRunShellStopsLeftovers(t *testing.T) {
	if _, err := exec.LookPath("sleep"); err != nil {
		t.Skip("no sleep")
	}
	a := &App{cfg: &configStore{}}
	root := t.TempDir()
	start := time.Now()
	out, err := a.runShell(context.Background(), root, "sleep 30 & echo started", 20*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 8*time.Second {
		t.Errorf("waited for the background program (%v)", time.Since(start))
	}
	if !strings.Contains(out, "started") || !strings.Contains(out, "left") {
		t.Errorf("output: %q", out)
	}
	if b, _ := exec.Command("pgrep", "-f", "sleep 30").Output(); len(strings.TrimSpace(string(b))) > 0 {
		t.Errorf("background program still running: %s", b)
	}
}
