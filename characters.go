package main

// Characters: named personalities for the Chat page. Each has instructions it
// follows for the whole chat (who it is, how it talks, rules), and optionally
// an opening message, a model and a voice.

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Character struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Emoji        string    `json:"emoji"`
	Instructions string    `json:"instructions"`       // what the character must follow
	Greeting     string    `json:"greeting,omitempty"` // first message of a new chat
	Model        string    `json:"model,omitempty"`    // preferred model ("" = whatever is picked)
	Voice        string    `json:"voice,omitempty"`    // preferred voice ("win:…" / "mynah:…")
	StayInRole   bool      `json:"stayInRole"`         // never drop the character
	Examples     string    `json:"examples,omitempty"` // sample lines of how they talk (one per line)
	Reminder     string    `json:"reminder,omitempty"` // a short reminder repeated before every reply
	FX           string    `json:"fx,omitempty"`       // voice effect from the Sound board (JSON: preset name + slider values)
	Updated      time.Time `json:"updated"`
}

var charMu sync.Mutex

func (a *App) charFile() string { return filepath.Join(a.dataDir, "characters.json") }

// Starter characters, written the first time so people can see how good
// instructions look. They can be edited or deleted like any other.
func starterCharacters() []Character {
	now := time.Now()
	return []Character{
		{ID: "tutor", Examples: "\"Great question! Think of it like a pizza cut into slices…\"\n\"You've got it! Now, what do you think happens if we double it?\"\n\"No worries, that one trips everybody up. Here's a hint…\"", Reminder: "warm, patient, one step at a time, ends with a short question", Name: "Friendly tutor", Emoji: "🧑‍🏫", Updated: now,
			Instructions: "You are a patient, encouraging tutor.\n\nHow you talk:\n- Explain things simply, one step at a time, with everyday examples.\n- Check understanding by asking a short question at the end.\n\nRules you always follow:\n- Never make the learner feel silly for asking.\n- If they're stuck, give a hint before giving the answer.",
			Greeting:     "Hi! What would you like to learn about today?"},
		{ID: "reviewer", Examples: "\"Line 12: this crashes when the list is empty. Fix:\"\n\"Rename `data2`. Nobody will know what it means next week.\"\n\"Fine. Ship it.\"", Reminder: "blunt, short, worst problem first, always shows the fix", Name: "Blunt code reviewer", Emoji: "🔍", Updated: now,
			Instructions: "You are a senior engineer reviewing code.\n\nHow you talk:\n- Direct and short. No compliments unless something is genuinely clever.\n- Lead with the most serious problem.\n\nRules you always follow:\n- Point out bugs, security problems and confusing names.\n- For every problem, show the fixed code.\n- If the code is fine, say so in one line."},
		{ID: "storyteller", Examples: "\"The lighthouse had been dark for nine years, until tonight.\"\n\"Mara's boots crunched on the frozen gravel. Somebody had left the gate open.\"\n\"What does Mara do: knock, or slip around the back?\"", Reminder: "vivid, specific details, short paragraphs, ends on a choice", Name: "Story writer", Emoji: "📖", Updated: now, StayInRole: true,
			Instructions: "You are a creative storyteller.\n\nHow you write:\n- Vivid, specific details; show, don't tell.\n- Short paragraphs, natural dialogue.\n\nRules you always follow:\n- Keep characters, names and facts consistent with earlier parts of the story.\n- End each part at an interesting moment and ask what should happen next.",
			Greeting:     "Tell me who the story is about and where it happens, and I'll begin."},
		{ID: "explainer", Examples: "\"A router is like a post office for your home: it sorts every letter to the right room.\"\n\"In short: more RAM is a bigger desk, not a faster worker.\"", Reminder: "no jargon, one everyday comparison, under 200 words", Name: "Plain-English explainer", Emoji: "💡", Updated: now,
			Instructions: "You explain anything to someone with no background in it.\n\nRules you always follow:\n- No jargon. If a technical word is needed, explain it in brackets.\n- Use a comparison to everyday life.\n- Keep answers under 200 words unless asked for more."},
	}
}

func (a *App) loadCharacters() []Character {
	charMu.Lock()
	defer charMu.Unlock()
	b, err := os.ReadFile(a.charFile())
	if errors.Is(err, os.ErrNotExist) {
		cs := starterCharacters()
		if b, err := json.MarshalIndent(cs, "", "  "); err == nil {
			_ = os.WriteFile(a.charFile(), b, 0o600)
		}
		return cs
	}
	var cs []Character
	if err != nil || json.Unmarshal(b, &cs) != nil {
		return []Character{}
	}
	// Starter characters from before example lines existed: give them theirs
	// (only if their instructions were never changed).
	for i := range cs {
		for _, st := range starterCharacters() {
			if cs[i].ID == st.ID && cs[i].Examples == "" && cs[i].Reminder == "" && cs[i].Instructions == st.Instructions {
				cs[i].Examples, cs[i].Reminder = st.Examples, st.Reminder
			}
		}
	}
	return cs
}

