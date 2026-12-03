package main

// Helpers that make the assistant's reasoning visible and keep long
// sessions working: model capability lookup, a splitter for models that
// write their reasoning inline as <think>…</think>, recovery of tool calls
// that a model typed out as JSON instead of calling, and trimming of old
// tool output so the conversation fits in the model's working memory.

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"
)

// ---------- capabilities ----------

var (
	capsMu    sync.Mutex
	capsCache = map[string][]string{}
)

// modelCaps returns what a model can do ("completion", "tools", "thinking",
// "vision" ...), as reported by Ollama. Cached per model.
func (a *App) modelCaps(model string) []string {
	capsMu.Lock()
	if c, ok := capsCache[model]; ok {
		capsMu.Unlock()
		return c
	}
	capsMu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	b, _ := json.Marshal(map[string]string{"model": model})
	req, _ := newJSONRequest(ctx, a.ollama.base+"/api/show", b)
	resp, err := a.ollama.hc.Do(req)
	if err != nil {
		return nil // engine not reachable: don't cache
	}
	defer resp.Body.Close()
	var r struct {
		Capabilities []string `json:"capabilities"`
	}
	if resp.StatusCode == 200 {
		_ = json.NewDecoder(resp.Body).Decode(&r)
	}
	if r.Capabilities == nil {
		r.Capabilities = []string{}
	}
	capsMu.Lock()
	capsCache[model] = r.Capabilities
	capsMu.Unlock()
	return r.Capabilities
}

func (a *App) modelCan(model, what string) bool {
	for _, c := range a.modelCaps(model) {
		if c == what {
			return true
		}
	}
	return false
}

func forgetModelCaps() {
	capsMu.Lock()
	capsCache = map[string][]string{}
	capsMu.Unlock()
}

// ---------- inline <think> tags ----------

// thinkSplitter separates reasoning a model writes inline (<think>…</think>)
// from the answer, as the text streams in. Tags can arrive split across
// chunks, so a little text is held back until it's clear.
type thinkSplitter struct {
	state   int // 0 = not sure yet, 1 = inside <think>, 2 = answer
	pending string
}

const (
	openTag  = "<think>"
	closeTag = "</think>"
)

func (t *thinkSplitter) Feed(s string) (content, thinking string) {
	t.pending += s
	for {
		switch t.state {
		case 0:
			trim := strings.TrimLeft(t.pending, " \t\r\n")
			if strings.HasPrefix(trim, openTag) {
				t.pending = trim[len(openTag):]
				t.state = 1
				continue
			}
			if len(trim) < len(openTag) && strings.HasPrefix(openTag, trim) {
				return content, thinking // could still become <think>
			}
			t.state = 2
			continue
		case 1:
			if i := strings.Index(t.pending, closeTag); i >= 0 {
				thinking += t.pending[:i]
				t.pending = strings.TrimLeft(t.pending[i+len(closeTag):], " \t\r\n")
				t.state = 2
				continue
			}
			keep := partialSuffix(t.pending, closeTag)
			thinking += t.pending[:len(t.pending)-keep]
			t.pending = t.pending[len(t.pending)-keep:]
			return content, thinking
		default:
			content += t.pending
			t.pending = ""
			return content, thinking
		}
	}
}

// Flush returns whatever is still held back at the end of the stream.
func (t *thinkSplitter) Flush() (content, thinking string) {
	p := t.pending
	t.pending = ""
	if t.state == 1 {
		return "", p
	}
	return p, ""
}

// partialSuffix returns how many bytes at the end of s could be the start of tag.
func partialSuffix(s, tag string) int {
	for n := min(len(tag)-1, len(s)); n > 0; n-- {
		if strings.HasSuffix(s, tag[:n]) {
			return n
		}
	}
	return 0
}

// ---------- tool calls typed as text ----------

var (
	toolTagRe   = regexp.MustCompile(`(?s)<tool_call>\s*(.*?)\s*(?:</tool_call>|$)`)
	fenceJSONRe = regexp.MustCompile("(?s)^```(?:json|tool_call)?\\s*(.*?)\\s*```$")
)

