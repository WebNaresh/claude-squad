package app

import (
	"claude-squad/session"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// A chat whose Remote Control failed at start can't send images
// (SendUserFile exists only while it is connected), so the closing reply asks
// the user: "type /rc in this tile, then say "send proof"" (rule in
// ~/.claude/docs/closing-message.md). cs does both steps itself: it types
// /remote-control, waits for "/remote-control is active", then sends
// "send proof" (#1311, 2026-12-10).

// rcProofAsk reports whether line i starts that ask: "/rc" and "send proof"
// within it and the two lines below (Claude wraps its own text, so tmux
// can't join it).
func rcProofAsk(lines []string, i int) bool {
	text := ""
	for j := i; j < len(lines) && j <= i+3; j++ {
		text += " " + strings.TrimSpace(lines[j])
	}
	text = strings.ToLower(text)
	if !strings.Contains(text, "send proof") {
		return false
	}
	// Only a step under "⚠ Your action:": a reply that explains or quotes
	// the ask (this feature's own chat) must not set it off. The ask may
	// also sit unnumbered on the heading line itself: #3782 (2026-12-14
	// 21:37) wrote "⚠ Your action: if you're reading this away from the
	// Mac, type /rc in this tile, then say "send proof" again." and cs
	// typed nothing.
	if !strings.HasPrefix(strings.TrimLeft(strings.TrimSpace(lines[i]), "⚠ *"), "Your action:") {
		if !numberedStep(strings.ToLower(strings.TrimSpace(lines[i]))) {
			return false
		}
		head := false
		for k := i - 1; k >= 0 && k >= i-30; k-- {
			if strings.Contains(lines[k], "Your action:") {
				head = true
				break
			}
			if t := strings.TrimSpace(lines[k]); strings.HasPrefix(t, "❯") || isStep(t) {
				break
			}
		}
		if !head {
			return false
		}
	}
	// "/rc" can wrap onto the step's next line: a 59-column tile showed
	// "2. To show the inline before/after pictures here, type" / "/rc in
	// this tile, then say "send proof"." (#3911, 2026-12-14), and the user
	// typed both by hand. Read the step's own lines, up to a blank line or
	// the next numbered step.
	for j := i; j < len(lines) && j <= i+3; j++ {
		t := strings.ToLower(strings.TrimSpace(lines[j]))
		if j > i && (t == "" || numberedStep(t)) {
			break
		}
		for _, f := range strings.Fields(t) {
			if w := strings.Trim(f, "`\"'.,:;()"); w == "/rc" || w == "/remote-control" {
				return true
			}
		}
	}
	return false
}

// numberedStep: "2. …", a new item in the action list.
func numberedStep(l string) bool {
	num, _, ok := strings.Cut(l, ". ")
	return ok && num != "" && strings.Trim(num, "0123456789") == ""
}

// unsentImage reports whether line i is an image path standing on its own
// line: a reply listing its proof shots as paths sent none (images go out
// only through SendUserFile, which exists only while Remote Control is
// on). #3894 (2026-12-13) wrote "Proof (image cards not available in this
// session)" and three bare paths with "Your action: none", so the /rc ask
// above never matched and the user typed /remote-control by hand. Claude
// wraps a long path, so ".png" can sit alone on the next line.
func unsentImage(lines []string, i int) bool {
	// Reply text sits 2 columns in; tool output (an ls of shots) sits
	// deeper under "⎿" and isn't a reply listing its proof.
	if indent := len(lines[i]) - len(strings.TrimLeft(lines[i], " ")); indent > 2 {
		return false
	}
	l := strings.Trim(strings.TrimSpace(lines[i]), "`")
	// a bulleted list of paths ("- /private/tmp/…", #4032 2026-12-17)
	for _, b := range []string{"- ", "• ", "* "} {
		l = strings.Trim(strings.TrimPrefix(l, b), "`")
	}
	if !strings.HasPrefix(l, "/") || strings.ContainsAny(l, " \t") {
		return false
	}
	// Claude wraps a long path: its next lines sit indented under it and
	// hold no spaces (they may hold slashes: "-0cbc-…/scratchpad/x.jpg").
	for j := i + 1; j < len(lines) && j <= i+3 && !imageExt(l); j++ {
		raw := lines[j]
		next := strings.Trim(strings.TrimSpace(raw), "`")
		if next == "" || strings.ContainsAny(next, " \t") || strings.HasPrefix(next, "- ") || strings.HasPrefix(next, "/") {
			break
		}
		l += next
	}
	return imageExt(l)
}

// rcAnswered: the /rc step was asked as a question ("Step 1: type /rc in
// this tile … Done?") and answered Done or "Do it for me": the answer says
// nothing about Remote Control being on (#4032, 2026-12-17: answered Done,
// it never connected, cs typed nothing).
func rcAnswered(lines []string, i int) bool {
	l := strings.ToLower(lines[i])
	if !strings.Contains(l, "/rc") && !strings.Contains(l, "/remote-control") {
		return false
	}
	head := false
	for k := i; k >= 0 && k >= i-6; k-- {
		if strings.Contains(lines[k], "Answered Claude's questions") || strings.Contains(lines[k], "User answered Claude's questions") {
			head = true
			break
		}
	}
	if !head {
		return false
	}
	for j := i; j < len(lines) && j <= i+3; j++ {
		t := strings.ToLower(lines[j])
		if strings.Contains(t, "→ done") || strings.Contains(t, "→ do it for me") || strings.Contains(t, "→ yes") {
			return true
		}
		if j > i && strings.Contains(t, "·") {
			break // the next question
		}
	}
	return false
}

func imageExt(l string) bool {
	l = strings.ToLower(strings.TrimRight(l, ".,;:)`"))
	for _, ext := range []string{".png", ".jpg", ".jpeg", ".gif", ".webp"} {
		if strings.HasSuffix(l, ext) {
			return true
		}
	}
	return false
}

// rcProofStep reads a tile's screen and says what the latest reply's
// "/rc … send proof" ask still needs:
//
//	""     no such ask, or something was sent after it
//	"rc"   type /remote-control
//	"wait" /remote-control went in, not active yet
//	"proof" Remote Control is on: send "send proof"
func rcProofStep(screen string) string {
	lines := strings.Split(screen, "\n")
	inputBox := -1
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "❯") {
			inputBox = i
			break
		}
	}
	if inputBox < 0 {
		return ""
	}
	active, typed := false, false
	for i := inputBox - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if strings.HasPrefix(l, "❯") {
			sent := strings.TrimSpace(strings.TrimPrefix(l, "❯"))
			if sent == "/remote-control" || sent == "/rc" {
				typed = true
				continue
			}
			if strings.HasPrefix(sent, "/") {
				continue // another command, not a message to Claude
			}
			if strings.HasPrefix(sent, "[from ") {
				continue // a note from another tile (session-tell), not the user (#4032)
			}
			return "" // a message went in after the ask: Claude took it from there
		}
		if strings.Contains(l, "/remote-control is active") || strings.Contains(l, "Remote Control connected") ||
			strings.Contains(l, "This session is available in the Claude mobile app") {
			active = true
			continue
		}
		if rcProofAsk(lines, i) || unsentImage(lines, i) || rcAnswered(lines, i) {
			switch {
			case active:
				return "proof"
			case typed:
				return "wait"
			}
			return "rc"
		}
	}
	return ""
}

