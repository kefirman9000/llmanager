//go:build windows

package main

import (
	"runtime"
	"syscall"
	"unsafe"
)

var (
	procRegisterHotKey     = user32.NewProc("RegisterHotKey")
	procUnregisterHotKey   = user32.NewProc("UnregisterHotKey")
	procPostThreadMessageW = user32.NewProc("PostThreadMessageW")
	procGetCurrentThreadId = kernel32.NewProc("GetCurrentThreadId")
	hotkeyThread           uint32
	hotkeyStop             = make(chan struct{}, 1)
)

const (
	modAlt      = 0x1
	modCtrl     = 0x2
	modShift    = 0x4
	modNoRepeat = 0x4000
	wmHotkey    = 0x0312
	wmQuit      = 0x0012
)

// startHotkeys registers system-wide hotkeys (they work in any app) and calls fire(name)
// when one is pressed. Calling it again replaces the old ones; with no keys it just stops.
func startHotkeys(mods string, keys []hotkeyDef, fire func(string)) error {
	stopHotkeys()
	if len(keys) == 0 {
		return nil
	}
	m := uintptr(modCtrl | modAlt | modNoRepeat)
	if mods == "ctrl+shift" {
		m = modCtrl | modShift | modNoRepeat
	}
	ready := make(chan error, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		tid, _, _ := procGetCurrentThreadId.Call()
		hotkeyThread = uint32(tid)
		ok := 0
		for i, k := range keys {
			if r, _, _ := procRegisterHotKey.Call(0, uintptr(i+1), m, uintptr(k.vk)); r != 0 {
				ok++
			}
		}
		if ok == 0 {
			ready <- errHotkeysTaken
			return
		}
		ready <- nil
		var msg [48]byte
		for {
			r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg[0])), 0, 0, 0)
			if r == 0 || int32(r) == -1 {
				break
			}
			// MSG: hwnd (ptr), message (uint32), wParam (ptr)
			off := unsafe.Sizeof(uintptr(0))
			message := *(*uint32)(unsafe.Pointer(&msg[off]))
			if message == wmHotkey {
				id := *(*uintptr)(unsafe.Pointer(&msg[2*off]))
				if int(id) >= 1 && int(id) <= len(keys) {
					fire(keys[id-1].name)
				}
			}
		}
		for i := range keys {
			procUnregisterHotKey.Call(0, uintptr(i+1))
		}
		hotkeyThread = 0
		select {
		case hotkeyStop <- struct{}{}:
		default:
		}
	}()
	return <-ready
}

func stopHotkeys() {
	if hotkeyThread == 0 {
		return
	}
	procPostThreadMessageW.Call(uintptr(hotkeyThread), wmQuit, 0, 0)
	<-hotkeyStop
}

var _ = syscall.Errno(0)
