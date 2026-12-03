package main

import (
	"strings"
	"testing"
)

func TestThinkSplitter(t *testing.T) {
	chunks := []string{"  <thi", "nk>Let me", " look</th", "ink>\n\nHere is", " the answer"}
	var sp thinkSplitter
	var c, th strings.Builder
	for _, ch := range chunks {
		a, b := sp.Feed(ch)
		c.WriteString(a)
		th.WriteString(b)
	}
	a, b := sp.Flush()
	c.WriteString(a)
	th.WriteString(b)
	if th.String() != "Let me look" || c.String() != "Here is the answer" {
		t.Errorf("got thinking %q content %q", th.String(), c.String())
	}
	// Plain answers pass straight through.
	var sp2 thinkSplitter
	if a, b := sp2.Feed("Hello <think> not a tag"); a != "Hello <think> not a tag" || b != "" {
		t.Errorf("plain: %q %q", a, b)
	}
	// A reply that is just "<" at first.
	var sp3 thinkSplitter
	a1, _ := sp3.Feed("<")
	a2, _ := sp3.Feed("div>")
	if a1+a2 != "<div>" {
		t.Errorf("partial tag: %q", a1+a2)
	}
}

func TestTextToolCalls(t *testing.T) {
	got := textToolCalls(`{"name": "read_file", "arguments": {"path": "main.py"}}`, knownTool)
	if len(got) != 1 || got[0].Function.Name != "read_file" || got[0].Function.Arguments["path"] != "main.py" {
		t.Fatalf("plain json: %+v", got)
	}
	got = textToolCalls("<tool_call>\n{\"name\": \"list_files\", \"arguments\": {}}\n</tool_call>", knownTool)
	if len(got) != 1 || got[0].Function.Name != "list_files" {
		t.Fatalf("tagged: %+v", got)
	}
	got = textToolCalls("```json\n{\"name\":\"search\",\"arguments\":\"{\\\"pattern\\\":\\\"TODO\\\"}\"}\n```", knownTool)
	if len(got) != 1 || got[0].Function.Arguments["pattern"] != "TODO" {
		t.Fatalf("fenced with string args: %+v", got)
	}
	for _, no := range []string{"Here's how: {\"name\":\"read_file\"}", `{"name": "rm_everything", "arguments": {}}`, "Just text", `{"a": 1}`} {
		if got := textToolCalls(no, knownTool); got != nil {
			t.Errorf("%q should not be a tool call: %+v", no, got)
		}
	}
}

func TestCompactMsgs(t *testing.T) {
	big := strings.Repeat("x", 20000)
	msgs := []agentMsg{{Role: "system", Content: "rules"}}
	for i := 0; i < 10; i++ {
		msgs = append(msgs, agentMsg{Role: "assistant", Content: "ok"}, agentMsg{Role: "tool", Content: big})
	}
	out, n := compactMsgs(msgs, 16000)
	if n == 0 || approxTokens(out) >= approxTokens(msgs) {
		t.Fatalf("nothing trimmed")
	}
	if out[0].Content != "rules" || out[len(out)-1].Content != big {
		t.Error("system prompt or latest result was changed")
	}
	if msgs[2].Content != big {
		t.Error("original slice was modified")
	}
}
