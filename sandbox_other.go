//go:build !windows

package main

import "os/exec"

// Low-integrity processes are a Windows feature. Elsewhere "locked" still
// redirects the environment and refuses commands that reach outside.
func applyLowIntegrity(c *exec.Cmd, root string) error { return errNoLowIntegrity }

func unlabelLow(root string) {}

const lowIntegritySupported = false
