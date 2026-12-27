package app

import (
	"claude-squad/session"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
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
	end := -1 // the question's "Enter to confirm" footer
	// It sits above the tile's own lines: the title rule, the status line,
	// "auto mode on", "✔ Update installed…". Six lines were too few and the
	// copy question stayed open (#1306, 2026-12-09 12:10).
	for i, seen := len(lines)-1, 0; i >= 0 && seen < 12; i-- {
		l := strings.TrimSpace(lines[i])
		if l == "" {
			continue
		}
		seen++
		// "Enter to confirm · Esc to cancel", or since Dec 2026 "enter to
		// confirm · n to exit": the casing changed and cs stopped answering.
		if strings.HasPrefix(strings.ToLower(l), "enter to confirm") {
			end = i
			break
		}
		// Claude's prompt or its own output below: the question was answered
		// and the chat went on. An open question hides the prompt.
		for _, p := range []string{"❯", "∷", "::", "⏺", "●", "✻"} {
			if strings.HasPrefix(l, p) {
				return nil, ""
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
		// "Copy this session to a@b.in?", not "…to Claude Desktop?". A narrow
		// tile may wrap the address onto the next line.
		if strings.HasPrefix(l, "Copy this session to") {
			full := l
			if !strings.HasSuffix(l, "?") && i+1 < end {
				full += " " + strings.TrimSpace(lines[i+1])
			}
			if strings.HasSuffix(full, "?") && strings.Contains(full, "@") {
				start, kind = i, "copy"
				if full != l {
					start = i + 1 // options start below the wrapped address
				}
				break
			}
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
		// A narrow tile wraps an option: "Copy to support@… and" / "continue".
		// Options start with a capital ("Copy", "Continue", "Wait"); a line
		// starting lowercase belongs to the one above (#3831, 2026-12-16:
		// cs logged "can't read it" and the tile waited for the user).
		if r, _ := utf8.DecodeRuneInString(l); !selected && len(opts) > 0 && unicode.IsLower(r) {
			opts[len(opts)-1] += " " + l
			continue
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

// unknownLogged: when an unreadable account question was last logged per tile.
var unknownLogged = map[string]time.Time{}

// ownerQuestionOpen: the account question's title is on screen with options
// below it (not just the "…so nothing was sent" notice).
func ownerQuestionOpen(screen string) bool {
	for _, l := range strings.Split(screen, "\n") {
		if strings.TrimSpace(l) == ownerDialogHead {
			return true
		}
	}
	return false
}

// questionShape: the question's last few lines with emails masked, for the
// log (activity.log stays free of personal data).
func questionShape(screen string) string {
	lines := strings.Split(strings.TrimRight(screen, "\n"), "\n")
	var out []string
	for i := len(lines) - 1; i >= 0 && len(out) < 8; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			out = append([]string{emailRe.ReplaceAllString(l, "<email>")}, out...)
		}
	}
	return strings.Join(out, " | ")
}

var emailRe = regexp.MustCompile(`[\w.+-]+@[\w.-]+`)

// answeredOwner: when each tile's question was last answered, so one
// question isn't answered twice while Claude redraws.
var answeredOwner = map[string]time.Time{}

// lastAnswer: the question (choice and keys) cs last answered in each tile.
// The same one still on screen soon after means Claude hasn't redrawn yet
// (a loaded Mac): wait longer, or the keys land in the next question.
var lastAnswer = map[string]seenDialog{}

// dialogSeen: since when each tile has shown the same question with the
// same option highlighted. cs answers only once it sat still, so it never
// presses keys while the user is moving through it (2026-12-08 23:14: both
// pressed at once).
type seenDialog struct {
	sig   string
	since time.Time
}

var dialogSeen = map[string]seenDialog{}

const (
	// dialogSettle: the wait when the user pressed a key in this tile from
	// userNear before the question opened; dialogQuick when they didn't
	// (14 Dec 13:58: two questions x (3s settle + 3s pause) = ~8s per tile
	// felt slow).
	dialogSettle  = 3 * time.Second
	dialogQuick   = time.Second
	userNear      = time.Second
	answerPause   = 2 * time.Second // after answering, before reading the tile again
	staleWindow   = 15 * time.Second
	staleWait     = 5 * time.Second // the question just answered, still on screen
	limitMenuWait = 45 * time.Second
)

// dialogSettled: the same question, same option highlighted, has been on
// screen long enough to answer. A new question or a moved cursor restarts it.
func dialogSettled(name string, keys []string, choice string, now time.Time) bool {
	sig := choice + "|" + strings.Join(keys, ",")
	if d, ok := dialogSeen[name]; !ok || d.sig != sig {
		dialogSeen[name] = seenDialog{sig, now}
		return false
	}
	since := dialogSeen[name].since
	wait := waitFor(choice)
	if a, ok := lastAnswer[name]; ok && a.sig == sig && now.Sub(a.since) < staleWindow {
		return now.Sub(since) >= staleWait
	}
	if wait == dialogSettle && !userKeyAt(name).After(since.Add(-userNear)) {
		// No key from the user since shortly before the question opened
		// (the "continue" they typed to open it is older than that).
		wait = dialogQuick
	}
	return now.Sub(since) >= wait
}

// waitFor: how long a question must sit untouched before cs answers it.
func waitFor(choice string) time.Duration {
	if strings.HasPrefix(choice, "Wait here") {
		// The usage-limit menu may be open on purpose (/rate-limit-options
		// to buy credits).
		return limitMenuWait
	}
	return dialogSettle
}

// resentAt / markResent keep the resend throttle on the tmux session itself,
// so a daemon restart (rebuild) doesn't forget it: #1045 got "continue" 3
// times in a minute.
func resentAt(name string) time.Time {
	out, err := exec.Command("tmux", "show-options", "-qv", "-t", name, "@cs_owner_resent").Output()
	if err != nil {
		return time.Time{}
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(n, 0)
}

func markResent(name string, t time.Time) {
	_ = exec.Command("tmux", "set-option", "-q", "-t", name, "@cs_owner_resent", strconv.FormatInt(t.Unix(), 10)).Run()
}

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
		if isOwnerNotice(lines, i) { // Claude wraps the rest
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

// rcReset: tiles whose /remote-control tries start over, cleared by the
// daemon's main loop (it owns rcTries; this check runs on its own goroutine).
var rcReset = make(chan string, 64)

// watchOwnerDialogs checks every tile each second, on its own goroutine: the
// daemon's main loop blocks for 20-30s while it lists issues, and the user
// answered the question by hand before cs looked (#3745, 2026-12-09 08:57).
func watchOwnerDialogs(stop <-chan struct{}) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case now := <-t.C:
			answerOwnerDialogs(now)
			if now.Second()%5 == 0 {
				releaseJunkEditors()
				clearJunkPrompts()
			}
		}
	}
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
		if now.Sub(answeredOwner[name]) < answerPause {
			continue
		}
		screen := session.PaneScreen(name)
		keys, choice := ownerDialogKeys(screen)
		if keys != nil && !dialogSettled(name, keys, choice, now) {
			continue
		}
		delete(dialogSeen, name)
		if keys == nil && !strings.Contains(screen, ownerDialogHead) {
			continue // the usual case: no notice, so no scroll-back read each second
		}
		if keys == nil && ownerQuestionOpen(screen) {
			// The question is open but its shape isn't one cs knows (Claude
			// changed the wording again): say so, so the next fix starts here.
			if now.Sub(unknownLogged[name]) > 10*time.Minute {
				unknownLogged[name] = now
				logEvent("account: %s: Claude's account question is open but cs can't read it, not answered (last lines: %s)", name, questionShape(screen))
			}
			continue
		}
		if keys == nil {
			// A chat stopped on the old account's usage limit shows only the
			// "nothing was sent" line: no question opens until a message goes
			// in. Send continue once; the question it opens is answered above.
			text := ownerResend(lastLines(session.PaneHistory(name), 80))
			if text == "" && ownerNoticeLast(screen) && resendHintShown(capturePane(name)) && !chatFinished(name) {
				// The refused line scrolled away, but Claude's prompt asks to
				// resend (#3729): the chat's own unanswered message, as → fills.
				text = lastUnsentOf(name)
			}
			if text != "" && now.Sub(resentAt(name)) > 10*time.Minute && promptEmpty(name) {
				markResent(name, now)
				answeredOwner[name] = now
				if session.PressKeys(name, text) == nil {
					logEvent("daemon: %s: a message was refused for the other account, sent it again (%d chars) to get Claude's account question", name, len([]rune(text)))
				}
			}
			continue
		}
		answeredOwner[name] = now
		lastAnswer[name] = seenDialog{choice + "|" + strings.Join(keys, ","), now}
		if err := session.SendKeys(name, keys...); err != nil {
			continue
		}
		logEvent("account: %s: answered Claude's question (account or usage limit): %q", name, emailRe.ReplaceAllString(choice, "<email>"))
		// Remote Control was refused while the chat sat on the old account:
		// let the usual retries type /remote-control again.
		select { // the main loop owns rcTries; it clears this tile's entry
		case rcReset <- name:
		default:
		}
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
		if isOwnerNotice(lines, i) {
			return true
		}
		if strings.HasPrefix(l, "⏺") || strings.HasPrefix(l, "●") {
			return false
		}
	}
	return false
}

// isOwnerNotice: line i starts the "…belongs to another account, so nothing
// was sent" notice. Narrow tiles wrap it anywhere: after ", so" (13 Dec 00:08:
// #3913, #3918 sat on it), after "account," or inside the head, so the line
// is read joined with the next one. The account question is the head alone
// with no comma after it.
func isOwnerNotice(lines []string, i int) bool {
	l := strings.TrimSpace(lines[i])
	joined := l
	if i+1 < len(lines) {
		joined += " " + strings.TrimSpace(lines[i+1])
	}
	at := strings.Index(joined, ownerDialogHead)
	if r, _ := utf8.DecodeLastRuneInString(joined[:max(at, 0)]); strings.ContainsRune("\"'`“‘", r) {
		return false // a reply quoting the notice (cs's own dev tile), not the notice
	}
	return at >= 0 && at < len(l) && strings.HasPrefix(strings.TrimSpace(joined[at+len(ownerDialogHead):]), ",")
}
