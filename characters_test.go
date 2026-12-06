package main

import (
	"strings"
	"testing"
)

func TestCharacterPrompt(t *testing.T) {
	c := &Character{Name: "Captain Jack", Instructions: "Always say arr.", StayInRole: true}
	p := c.systemPrompt()
	for _, want := range []string{"You are Captain Jack.", "Always say arr.", "Stay in character"} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt is missing %q:\n%s", want, p)
		}
	}
	if strings.Contains((&Character{Name: "X"}).systemPrompt(), "Stay in character") {
		t.Error("stay-in-character line added when not asked for")
	}
}

func TestCharacterStore(t *testing.T) {
	a := &App{dataDir: t.TempDir()}
	if n := len(a.loadCharacters()); n != len(starterCharacters()) {
		t.Fatalf("first load should write the starter characters, got %d", n)
	}
	c, err := a.saveCharacter(Character{Name: "  Pirate  ", Instructions: "Talk like a pirate."})
	if err != nil || c.ID == "" || c.Name != "Pirate" || c.Emoji == "" {
		t.Fatalf("save: %+v %v", c, err)
	}
	if got := a.character(c.ID); got == nil || got.Instructions != "Talk like a pirate." {
		t.Fatalf("lookup failed: %+v", got)
	}
	if _, err := a.saveCharacter(Character{Name: "   "}); err == nil {
		t.Error("a character without a name should be refused")
	}
	if err := a.deleteCharacter(c.ID); err != nil || a.character(c.ID) != nil {
		t.Error("delete failed")
	}
}

func TestSearchAndExport(t *testing.T) {
	a := &App{dataDir: t.TempDir()}
	c := &Chat{Title: "Cats", Messages: []ChatMessage{{Role: "user", Content: "Tell me about tabby cats"}, {Role: "assistant", Content: "Tabby is a coat pattern."}}}
	if err := a.saveChat(c); err != nil {
		t.Fatal(err)
	}
	if hits := a.searchChats("tabby pattern"); len(hits) != 1 || hits[0].Snippet == "" {
		t.Fatalf("search: %+v", hits)
	}
	if hits := a.searchChats("dogs"); len(hits) != 0 {
		t.Fatalf("search should find nothing: %+v", hits)
	}
	md := a.chatMarkdown(c)
	if !strings.Contains(md, "# Cats") || !strings.Contains(md, "**You**") || !strings.Contains(md, "coat pattern") {
		t.Errorf("markdown export looks wrong:\n%s", md)
	}
	if r, err := a.renameChat(c.ID, "  Tabby   cats "); err != nil || r.Title != "Tabby cats" {
		t.Errorf("rename: %+v %v", r, err)
	}
}

func TestScene(t *testing.T) {
	a := &App{dataDir: t.TempDir()}
	jack, _ := a.saveCharacter(Character{Name: "Jack", Instructions: "Talks like a pirate."})
	p := a.scenePrompt([]string{"", jack.ID})
	for _, want := range []string{"[Jack]", "[Assistant]", "Talks like a pirate.", "square brackets", "Never write lines for the user"} {
		if !strings.Contains(p, want) {
			t.Errorf("scene prompt is missing %q", want)
		}
	}
	h := a.sceneHistory([]ChatMessage{
		{Role: "assistant", Char: jack.ID, Content: "Ahoy!", Greeting: true},
		{Role: "user", Content: "Hi both"},
		{Role: "assistant", Scene: true, Content: "[Assistant] Hello!\n[Jack] Arr."},
	})
	if len(h) != 3 || h[0]["content"] != "[Jack] Ahoy!" || h[1]["role"] != "user" || h[2]["content"] != "[Assistant] Hello!\n[Jack] Arr." {
		t.Fatalf("scene history is wrong: %+v", h)
	}
}
