package main

import "testing"

func TestOllamaBaseURL(t *testing.T) {
	for in, want := range map[string]string{
		"": "http://127.0.0.1:11434", "0.0.0.0": "http://127.0.0.1:11434", "0.0.0.0:11434": "http://127.0.0.1:11434",
		"http://0.0.0.0:11434": "http://127.0.0.1:11434", ":11500": "http://127.0.0.1:11500", "localhost": "http://127.0.0.1:11434",
		"192.168.1.5:11434": "http://192.168.1.5:11434", "http://myhost/": "http://myhost:11434",
	} {
		if got := ollamaBaseURL(in); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}
