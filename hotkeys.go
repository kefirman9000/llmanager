package main

// Global hotkeys for the Sound board: pads and the live mic from any app (a game,
// Discord…). The page turns them on; presses wait here until the page picks them up.

import (
	"errors"
	"net/http"
	"strconv"
	"sync"
	"time"
)

type hotkeyDef struct {
	name string
	vk   int
}

var (
	errHotkeysTaken       = errors.New("another app is already using those hotkeys: try the other key combination")
	errHotkeysUnsupported = errors.New("hotkeys that work in other apps are Windows only")
)

// The keys: 1–9 and 0 play pads 1–10; M mutes the live mic; H hold music; S starts or
// stops auto-play; R a random pad; L goes live (or stops).
func hotkeyList() []hotkeyDef {
	var ks []hotkeyDef
	for i, c := range "1234567890" {
		ks = append(ks, hotkeyDef{name: "pad" + strconv.Itoa(i+1), vk: int(c)})
	}
	for _, k := range []struct {
		n string
		c rune
	}{{"mute", 'M'}, {"hold", 'H'}, {"auto", 'S'}, {"random", 'R'}, {"live", 'L'}} {
		ks = append(ks, hotkeyDef{name: k.n, vk: int(k.c)})
	}
	return ks
}

var hk struct {
	sync.Mutex
	seq    int
	events []hkEvent
	wake   chan struct{}
	on     bool
	mods   string
}

type hkEvent struct {
	Seq  int    `json:"seq"`
	Name string `json:"name"`
}

func hotkeyFire(name string) {
	hk.Lock()
	hk.seq++
	hk.events = append(hk.events, hkEvent{hk.seq, name})
	if len(hk.events) > 50 {
		hk.events = hk.events[len(hk.events)-50:]
	}
	if hk.wake != nil {
		close(hk.wake)
		hk.wake = nil
	}
	hk.Unlock()
}

// setHotkeys turns the global hotkeys on or off ("ctrl+alt" or "ctrl+shift").
func setHotkeys(on bool, mods string) (map[string]any, error) {
	if mods != "ctrl+shift" {
		mods = "ctrl+alt"
	}
	var err error
	if on {
		err = startHotkeys(mods, hotkeyList(), hotkeyFire)
	} else {
		stopHotkeys()
	}
	hk.Lock()
	hk.on, hk.mods = on && err == nil, mods
	seq := hk.seq
	hk.Unlock()
	return map[string]any{"on": on && err == nil, "mods": mods, "seq": seq}, err
}

// handleHotkeyWait: GET ?since=N waits (up to 25 s) for hotkey presses after N.
func (a *App) handleHotkeyWait(w http.ResponseWriter, r *http.Request) {
	since, _ := strconv.Atoi(r.URL.Query().Get("since"))
	deadline := time.After(25 * time.Second)
	for {
		hk.Lock()
		var out []hkEvent
		for _, e := range hk.events {
			if e.Seq > since {
				out = append(out, e)
			}
		}
		seq := hk.seq
		if len(out) > 0 || since > seq {
			hk.Unlock()
			writeJSON(w, map[string]any{"seq": seq, "events": out})
			return
		}
		if hk.wake == nil {
			hk.wake = make(chan struct{})
		}
		wake := hk.wake
		hk.Unlock()
		select {
		case <-wake:
		case <-deadline:
			writeJSON(w, map[string]any{"seq": seq, "events": []hkEvent{}})
			return
		case <-r.Context().Done():
			return
		}
	}
}