const (
	rcProofRetry    = 90 * time.Second
	rcProofMaxTries = 3
)

// rcProofTries is how often cs typed /remote-control for the tile's current
// ask, and when: kept on the tmux session (@cs_rc_proof "n unix") so a
// daemon restart doesn't type it again.
func rcProofTries(name string) (int, time.Time) {
	out, err := exec.Command("tmux", "show-options", "-qv", "-t", name, "@cs_rc_proof").Output()
	if err != nil {
		return 0, time.Time{}
	}
	var n int
	var at int64
	if _, err := fmt.Sscan(strings.TrimSpace(string(out)), &n, &at); err != nil {
		return 0, time.Time{}
	}
	return n, time.Unix(at, 0)
}

func setRCProofTries(name string, n int, at time.Time) {
	if n < 0 {
		_ = exec.Command("tmux", "set-option", "-q", "-u", "-t", name, "@cs_rc_proof").Run()
		return
	}
	_ = exec.Command("tmux", "set-option", "-q", "-t", name, "@cs_rc_proof", strconv.Itoa(n)+" "+strconv.FormatInt(at.Unix(), 10)).Run()
}

// rcProofDue says whether /remote-control should be typed now. A tile where
// it went in already (by the user, or a restarted cs) first waits
// rcProofRetry for it to connect.
func rcProofDue(step string, n int, at, now time.Time) bool {
	if n >= rcProofMaxTries {
		return false
	}
	if at.IsZero() {
		return step == "rc"
	}
	return now.Sub(at) >= rcProofRetry
}

