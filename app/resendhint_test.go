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
		{"2.1.358 hint", "❯ Once fixed, send a message\n", "cc_x", right, "fix the invoice total"},
		{"2.1.358 hint after a cut-off reply", "∷ API Error: The response stopped arriving. The\n  response above may be incomplete.\n\n❯ \x1b[2mSend a message to try again\x1b[0m\n", "cc_x", right, "fix the invoice total"},
		{"reworded hint after a ∷ error", "● Answered Claude's questions:\n\n∷ API Error: The response stopped arriving.\n\n❯ \x1b[2mWhen ready, send another message\x1b[0m\n", "cc_x", right, "fix the invoice total"},
		{"reworded hint, dim", "⏺ API Error: Connection refused\n❯ \x1b[7mW\x1b[0m\x1b[2mhen ready, send another message\x1b[0m\n", "cc_x", right, "fix the invoice total"},
		{"wrapped in a narrow tile", "❯ Once fixed, send a\n  message\n─────\n", "cc_x", right, "fix the invoice total"},
		{"suggestion to send a message: → stays", "⏺ Draft ready.\n❯ \x1b[2msend the message to Rajan\x1b[0m\n", "cc_x", right, ""},
		{"same words typed: → stays", "⏺ API Error: Connection refused\n❯ When ready, send another message\n", "cc_x", right, ""},
		{"Claude's own suggestion: → stays", "❯ \x1b[2mrun the tests\x1b[0m\n", "cc_x", right, ""},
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

// A chat stopped mid-task by an account switch has no refused line to send
// again (#4162, 2026-12-27): the runner continues it only when it sees both
// the notice and Claude's hint in the empty prompt.
func TestOwnerNoticeMidTaskHint(t *testing.T) {
	screen := "  Called Glitchgrab (ctrl+o to expand)\n\n" +
		"∷ This session belongs to another account, so\n  nothing was sent. Send a message to choose which\n  account to use.\n\n" +
		"─── 🟢 follow-up-#4162 ─\n❯ Once fixed, send a message\n───────\n  ⏵⏵ auto mode on\n"
	if got := ownerResend(screen); got != "" {
		t.Fatalf("ownerResend = %q, want none (nothing typed was refused)", got)
	}
	if !ownerNoticeLast(screen) || !resendHintIn(screen) {
		t.Errorf("notice last = %v, hint = %v, want both", ownerNoticeLast(screen), resendHintIn(screen))
	}
}
