package app

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestRightFillsLastOnResendHint(t *testing.T) {
	hint := "⏺ API Error: Connection refused\n\n─── 🟢 billing ─\n❯ Resend your message to try again\n───────\n  ⏵⏵ auto mode on\n"
	typed := "─── 🟢 billing ─\n❯ fix the invoice total\n───────\n"
	empty := "─── 🟢 billing ─\n❯ \n───────\n"
	oldCap, oldLast := capturePane, lastUnsentOf
	defer func() { capturePane, lastUnsentOf = oldCap, oldLast }()
	lastUnsentOf = func(string) string { return "fix the invoice total" }
	right := tea.KeyMsg{Type: tea.KeyRight}
	cases := []struct {
		name, screen, target string
		msg                  tea.KeyMsg
		want                 string
	}{
		{"hint: → fills", hint, "cc_x", right, "fix the invoice total"},
		{"other hint", "❯ Once fixed, resend your message\n", "cc_x", right, "fix the invoice total"},
		{"typed text: → stays", typed, "cc_x", right, ""},
		{"empty prompt: → stays", empty, "cc_x", right, ""},
		{"terminal tile: → stays", hint, "csterm_x", right, ""},
		{"left untouched", hint, "cc_x", tea.KeyMsg{Type: tea.KeyLeft}, ""},
		{"option+→ untouched", hint, "cc_x", tea.KeyMsg{Type: tea.KeyRight, Alt: true}, ""},
	}
	for _, c := range cases {
		capturePane = func(string) string { return c.screen }
		if got := rightFillsLast(c.target, c.msg); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
