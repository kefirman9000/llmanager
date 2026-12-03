//go:build !windows

package main

import (
	"os/exec"
	"syscall"
)

// On Linux/macOS, commands start in their own process group (hiddenCmd sets
// Setpgid), so the whole group can be stopped together.
type procGroup struct{ pid int }

func startGrouped(c *exec.Cmd) (*procGroup, error) {
	if err := c.Start(); err != nil {
		return nil, err
	}
	return &procGroup{pid: c.Process.Pid}, nil
}

// Running reports whether anything in the group is still alive (0 or 1).
func (g *procGroup) Running() int {
	if g == nil {
		return 0
	}
	if syscall.Kill(-g.pid, 0) == nil {
		return 1
	}
	return 0
}

func (g *procGroup) Close() {
	if g != nil {
		_ = syscall.Kill(-g.pid, syscall.SIGKILL)
	}
}
