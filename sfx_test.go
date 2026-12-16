package main

import (
	"strings"
	"testing"
)

func TestSfxName(t *testing.T) {
	cases := map[string]string{
		"orc_grunt_01":     "orc_grunt_01",
		"orc_grunt_01.wav": "orc_grunt_01",
		"../../evil":       "evil",
		`a\b/c:d`:          "a b c d",
		"":                 "sound",
		"  ...  ":          "sound",
	}
	for in, want := range cases {
		if got := sfxName(in, "sound"); got != want {
			t.Errorf("sfxName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestGameSoundRules(t *testing.T) {
	r := ChatOptions{GameSounds: true}.rules(false, gameSoundTags)
	for _, w := range []string{"[grunt]", "[battle cry]", "[laugh]", "[grunt] or [effort]"} {
		if !strings.Contains(r, w) {
			t.Errorf("rules miss %q", w)
		}
	}
	if r := (ChatOptions{GameSounds: true, NoSounds: true}).rules(false, gameSoundTags); strings.Contains(r, "[grunt]") {
		t.Error("sounds off should win")
	}
}
