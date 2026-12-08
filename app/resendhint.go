package app

import (
	"claude-squad/session"
	"os/exec"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// After an API error Claude Code shows a hint in its empty prompt, such as
// "❯ Resend your message to try again". It is placeholder text: → or Tab
// can't take it.
// In a tile showing that hint, → fills the chat's last message, so Enter
// sends it again. Hint texts from Claude Code 2.1.337 (JCo map).
var resendHints = []string{
	"Resend your message to try again",
	"Once fixed, resend your message",
}

// resendHintIn reports whether the screen's prompt line (the last "❯ " row)
// holds only one of Claude's resend hints, i.e. the prompt is empty.
func resendHintIn(screen string) bool {
	lines := strings.Split(screen, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(l, "❯") {
			continue
		}
		rest := strings.TrimSpace(strings.TrimPrefix(l, "❯"))
		for _, h := range resendHints {
			if rest == h {
				return true
			}
		}
		return false
	}
	return false
}

var capturePane = func(target string) string {
	out, _ := exec.Command("tmux", "capture-pane", "-p", "-t", target).Output()
	return string(out)
}

// lastUnsentOf finds what to put back in a tile's prompt: the chat's last
// typed message Claude never answered, else "continue" (the failed send was
// an answer to a question, or a pasted block).
var lastUnsentOf = func(target string) string {
	out, err := exec.Command("tmux", "display-message", "-p", "-t", target, "#{pane_pid}").Output()
	if err != nil {
		return ""
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	sid := session.SessionOfPid(pid)
	if sid == "" {
		return ""
	}
	if text, ok := session.LastUnsent(sid); ok {
		return text
	}
	return "continue"
}

// rightFillsLast reports the text to fill in place of → when the tile shows
// a resend hint ("" to send → as is). Claude's own ↑ is no use here: its
// history is the project's, so it brought back another chat's message.
func rightFillsLast(target string, msg tea.KeyMsg) string {
	if msg.Type != tea.KeyRight || msg.Alt || strings.HasPrefix(target, "csterm_") {
		return ""
	}
	if !resendHintIn(capturePane(target)) {
		return ""
	}
	text := lastUnsentOf(target)
	if text != "" {
		logEvent("→ in %s on Claude's resend hint: filled the last message (%d chars)", target, len([]rune(text)))
	}
	return text
}

// pasteText puts text in a pane's prompt as one bracketed paste, so line
// breaks stay in the message instead of sending it.
func pasteText(target, text string) error {
	load := exec.Command("tmux", "load-buffer", "-b", "cs-resend", "-")
	load.Stdin = strings.NewReader(text)
	if err := load.Run(); err != nil {
		return err
	}
	return exec.Command("tmux", "paste-buffer", "-p", "-d", "-b", "cs-resend", "-t", target).Run()
}
