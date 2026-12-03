//go:build windows

package main

// "Locked" containment on Windows: commands run at Low integrity. Windows
// then refuses to let them write anywhere that isn't labelled Low, and the
// only place we label Low is the project folder. Reading elsewhere still
// works (so Python, Node and compilers run normally); writing doesn't.

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

var (
	procDuplicateTokenEx    = advapi32.NewProc("DuplicateTokenEx")
	procSetTokenInformation = advapi32.NewProc("SetTokenInformation")
	procGetLengthSid        = advapi32.NewProc("GetLengthSid")

	lowTokenOnce sync.Once
	lowToken     syscall.Token
	lowTokenErr  error

	labelMu   sync.Mutex
	labelDone = map[string]bool{}
)

const (
	tokenIntegrityLevel = 25
	seGroupIntegrity    = 0x20
	maximumAllowed      = 0x02000000
	securityImpersonate = 2
	tokenPrimary        = 1
	lowLabelMarker      = ".low-integrity"
)

type sidAndAttributes struct {
	Sid        *syscall.SID
	Attributes uint32
}

type tokenMandatoryLabel struct {
	Label sidAndAttributes
}

func makeLowToken() (syscall.Token, error) {
	var cur syscall.Token
	proc, _ := syscall.GetCurrentProcess()
	if err := syscall.OpenProcessToken(proc, syscall.TOKEN_DUPLICATE|syscall.TOKEN_QUERY|syscall.TOKEN_ADJUST_DEFAULT|syscall.TOKEN_ASSIGN_PRIMARY, &cur); err != nil {
		return 0, err
	}
	defer cur.Close()
	var dup syscall.Token
	r, _, e := procDuplicateTokenEx.Call(uintptr(cur), maximumAllowed, 0, securityImpersonate, tokenPrimary, uintptr(unsafe.Pointer(&dup)))
	if r == 0 {
		return 0, e
	}
	sid, err := syscall.StringToSid("S-1-16-4096") // Low Mandatory Level
	if err != nil {
		dup.Close()
		return 0, err
	}
	tml := tokenMandatoryLabel{Label: sidAndAttributes{Sid: sid, Attributes: seGroupIntegrity}}
	sidLen, _, _ := procGetLengthSid.Call(uintptr(unsafe.Pointer(sid)))
	size := unsafe.Sizeof(tml) + sidLen
	r, _, e = procSetTokenInformation.Call(uintptr(dup), tokenIntegrityLevel, uintptr(unsafe.Pointer(&tml)), size)
	if r == 0 {
		dup.Close()
		return 0, e
	}
	return dup, nil
}

// labelLow marks the project folder (and everything in it) as writable by
// low-integrity programs. Done once per folder; a marker file remembers it.
func labelLow(root string) error {
	key := strings.ToLower(filepath.Clean(root))
	labelMu.Lock()
	defer labelMu.Unlock()
	if labelDone[key] {
		return nil
	}
	marker := filepath.Join(root, sandboxDir, lowLabelMarker)
	if !fileExists(marker) {
		out, err := hidden("icacls", root, "/setintegritylevel", "(OI)(CI)L", "/T", "/C", "/Q").CombinedOutput()
		if err != nil {
			return errors.New("icacls: " + strings.TrimSpace(string(out)))
		}
		_ = os.WriteFile(marker, []byte("This project folder is labelled so locked-down commands can write here.\r\n"), 0o644)
	}
	labelDone[key] = true
	return nil
}

// unlabelLow puts the project folder back to normal (when the user switches
// away from "locked").
func unlabelLow(root string) {
	marker := filepath.Join(root, sandboxDir, lowLabelMarker)
	if !fileExists(marker) {
		return
	}
	_ = hidden("icacls", root, "/setintegritylevel", "(OI)(CI)M", "/T", "/C", "/Q").Run()
	_ = os.Remove(marker)
	labelMu.Lock()
	delete(labelDone, strings.ToLower(filepath.Clean(root)))
	labelMu.Unlock()
}

func applyLowIntegrity(c *exec.Cmd, root string) error {
	if _, err := ensureSandbox(root); err != nil {
		return err
	}
	if err := labelLow(root); err != nil {
		return err
	}
	lowTokenOnce.Do(func() { lowToken, lowTokenErr = makeLowToken() })
	if lowTokenErr != nil {
		return lowTokenErr
	}
	if c.SysProcAttr == nil {
		c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	}
	c.SysProcAttr.Token = lowToken
	return nil
}

const lowIntegritySupported = true
