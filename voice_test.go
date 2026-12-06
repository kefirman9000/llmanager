package main

import (
	"bytes"
	"testing"
)

func TestWAVRoundTrip(t *testing.T) {
	pcm := []byte{1, 0, 2, 0, 3, 0, 4, 0}
	w := wavFile(pcm, 24000, 1, 16)
	got, rate, ch, bits, err := pcmFromWAV(w)
	if err != nil || rate != 24000 || ch != 1 || bits != 16 || !bytes.Equal(got, pcm) {
		t.Fatalf("round trip failed: %v %d %d %d %v", err, rate, ch, bits, got)
	}
	if _, _, _, _, err := pcmFromWAV([]byte("nope")); err == nil {
		t.Error("expected an error for non-WAV data")
	}
}

func TestSafeFileName(t *testing.T) {
	for in, want := range map[string]string{
		`What is a "REST" API?`: "What is a REST API",
		"   ":                   "Chat reply",
		"a/b\\c:d":              "a b c d",
	} {
		if got := safeFileName(in); got != want {
			t.Errorf("safeFileName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestVersionLess(t *testing.T) {
	if !versionLess("1.2.0", "1.3.0") || versionLess("1.10.0", "1.9.0") || versionLess("1.3.0", "1.3.0") {
		t.Error("versionLess is wrong")
	}
}
