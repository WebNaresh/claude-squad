package app

import (
	"claude-squad/session"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

// After a switch to the other saved Claude account (cs account use, or the
// switch on a usage limit), every chat started under the first account stops
// at Claude Code's question "This session belongs to another account" the
// next time a message goes in, then asks "Copy this session to <account>?".
// The user answered both by hand in every tile (2026-12-08: "Copy to
// support@… and continue", then "Continue"). Both accounts are the user's own
// saved logins, so cs answers them the same way.

const ownerDialogHead = "This session belongs to another account"

var menuNumber = regexp.MustCompile(`^\d+\.\s+`)

// ownerDialogKeys reads a tile's screen and returns the tmux keys that answer
// Claude's account question the way the user does, and what they choose.
// nil when neither question is the last thing on screen.
func ownerDialogKeys(screen string) ([]string, string) {
	lines := strings.Split(screen, "\n")
	end := -1 // the question's "Enter to confirm" footer, the last one on screen
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			if strings.HasPrefix(l, "Enter to confirm") {
				end = i
			}
			break
		}
	}
	if end < 0 {
		// The footer can sit above the tile's own status lines.
		for i := len(lines) - 1; i >= 0 && i >= len(lines)-6; i-- {
			if strings.HasPrefix(strings.TrimSpace(lines[i]), "Enter to confirm") {
				end = i
				break
			}
		}
	}
	if end < 0 {
		return nil, ""
	}
	start, kind := -1, ""
	for i := end - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if l == ownerDialogHead {
			start, kind = i, "owner"
			break
		}
		// Claude's usage-limit menu (/rate-limit-options), opened when the
		// chat carried on but every account is on its limit (#3730).
		if l == "What do you want to do?" {
			start, kind = i, "limit"
			break
		}
		// "Copy this session to a@b.in?", not "…to Claude Desktop?"
		if strings.HasPrefix(l, "Copy this session to ") && strings.HasSuffix(l, "?") && strings.Contains(l, "@") {
			start, kind = i, "copy"
			break
		}
	}
	if start < 0 {
		return nil, ""
	}
	var opts []string
	cursor := -1
	for _, raw := range lines[start+1 : end] {
		l := strings.TrimSpace(raw)
		selected := strings.HasPrefix(l, "❯")
		l = strings.TrimSpace(strings.TrimPrefix(l, "❯"))
		l = menuNumber.ReplaceAllString(l, "") // "2. Wait here…" → "Wait here…"
		if l == "" || strings.HasPrefix(l, "→") || strings.HasPrefix(l, "Started as") ||
			strings.HasPrefix(l, "Logged in as") || strings.HasPrefix(l, "Continuing this conversation") ||
			strings.HasPrefix(l, "history,") || strings.HasPrefix(l, "account.") || strings.HasSuffix(l, ".") {
			continue // the question's own text, not an option
		}
		if selected {
			cursor = len(opts)
		}
		opts = append(opts, l)
	}
	want := -1
	for i, o := range opts {
		switch kind {
		case "owner":
			if strings.HasPrefix(o, "Copy to ") && strings.HasSuffix(o, "and continue") {
				want = i
			}
		case "copy":
			if o == "Continue" {
				want = i
			}
		case "limit":
			// Free and carries on by itself at the reset. Never usage
			// credits or an upgrade: those cost money.
			if strings.HasPrefix(o, "Wait here, then continue automatically") {
				want = i
			}
		}
	}
	if want < 0 || cursor < 0 {
		return nil, ""
	}
	var keys []string
	for i := cursor; i < want; i++ {
		keys = append(keys, "Down")
	}
	for i := cursor; i > want; i-- {
		keys = append(keys, "Up")
	}
	return append(keys, "Enter"), opts[want]
}

// answeredOwner: when each tile's question was last answered, so one
// question isn't answered twice while Claude redraws.
var answeredOwner = map[string]time.Time{}

// limitMenuSeen: when each tile's usage-limit menu was first seen open.
var limitMenuSeen = map[string]time.Time{}

const limitMenuWait = 45 * time.Second

// continuedOwner: when cs last sent a refused message again (ownerResend).
var continuedOwner = map[string]time.Time{}

