package main

import "testing"

func TestChatCatalog(t *testing.T) {
	seen := map[string]bool{}
	for _, list := range [][]CatalogModel{catalog, chatCatalog} {
		for _, m := range list {
			if !validModelName(m.Name) {
				t.Errorf("bad model name %q", m.Name)
			}
			if seen[m.Name] {
				t.Errorf("duplicate %q", m.Name)
			}
			seen[m.Name] = true
			if m.Kind == "" {
				t.Errorf("%s has no kind", m.Name)
			}
			if m.Kind == "coding" && !m.Has(tagTools) {
				t.Errorf("coding model %s must support tools", m.Name)
			}
		}
	}
	if c := catalogEntry("HUIHUI_AI/qwen3.8-abliterated:27b"); c == nil || c.Kind != "chat" {
		t.Errorf("chat entry lookup failed: %+v", c)
	}
	if r := recommendChat(16, 32); r.Has(tagUncensored) || r.Name == "" {
		t.Errorf("chat recommendation should be a standard model, got %q", r.Name)
	}
	if r := recommend(16, 32); r.Kind != "coding" {
		t.Errorf("coding recommendation got %q", r.Name)
	}
	if r := recommendChat(0, 4); r.Name == "" {
		t.Error("tiny computer should still get the smallest chat model")
	}
}
