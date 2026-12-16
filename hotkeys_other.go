//go:build !windows

package main

// System-wide hotkeys are Windows only.
func startHotkeys(mods string, keys []hotkeyDef, fire func(string)) error {
	if len(keys) == 0 {
		return nil
	}
	return errHotkeysUnsupported
}

func stopHotkeys() {}
