package app

import (
	"claude-squad/session"
	"fmt"
	"os/exec"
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
	for j := i; j < len(lines) && j <= i+2; j++ {
		text += " " + strings.TrimSpace(lines[j])
	}
	text = strings.ToLower(text)
	if !strings.Contains(text, "send proof") {
		return false
	}
	// Only a step under "⚠ Your action:": a reply that explains or quotes
	// the ask (this feature's own chat) must not set it off.
	l := strings.ToLower(strings.TrimSpace(lines[i]))
	if num, _, ok := strings.Cut(l, ". "); !ok || num == "" || strings.Trim(num, "0123456789") != "" {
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
	for _, f := range strings.Fields(l) {
		if strings.Trim(f, "`\"'.,:;()") == "/rc" {
			return true
		}
	}
	return false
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
	if !strings.HasPrefix(l, "/") || strings.ContainsAny(l, " \t") {
		return false
	}
	if i+1 < len(lines) {
		if next := strings.Trim(strings.TrimSpace(lines[i+1]), "`"); next != "" && !strings.ContainsAny(next, " \t/") {
			l += next
		}
	}
	l = strings.ToLower(strings.TrimRight(l, ".,;:)"))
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
			return "" // a message went in after the ask: Claude took it from there
		}
		if strings.Contains(l, "/remote-control is active") || strings.Contains(l, "Remote Control connected") {
			active = true
			continue
		}
		if rcProofAsk(lines, i) || unsentImage(lines, i) {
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

// sendProofAfterRC answers the "/rc … send proof" ask, or a reply that
// listed its proof shots as bare paths, in idle tiles.
func sendProofAfterRC(sessions []*session.ExternalSession, done map[string]bool, now time.Time) {
	for _, e := range sessions {
		if e.Kind != session.KindTmux || e.Live == "" || e.Status == "busy" || e.Status == "waiting" {
			continue
		}
		step := rcProofStep(session.PaneScreen(e.Live))
		if step == "" {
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
			_ = session.PressKeys(e.Live, "send proof")
			setRCProofTries(e.Live, -1, now)
			logEvent("daemon: %s: Remote Control on, typed \"send proof\" for the reply's ask", e.Name)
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
			setRCProofTries(e.Live, n+1, now)
			logEvent("daemon: %s: reply asks for /rc and \"send proof\", typed /remote-control", e.Name)
		}
	}
}
