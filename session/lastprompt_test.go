package session

import (
	"strings"
	"testing"
)

func TestLastUnsentIn(t *testing.T) {
	u := func(s string) string { return `{"type":"user","message":{"content":"` + s + `"}}` }
	list := `{"type":"user","message":{"content":[{"type":"tool_result"}]}}`
	reply := `{"type":"assistant","message":{"content":[{"type":"text","text":"ok"}]}}`
	apiErr := `{"type":"assistant","isApiErrorMessage":true,"message":{"content":[{"type":"text","text":"API Error"}]}}`
	cmd := u(`<command-name>/login</command-name>`)
	cases := []struct {
		name  string
		lines []string
		want  string
		ok    bool
	}{
		{"failed send", []string{u("old"), reply, u("fix it\\nplease"), apiErr}, "fix it\nplease", true},
		{"answered", []string{u("fix it"), reply}, "", false},
		{"answer to a question failed", []string{u("fix it"), reply, list, apiErr}, "", false},
		{"slash command after is not a message", []string{u("fix it"), apiErr, cmd}, "fix it", true},
		{"text with a pasted image", []string{u("old"), reply, `{"type":"user","message":{"content":[{"type":"text","text":"[Image #3] see it just stuck"},{"type":"image"}]}}`, apiErr}, "see it just stuck", true},
		{"image only falls back", []string{u("old"), reply, `{"type":"user","message":{"content":[{"type":"text","text":"[Image #3]"},{"type":"image"}]}}`, apiErr}, "", false},
		{"meta skipped", []string{u("fix it"), apiErr, `{"type":"user","isMeta":true,"message":{"content":"caveat"}}`}, "fix it", true},
	}
	for _, c := range cases {
		got, ok := lastUnsentIn(strings.NewReader(strings.Join(c.lines, "\n")))
		if got != c.want || ok != c.ok {
			t.Errorf("%s: got %q %v, want %q %v", c.name, got, ok, c.want, c.ok)
		}
	}
}

func TestTurnFinishedIn(t *testing.T) {
	const (
		tool    = `{"type":"assistant","message":{"stop_reason":"tool_use","content":[]}}` + "\n"
		result  = `{"type":"user","message":{"content":[{"type":"tool_result","content":"ok"}]}}` + "\n"
		done    = `{"type":"assistant","message":{"stop_reason":"end_turn","content":[]}}` + "\n"
		command = `{"type":"user","message":{"content":"<command-name>/remote-control</command-name>"}}` + "\n"
		task    = `{"type":"user","message":{"content":"<task-notification>done</task-notification>"}}` + "\n"
		refused = `{"type":"assistant","isApiErrorMessage":true,"message":{"stop_reason":"stop_sequence","content":[]}}` + "\n"
	)
	for _, c := range []struct {
		name, in string
		want     bool
	}{
		{"cut mid-task", tool + result + refused, false},
		{"finished, command refused", tool + result + done + command + refused, true},
		{"finished, background task reported", done + task + refused, false},
		{"stopped with Esc", tool + result + `{"type":"user","message":{"content":[{"type":"text","text":"[Request interrupted by user]"}]}}` + "\n" + refused, true},
		{"empty", "", false},
	} {
		if got := turnFinishedIn(strings.NewReader(c.in)); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestLastUnsentSkipsInterruptMark(t *testing.T) {
	in := `{"type":"user","message":{"content":"fix the total"}}` + "\n" +
		`{"type":"user","message":{"content":[{"type":"text","text":"[Request interrupted by user]"}]}}` + "\n"
	if text, ok := lastUnsentIn(strings.NewReader(in)); ok {
		t.Errorf("got %q, want nothing to resend", text)
	}
}