// textToolCalls recovers tool calls that a model wrote into its reply as
// JSON (common with smaller local models) instead of using the tool API.
// It only accepts replies that are nothing but tool calls for known tools.
func textToolCalls(content string, known func(string) bool) []agentToolCall {
	c := strings.TrimSpace(content)
	if c == "" {
		return nil
	}
	var blobs []string
	if ms := toolTagRe.FindAllStringSubmatch(c, -1); ms != nil {
		rest := strings.TrimSpace(toolTagRe.ReplaceAllString(c, ""))
		if rest != "" {
			return nil
		}
		for _, m := range ms {
			blobs = append(blobs, m[1])
		}
	} else {
		if m := fenceJSONRe.FindStringSubmatch(c); m != nil {
			c = m[1]
		}
		if !strings.HasPrefix(c, "{") && !strings.HasPrefix(c, "[") {
			return nil
		}
		blobs = []string{c}
	}
	var out []agentToolCall
	for _, b := range blobs {
		var raw any
		if json.Unmarshal([]byte(b), &raw) != nil {
			return nil
		}
		list, ok := raw.([]any)
		if !ok {
			list = []any{raw}
		}
		for _, x := range list {
			m, ok := x.(map[string]any)
			if !ok {
				return nil
			}
			if f, ok := m["function"].(map[string]any); ok {
				m = f
			}
			name, _ := m["name"].(string)
			if !known(name) {
				return nil
			}
			var args map[string]any
			switch v := m["arguments"].(type) {
			case map[string]any:
				args = v
			case string:
				if json.Unmarshal([]byte(v), &args) != nil {
					return nil
				}
			case nil:
				args, _ = m["parameters"].(map[string]any)
			}
			var tc agentToolCall
			tc.Function.Name, tc.Function.Arguments = name, args
			out = append(out, tc)
		}
	}
	return out
}

func knownTool(name string) bool {
	for _, t := range agentTools {
		if t["function"].(map[string]any)["name"] == name {
			return true
		}
	}
	return false
}

// ---------- keeping the conversation within the model's memory ----------

// approxTokens is a rough token count (about 3.5 characters per token for code).
func approxTokens(msgs []agentMsg) int {
	n := 0
	for _, m := range msgs {
		n += len(m.Content)
		for _, tc := range m.ToolCalls {
			b, _ := json.Marshal(tc.Function.Arguments)
			n += len(b)
		}
	}
	return n * 2 / 7
}

// compactMsgs shortens old tool results (file listings, file contents,
// command output) when the conversation gets close to the model's working
// memory. Otherwise Ollama silently drops the start of the conversation,
// including the instructions, and the assistant gets confused. The most
// recent results are kept whole.
func compactMsgs(msgs []agentMsg, ctxTokens int) (out []agentMsg, trimmed int) {
	if ctxTokens <= 0 {
		ctxTokens = 8192
	}
	budget := ctxTokens * 70 / 100
	if approxTokens(msgs) <= budget {
		return msgs, 0
	}
	out = append([]agentMsg{}, msgs...)
	// Keep the last 6 messages untouched; shrink older tool output first,
	// oldest first, then older long assistant replies.
	limit := len(out) - 6
	for pass := 0; pass < 2 && approxTokens(out) > budget; pass++ {
		for i := 1; i < limit && approxTokens(out) > budget; i++ {
			m := &out[i]
			if (pass == 0 && m.Role == "tool" && len(m.Content) > 400) || (pass == 1 && m.Role == "assistant" && len(m.Content) > 1200) {
				head := m.Content
				if len(head) > 300 {
					head = head[:300]
				}
				m.Content = head + fmt.Sprintf("\n…(%d more characters removed to save memory; read the file or run the command again if you need it)", len(m.Content)-len(head))
				trimmed++
			}
		}
	}
	return out, trimmed
}

// ---------- spotting a stuck assistant ----------

func toolKey(tc agentToolCall) string {
	b, _ := json.Marshal(tc.Function.Arguments)
	return tc.Function.Name + string(b)
}