// markRCTyped records on the tmux session that cs typed /remote-control
// (any path: the proof ask, or the account-switch retry), so the menu it
// may open is known to be cs's to close.
func markRCTyped(name string, at time.Time) {
	_ = exec.Command("tmux", "set-option", "-q", "-t", name, "@cs_rc_typed", strconv.FormatInt(at.Unix(), 10)).Run()
}

func rcTypedAt(name string) time.Time {
	out, err := exec.Command("tmux", "show-options", "-qv", "-t", name, "@cs_rc_typed").Output()
	if err != nil {
		return time.Time{}
	}
	sec, err := strconv.ParseInt(strings.TrimSpace(string(out)), 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(sec, 0)
}

// rcMenuOpen: /remote-control typed into a chat that is already connected
// opens Claude's Remote Control menu (Disconnect / Show QR code /
// Continue), which waits for a key. Seen 2026-12-13 14:02 on
// cc_abhyaiska_i1338: cs typed it and the tile sat on the menu.
func rcMenuOpen(screen string) bool {
	lines := strings.Split(strings.TrimRight(screen, "\n "), "\n")
	if len(lines) > 15 {
		lines = lines[len(lines)-15:]
	}
	tail := strings.Join(lines, "\n")
	return strings.Contains(tail, "Disconnect this session") && strings.Contains(tail, "n to close")
}

// sendProofAfterRC answers the "/rc … send proof" ask, or a reply that
// listed its proof shots as bare paths, in idle tiles.
func sendProofAfterRC(sessions []*session.ExternalSession, done map[string]bool, now time.Time) {
	for _, e := range sessions {
		if e.Kind != session.KindTmux || e.Live == "" {
			continue
		}
		screen := session.PaneScreen(e.Live)
		// Claude reports a tile "busy" while a background shell runs, even
		// after the turn ended: #3781 (2026-12-14 21:54) showed "done 9:54 PM
		// · 1 shell still running" and its /rc ask sat unanswered.
		if e.Status == "busy" && !turnEnded(screen) {
			continue
		}
		if rcMenuOpen(screen) {
			// Only a menu cs opened (cs typed /remote-control in the last 10
			// minutes, any path): one the user opened is theirs to answer.
			if at := rcTypedAt(e.Live); at.IsZero() || now.Sub(at) > 10*time.Minute {
				continue
			}
			markRCTyped(e.Live, time.Time{}.Add(time.Second)) // handled: don't close a later menu the user opens
			step := rcProofStep(screen)                       // the menu means Remote Control is on
			_ = session.SendKeys(e.Live, "n")
			setRCProofTries(e.Live, -1, now)
			if step == "proof" {
				time.Sleep(400 * time.Millisecond)
				msg := proofMessage(screen)
				_ = session.PressKeys(e.Live, msg)
				logEvent("daemon: %s: Remote Control was already on (its menu opened), closed it and typed %q", e.Name, msg)
			} else {
				logEvent("daemon: %s: closed the Remote Control menu cs opened (no proof waiting)", e.Name)
			}
			continue
		}
		if e.Status == "waiting" {
			continue
		}
		step := rcProofStep(screen)
		if step == "" {
			// The same reply may ask, with no /rc step, to "say continue"
			// once the usage resets: cs says it right away. A limit that is
			// still on prints its notice, and limitresume.go continues the
			// tile at the reset or on the next account.
			if ask := continueAsk(screen); ask != "" && !done[e.Name+"|continue-ask|"+ask] && promptEmpty(e.Live) {
				done[e.Name+"|continue-ask|"+ask] = true
				_ = session.PressKeys(e.Live, "continue")
				logEvent("daemon: %s: reply asks to say \"continue\" when the usage resets, typed continue", e.Name)
			}
			continue
		}
		// Typed into a half-written message it would join the user's text.
		if !promptEmpty(e.Live) {
			continue
		}
		n, at := rcProofTries(e.Live)
		if !at.IsZero() && now.Sub(at) > 30*time.Minute {
			n, at = 0, time.Time{} // left from an older ask
		}
		switch step {
		case "proof":
			msg := proofMessage(screen)
			_ = session.PressKeys(e.Live, msg)
			setRCProofTries(e.Live, -1, now)
			logEvent("daemon: %s: Remote Control on, typed %q for the reply's ask", e.Name, msg)
		case "rc", "wait":
			if step == "wait" && at.IsZero() {
				setRCProofTries(e.Live, n, now) // start the clock on a /remote-control cs didn't type
				continue
			}
			if !rcProofDue(step, n, at, now) {
				if n >= rcProofMaxTries && !done[e.Name+"|rcproof-gave-up"] {
					done[e.Name+"|rcproof-gave-up"] = true
					logEvent("daemon: %s: /remote-control typed %d times for \"send proof\", still not on", e.Name, n)
				}
				continue
			}
			_ = session.PressKeys(e.Live, "/remote-control")
			markRCTyped(e.Live, now)
			setRCProofTries(e.Live, n+1, now)
			logEvent("daemon: %s: reply asks for /rc and \"send proof\", typed /remote-control", e.Name)
		}
	}
}

// proofMessage is "send proof", plus "then continue" when the same reply
// also asks to say continue once the usage resets: "send proof" goes in
// below that ask, so the continue rule never sees it again (#3823, whose
// action list had both).
func proofMessage(screen string) string {
	if continueAsk(screen) != "" {
		return "send proof, then continue"
	}
	return "send proof"
}

// continueAsk returns the latest reply's action step that asks the user to
// say "continue" when the usage resets, or "": "2. When your usage resets,
// say "continue". I'll fix the blank sections first" (#3823, 2026-12-15).
// Only a step under "⚠ Your action:" with nothing sent after it but
// commands (/remote-control), so a reply that explains the rule, or one
// the user already answered, is left alone.
func continueAsk(screen string) string {
	lines := strings.Split(screen, "\n")
	inputBox := -1
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "❯") {
			inputBox = i
			break
		}
	}
	for i := inputBox - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if strings.HasPrefix(l, "❯") {
			if strings.HasPrefix(strings.TrimSpace(strings.TrimPrefix(l, "❯")), "/") {
				continue
			}
			return ""
		}
		if !numberedStep(strings.ToLower(l)) || !underActionHeading(lines, i) {
			continue
		}
		text := l
		for j := i + 1; j < len(lines) && j <= i+3; j++ {
			t := strings.TrimSpace(lines[j])
			if t == "" || numberedStep(strings.ToLower(t)) {
				break
			}
			text += " " + t
		}
		low := strings.ToLower(text)
		if continueSaid.MatchString(low) && strings.Contains(low, "reset") {
			return text
		}
	}
	return ""
}

