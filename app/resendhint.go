package app

import (
	"claude-squad/session"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// After an API error Claude Code shows a hint in its empty prompt, such as
// "❯ Resend your message to try again". It is placeholder text: → or Tab
// can't take it.
// In a tile showing that hint, → fills the chat's last message, so Enter
// sends it again. Claude Code rewords these: "resend your message" is from
// 2.1.337, "send a message" from 2.1.358.
var resendHints = []string{
	"Once fixed, send a message",
	"Send a message to try again",
	"Resend your message to try again",
	"Once fixed, resend your message",
}

// promptRow returns the text in Claude's input box on a plain screen: the last
// "❯" row, joined with the rows a narrow tile wrapped it onto.
func promptRow(screen string) string {
	lines := strings.Split(screen, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if !strings.HasPrefix(l, "❯") {
			continue
		}
		row := strings.TrimPrefix(l, "❯")
		for _, next := range lines[i+1:] {
			if next = strings.TrimSpace(next); next == "" || strings.HasPrefix(next, "─") {
				break
			}
			row += " " + next
		}
		return strings.TrimSpace(row)
	}
	return ""
}

// resendHintIn reports whether the prompt on a plain screen holds only one of
// Claude's resend hints, i.e. the prompt is empty.
func resendHintIn(screen string) bool {
	return slices.Contains(resendHints, promptRow(screen))
}

// rewordedHint matches a resend hint in words cs doesn't know yet.
var rewordedHint = regexp.MustCompile(`(?i)\b(re)?send\b.*\bmessage\b`)

// resendHintShown is resendHintIn on a screen captured with its colours. It
// also takes a reworded hint (2.1.358 changed the words and → and the
// continue after an account switch both stopped, 2026-12-27): Claude draws
// placeholder text dim, typed text never is. Only right after a failed send:
// Claude's own suggestions ("send the message to Rajan") are dim too, and →
// must still take those. The cursor's own letter may be drawn undimmed.
func resendHintShown(screen string) bool {
	plain := stripANSI(screen)
	if resendHintIn(plain) {
		return true
	}
	typed, ok := promptTextIn(screen)
	return ok && len([]rune(typed)) <= 1 && sendFailedLast(plain) && rewordedHint.MatchString(promptRow(plain))
}

// sendFailedLast: the last thing in the chat is Claude's account notice or an
// API error (2.1.358 marks errors "∷", not "⏺").
func sendFailedLast(screen string) bool {
	if ownerNoticeLast(screen) {
		return true
	}
	lines := strings.Split(screen, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if isNotice(l) {
			return strings.Contains(l, "API Error")
		}
	}
	return false
}

// capturePane is a tile's screen with its colours.
var capturePane = func(target string) string {
	out, _ := exec.Command("tmux", "capture-pane", "-p", "-e", "-t", target).Output()
	return string(out)
}

// lastUnsentOf finds what to put back in a tile's prompt: the chat's last
// typed message Claude never answered, else "continue" (the failed send was
// an answer to a question, or a pasted block).
var lastUnsentOf = func(target string) string {
	sid := sessionOf(target)
	if sid == "" {
		return ""
	}
	if text, ok := session.LastUnsent(sid); ok {
		return text
	}
	return "continue"
}

// chatFinished: Claude had ended its turn and only a command was refused, so
// there is nothing for the runner to continue.
var chatFinished = func(target string) bool {
	return session.TurnFinished(sessionOf(target))
}

func sessionOf(target string) string {
	out, err := exec.Command("tmux", "display-message", "-p", "-t", target, "#{pane_pid}").Output()
	if err != nil {
		return ""
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	return session.SessionOfPid(pid)
}

// rightFillsLast reports the text to fill in place of → when the tile shows
// a resend hint ("" to send → as is). Claude's own ↑ is no use here: its
// history is the project's, so it brought back another chat's message.
func rightFillsLast(target string, msg tea.KeyMsg) string {
	if msg.Type != tea.KeyRight || msg.Alt || strings.HasPrefix(target, "csterm_") {
		return ""
	}
	if !resendHintShown(capturePane(target)) {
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
