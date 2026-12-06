package main

// Chat search, rename and export.

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type ChatHit struct {
	ID      string    `json:"id"`
	Title   string    `json:"title"`
	Updated time.Time `json:"updated"`
	Snippet string    `json:"snippet"`
	Count   int       `json:"count"`
}

// searchChats finds chats whose title or messages contain every word of q.
func (a *App) searchChats(q string) []ChatHit {
	words := strings.Fields(strings.ToLower(q))
	out := []ChatHit{}
	if len(words) == 0 {
		return out
	}
	for _, meta := range a.listChats() {
		c, err := a.getChat(meta.ID)
		if err != nil {
			continue
		}
		var all strings.Builder
		all.WriteString(strings.ToLower(c.Title) + "\n")
		for _, m := range c.Messages {
			all.WriteString(strings.ToLower(m.Content) + "\n")
		}
		text := all.String()
		ok, count := true, 0
		for _, w := range words {
			n := strings.Count(text, w)
			if n == 0 {
				ok = false
				break
			}
			count += n
		}
		if !ok {
			continue
		}
		out = append(out, ChatHit{ID: c.ID, Title: c.Title, Updated: c.Updated, Snippet: snippetFor(c, words[0]), Count: count})
		if len(out) >= 100 {
			break
		}
	}
	return out
}

func snippetFor(c *Chat, word string) string {
	for _, m := range c.Messages {
		low := strings.ToLower(m.Content)
		i := strings.Index(low, word)
		if i < 0 {
			continue
		}
		r := []rune(m.Content)
		// work in runes around the byte index
		ri := len([]rune(m.Content[:i]))
		start, end := ri-50, ri+90
		if start < 0 {
			start = 0
		}
		if end > len(r) {
			end = len(r)
		}
		s := strings.Join(strings.Fields(string(r[start:end])), " ")
		if start > 0 {
			s = "…" + s
		}
		if end < len(r) {
			s += "…"
		}
		return s
	}
	return ""
}

func (a *App) renameChat(id, title string) (*Chat, error) {
	title = strings.Join(strings.Fields(title), " ")
	if title == "" {
		return nil, errors.New("the name can't be empty")
	}
	if r := []rune(title); len(r) > 80 {
		title = string(r[:80])
	}
	c, err := a.getChat(id)
	if err != nil {
		return nil, err
	}
	c.Title = title
	if err := a.saveChat(c); err != nil {
		return nil, err
	}
	c.Messages = nil
	return c, nil
}

func chatExportDir() string {
	home, _ := os.UserHomeDir()
	docs := filepath.Join(home, "Documents")
	if _, err := os.Stat(docs); err != nil {
		docs = home
	}
	return filepath.Join(docs, "AI Chat Exports")
}

var sceneTagRe = regexp.MustCompile(`(?m)^\s*\[([^\]\n]{1,60})\]\s*:?\s*`)

var fileListRe = regexp.MustCompile("^(File: [^\\n]*\\n```[\\s\\S]*?```\\n\\n)+")

// chatMarkdown writes the chat as a readable Markdown document.
func (a *App) chatMarkdown(c *Chat) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", c.Title)
	meta := []string{c.Updated.Format("2 January 2006, 3:04 PM")}
	if c.Model != "" {
		meta = append(meta, "Model: "+c.Model)
	}
	if ch := a.character(c.Char); ch != nil {
		meta = append(meta, "Character: "+ch.Name)
	}
	b.WriteString("_" + strings.Join(meta, " · ") + "_\n\n---\n\n")
	for _, m := range c.Messages {
		switch m.Role {
		case "user":
			content := m.Content
			if len(m.Files) > 0 {
				content = fileListRe.ReplaceAllString(content, "")
				b.WriteString("**You** (attached: " + strings.Join(m.Files, ", ") + ")\n\n")
			} else {
				b.WriteString("**You**\n\n")
			}
			if len(m.Images) > 0 {
				fmt.Fprintf(&b, "_(%d picture%s)_\n\n", len(m.Images), map[bool]string{true: "s", false: ""}[len(m.Images) > 1])
			}
			b.WriteString(strings.TrimSpace(content) + "\n\n")
		case "assistant":
			name := "Assistant"
			if ch := a.character(c.Char); ch != nil {
				name = ch.Name
			}
			if len(c.Cast) > 0 {
				name = a.speakerName(m.Char)
			}
			if m.Scene {
				// "[Name] line" -> "**Name:** line"
				b.WriteString(sceneTagRe.ReplaceAllStringFunc(strings.TrimSpace(m.Content), func(tag string) string {
					inner := sceneTagRe.FindStringSubmatch(tag)[1]
					name, mood, _ := strings.Cut(inner, ",")
					if mood = strings.TrimSpace(mood); mood != "" {
						return "**" + strings.TrimSpace(name) + "** _(" + mood + ")_: "
					}
					return "**" + strings.TrimSpace(name) + ":** "
				}) + "\n\n")
				break
			}
			b.WriteString("**" + name + "**\n\n" + strings.TrimSpace(m.Content) + "\n\n")
		}
		b.WriteString("---\n\n")
	}
	return b.String()
}

func (a *App) exportChat(id string) (string, error) {
	c, err := a.getChat(id)
	if err != nil {
		return "", err
	}
	dir := chatExportDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := uniquePath(dir, safeFileName(c.Title), ".md")
	return path, os.WriteFile(path, []byte(a.chatMarkdown(c)), 0o644)
}