// ownerResend is what to send again in a tile whose last notice is Claude's
// "belongs to another account, so nothing was sent": Claude opens its account
// question only on the next message. The message that was refused (#3729: the
// user's own "continue", 2026-12-08), or "continue" when the chat is stopped
// on a usage limit and the refused line was cs's /remote-control. "" = leave
// it: an idle chat whose only refused line was a command has nothing to send.
func ownerResend(screen string) string {
	lines := strings.Split(screen, "\n")
	notice := -1
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if strings.Contains(l, ownerDialogHead+", so nothing") { // Claude wraps the rest
			notice = i
			break
		}
		// Claude answered or did something since: not waiting on the account.
		if strings.HasPrefix(l, "⏺") || strings.HasPrefix(l, "●") {
			return ""
		}
	}
	if notice < 0 {
		return ""
	}
	refused := ""
	for i := notice - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if strings.HasPrefix(l, "❯ ") {
			refused = strings.TrimSpace(strings.TrimPrefix(l, "❯"))
			break
		}
		if strings.HasPrefix(l, "⏺") || strings.HasPrefix(l, "●") {
			break // Claude's turn: the refused line isn't on screen
		}
	}
	if refused != "" && !strings.HasPrefix(refused, "/") {
		return refused
	}
	if strings.Contains(screen, "Usage limit reached") || strings.Contains(screen, "hit your") && strings.Contains(screen, "limit") {
		return "continue"
	}
	return ""
}

// answerOwnerDialogs answers Claude's account question in every Claude tile
// showing it. Cheap: one tmux list and a capture per tile.
func answerOwnerDialogs(now time.Time) {
	out, err := exec.Command("tmux", "list-sessions", "-F", "#{session_name}").Output()
	if err != nil {
		return
	}
	for _, name := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if !strings.HasPrefix(name, session.ExternalPrefix) {
			continue
		}
		if now.Sub(answeredOwner[name]) < 3*time.Second {
			continue
		}
		screen := session.PaneScreen(name)
		keys, choice := ownerDialogKeys(screen)
		if keys != nil && strings.HasPrefix(choice, "Wait here") {
			// The usage-limit menu may be open on purpose (/rate-limit-options
			// to buy credits): answered only once nobody touched it for a while.
			if limitMenuSeen[name].IsZero() {
				limitMenuSeen[name] = now
			}
			if now.Sub(limitMenuSeen[name]) < limitMenuWait {
				continue
			}
		} else {
			delete(limitMenuSeen, name)
		}
		if keys == nil {
			// A chat stopped on the old account's usage limit shows only the
			// "nothing was sent" line: no question opens until a message goes
			// in. Send continue once; the question it opens is answered above.
			text := ownerResend(lastLines(session.PaneHistory(name), 80))
			if text == "" && ownerNoticeLast(screen) && resendHintIn(screen) {
				// The refused line scrolled away, but Claude's prompt asks to
				// resend (#3729): the chat's own unanswered message, as → fills.
				text = lastUnsentOf(name)
			}
			if text != "" && now.Sub(continuedOwner[name]) > 10*time.Minute && promptEmpty(name) {
				continuedOwner[name] = now
				answeredOwner[name] = now
				if session.PressKeys(name, text) == nil {
					logEvent("daemon: %s: a message was refused for the other account, sent it again (%d chars) to get Claude's account question", name, len([]rune(text)))
				}
			}
			continue
		}
		answeredOwner[name] = now
		if err := session.SendKeys(name, keys...); err != nil {
			continue
		}
		logEvent("daemon: %s: answered Claude's question (account or usage limit): %q", name, choice)
		// Remote Control was refused while the chat sat on the old account:
		// let the usual retries type /remote-control again.
		delete(rcTries, name)
	}
}

// lastLines is the last n lines of s: the refused message can sit above the
// visible screen, under Claude's notices (#3729).
func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// ownerNoticeLast: Claude's "belongs to another account, so nothing was sent"
// notice is on screen and Claude did nothing after it.
func ownerNoticeLast(screen string) bool {
	lines := strings.Split(screen, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if strings.Contains(l, ownerDialogHead+", so nothing") {
			return true
		}
		if strings.HasPrefix(l, "⏺") || strings.HasPrefix(l, "●") {
			return false
		}
	}
	return false
}