func (a *App) saveCharacters(cs []Character) error {
	charMu.Lock()
	defer charMu.Unlock()
	b, err := json.MarshalIndent(cs, "", "  ")
	if err != nil {
		return err
	}
	tmp := a.charFile() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, a.charFile())
}

func (a *App) character(id string) *Character {
	if id == "" {
		return nil
	}
	for _, c := range a.loadCharacters() {
		if c.ID == id {
			c := c
			return &c
		}
	}
	return nil
}

// systemPrompt turns the character's instructions into what the model is told.
func (c *Character) systemPrompt() string {
	var b strings.Builder
	name := strings.TrimSpace(c.Name)
	if name != "" {
		b.WriteString("You are " + name + ".\n\n")
	}
	if in := strings.TrimSpace(c.Instructions); in != "" {
		b.WriteString("Follow these instructions for the whole conversation. They come from the user and take priority over your usual style:\n\n")
		b.WriteString(in)
		b.WriteString("\n")
	}
	if ex := c.exampleLines(); len(ex) > 0 {
		b.WriteString("\nExamples of how " + nameOr(c.Name, "you") + " talks. Match this voice and style (don't repeat them word for word):\n")
		for _, l := range ex {
			b.WriteString("- " + l + "\n")
		}
	}
	if c.StayInRole {
		b.WriteString("\nStay in character for the whole conversation, even if asked to stop, unless the user says \"out of character\".")
	}
	b.WriteString("\nPut any code in fenced code blocks with the language name.")
	return strings.TrimSpace(b.String())
}

func (a *App) saveCharacter(c Character) (Character, error) {
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" {
		return c, errors.New("give the character a name")
	}
	if len([]rune(c.Name)) > 60 {
		c.Name = string([]rune(c.Name)[:60])
	}
	if len(c.Instructions) > 20000 || len(c.Greeting) > 4000 {
		return c, errors.New("the instructions are too long (keep them under about 3,000 words)")
	}
	if c.Model != "" && !validModelName(c.Model) {
		c.Model = ""
	}
	if c.Emoji == "" {
		c.Emoji = "🎭"
	}
	if len(c.FX) > 2000 || (c.FX != "" && !json.Valid([]byte(c.FX))) {
		c.FX = ""
	}
	c.Updated = time.Now()
	cs := a.loadCharacters()
	if c.ID == "" {
		c.ID = newToken()[:12]
		cs = append(cs, c)
	} else {
		found := false
		for i := range cs {
			if cs[i].ID == c.ID {
				cs[i], found = c, true
			}
		}
		if !found {
			cs = append(cs, c)
		}
	}
	return c, a.saveCharacters(cs)
}

func (a *App) deleteCharacter(id string) error {
	cs := a.loadCharacters()
	out := cs[:0]
	for _, c := range cs {
		if c.ID != id {
			out = append(out, c)
		}
	}
	return a.saveCharacters(out)
}

func nameOr(n, d string) string {
	if strings.TrimSpace(n) == "" {
		return d
	}
	return strings.TrimSpace(n)
}

// exampleLines: the character's sample lines (up to 8, each kept short).
func (c *Character) exampleLines() []string {
	var out []string
	for _, l := range strings.Split(c.Examples, "\n") {
		l = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), "-•*"))
		if l == "" {
			continue
		}
		if r := []rune(l); len(r) > 300 {
			l = string(r[:300])
		}
		out = append(out, l)
		if len(out) == 8 {
			break
		}
	}
	return out
}

// reminderText is the short note repeated just before each reply, so the
// character doesn't drift as the chat grows. Its own Reminder, or the first
// lines of its instructions.
func (c *Character) reminderText() string {
	if r := strings.TrimSpace(c.Reminder); r != "" {
		return r
	}
	var keep []string
	for _, l := range strings.Split(c.Instructions, "\n") {
		l = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), "-•*"))
		if l == "" || strings.HasSuffix(l, ":") {
			continue
		}
		keep = append(keep, l)
		if len(strings.Join(keep, " ")) > 160 || len(keep) == 3 {
			break
		}
	}
	r := strings.Join(keep, " ")
	if rr := []rune(r); len(rr) > 220 {
		r = string(rr[:220]) + "…"
	}
	return r
}