var continueSaid = regexp.MustCompile(`(say|type|send)\s+[“"'\x60]?continue\b`)

// underActionHeading: line i is a step in the list under "⚠ Your action:".
func underActionHeading(lines []string, i int) bool {
	for k := i - 1; k >= 0 && k >= i-30; k-- {
		if strings.Contains(lines[k], "Your action:") {
			return true
		}
		if t := strings.TrimSpace(lines[k]); strings.HasPrefix(t, "❯") || isStep(t) {
			return false
		}
	}
	return false
}

// turnDoneRe matches Claude's end-of-turn line: "✻ Crunched for 17m 51s ·
// done 9:54 PM", or the line a turn ends on while subagents it started
// still run: "✻ Waiting for 2 background agents to finish" (#3823,
// 2026-12-15 15:10: the tile sat on it, Claude said busy, and its "/rc …
// send proof" ask was never answered).
var turnDoneRe = regexp.MustCompile(`\bdone \d{1,2}:\d{2}|^✻ Waiting for \d+ background (agent|task|shell)s? to finish`)

// turnEnded reports whether the tile's last turn is over even though Claude
// says busy (a background shell still runs): the end-of-turn line sits just
// above the input box, and no spinner ("esc to interrupt") is on screen.
func turnEnded(screen string) bool {
	lines := strings.Split(screen, "\n")
	inputBox := -1
	for i := len(lines) - 1; i >= 0; i-- {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "❯") {
			inputBox = i
			break
		}
	}
	if inputBox < 0 {
		return false
	}
	for i := max(0, len(lines)-20); i < len(lines); i++ {
		if strings.Contains(lines[i], "esc to interrupt") {
			return false
		}
	}
	seen := 0
	for i := inputBox - 1; i >= 0 && seen < 3; i-- {
		t := strings.TrimSpace(lines[i])
		if t == "" || strings.HasPrefix(t, "─") {
			continue
		}
		if turnDoneRe.MatchString(t) {
			return true
		}
		seen++
	}
	return false
}
