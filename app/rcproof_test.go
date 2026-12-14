package app

import (
	"strings"
	"testing"
	"time"
)

// The #1311 tile's screen (2026-12-10): Remote Control failed at start, so
// the reply asked the user to type /rc and say "send proof".
const rcAskScreen = `  I couldn't attach the screenshot here because Remote
  Control isn't connected.

  ⚠ Your action:
  1. Type /rc in this tile, then say "send proof", and
     I'll send the marked screenshots (this one plus the
     earlier three).
  2. Run /stage to pick up this change (3 files, not
     staged yet).

✻ Cooked for 4m 36s · done 8:01 AM
`

const rcInput = `
───────────────── 🟢 check-this-issue-and-properly-#1311 ─
❯ 
──────────────────────────────────────────────────────────
  ⏵⏵ auto mode on (shift+tab to cycle)
`

func TestRCProofStep(t *testing.T) {
	cases := []struct {
		name, screen, want string
	}{
		{"asked, nothing typed", rcAskScreen + rcInput, "rc"},
		{"typed, not on yet", rcAskScreen + "\n❯ /remote-control\n" + rcInput, "wait"},
		{"on: send proof", rcAskScreen + "\n❯ /remote-control\n\n  /remote-control is active · Continue here, on your\n  phone\n" + rcInput, "proof"},
		{"proof already sent", rcAskScreen + "\n❯ /remote-control\n\n  /remote-control is active\n\n❯ send proof\n\n⏺ Sending.\n" + rcInput, ""},
		{"user wrote after the ask", rcAskScreen + "\n❯ never mind\n" + rcInput, ""},
		{"no ask", "⏺ Done.\n\n  ⚠ Your action: none, safe to close this session.\n" + rcInput, ""},
		// A chat explaining the feature quotes the ask outside its action list.
		{"quoted in prose", "⏺ When a reply says type /rc in this tile, then say \"send proof\",\n  cs now does it.\n\n  ⚠ Your action: none, safe to close this session.\n" + rcInput, ""},
		{"no input box", rcAskScreen, ""},
		// The rule's own wording: backticks round /rc.
		{"backticks", "⏺ Done.\n\n  ⚠ Your action:\n  1. type `/rc` in this tile, then say \"send proof\"\n" + rcInput, "rc"},
		// #3911 (2026-12-14), a 59-column tile: "/rc" wrapped onto the
		// step's second line.
		{"/rc wrapped", "  ⚠ Your action:\n  1. Decide whether GST ARNs (GSTR-3B and similar) should\n     also fill in by themselves. That would be separate\n     work; for now only MCA SRNs fill in.\n  2. To show the inline before/after pictures here, type\n     /rc in this tile, then say \"send proof\".\n\n✻ Cooked for 1m 51s · done 4:53 PM\n" + rcInput, "rc"},
		// A 47-column tile: the step runs 4 lines, "send proof" on the last.
		{"4-line step", "  ⚠ Your action:\n  1. To show the inline before/after\n     pictures here, type /rc in this\n     tile, then say\n     \"send proof\".\n" + rcInput, "rc"},
		// "/rc" in the next step doesn't belong to this one.
		{"/rc in next step", "  ⚠ Your action:\n  1. Say \"send proof\" later.\n  2. Type /rc somewhere.\n" + rcInput, ""},
	}
	for _, c := range cases {
		if got := rcProofStep(c.screen); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

// The #3894 tile (2026-12-13): no /rc ask, the shots listed as bare paths,
// the long one wrapped before ".png".
const bareShotsScreen = `  Before: answer the cookie bar → popup gone for the day.
  After: popup stays → Open task → task opens.

  Proof (image cards not available in this session): before, then two after
  shots.

  /private/tmp/claude-501/s/832492825328/scratchpad/before.png

  /private/tmp/claude-501/s/832492825328/scratchpad/popup-first-card-highlighted
  .png

  ✅ Session done: committed, proof posted, guide unchanged.

  ⚠ Your action: none, safe to close this session.

✻ Churned for 7m 11s · done 1:41 PM
`

func TestRCProofBareShots(t *testing.T) {
	cases := []struct {
		name, screen, want string
	}{
		{"bare shot paths", bareShotsScreen + rcInput, "rc"},
		{"typed, not on yet", bareShotsScreen + "\n❯ /remote-control\n" + rcInput, "wait"},
		{"on: send proof", bareShotsScreen + "\n❯ /remote-control\n\n  /remote-control is active · Continue here\n" + rcInput, "proof"},
		{"user asked themselves", bareShotsScreen + "\n❯ /remote-control\n\n  /remote-control is active\n\n❯ rc done send proof\n\n⏺ Sending.\n" + rcInput, ""},
		{"path inside a sentence", "⏺ Saved the shot to /tmp/x/before.png for later.\n\n  ⚠ Your action: none.\n" + rcInput, ""},
		{"non-image path", "⏺ Steps are in\n  /private/tmp/claude-501/s/1/scratchpad/sarvam-key-setup.md\n" + rcInput, ""},
		{"tool output listing shots", "⏺ Bash(ls /tmp/x/*.png)\n  ⎿  /tmp/x/before.png\n     /tmp/x/after.png\n" + rcInput, ""},
		{"backticked path", "⏺ Proof:\n  `/tmp/x/after-highlighted.png`\n" + rcInput, "rc"},
	}
	for _, c := range cases {
		if got := rcProofStep(c.screen); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestRCProofDue(t *testing.T) {
	now := time.Now()
	if !rcProofDue("rc", 0, time.Time{}, now) {
		t.Error("first try should be due")
	}
	if rcProofDue("wait", 0, time.Time{}, now) {
		t.Error("a /remote-control typed by the user gets time to connect")
	}
	if rcProofDue("rc", 1, now.Add(-30*time.Second), now) {
		t.Error("retry before 90s")
	}
	if !rcProofDue("wait", 1, now.Add(-91*time.Second), now) {
		t.Error("retry after 90s")
	}
	if rcProofDue("rc", 3, now.Add(-time.Hour), now) {
		t.Error("gives up after 3 tries")
	}
}

// The cc_abhyaiska_i1338 tile at 14:02 (2026-12-13): proof already sent,
// cs typed /remote-control again, Claude opened its menu.
const rcMenuScreen = `⏺ Sent three images: the seat map page before and after (#1338).

  ⚠ Your action:
  1. Join Jyotsna's demo at 5 pm: https://meet.google.com/quv-saqp-yeg

✻ Sautéed for 9s · done 1:38 PM

❯ /remote-control
──────────────────────────────────────── 🟢 myabhyasika-in-seo-report-11-#1338 ─
────────────────────────────────────────
  Remote Control

  This session is available in the Claude mobile app and at https://claude.ai/code/session_01TQ.

    Disconnect this session
    Show QR code   Scan with your phone to open this session
  ❯ Continue

  ↑/↓ to navigate · enter to select · n to close
`

func TestRCMenu(t *testing.T) {
	if !rcMenuOpen(rcMenuScreen) {
		t.Error("menu not seen")
	}
	if got := rcProofStep(rcMenuScreen); got != "" {
		t.Errorf("proof already sent: step %q, want \"\" (just close the menu)", got)
	}
	// A real ask, and the menu opened because Remote Control was already on.
	withAsk := strings.Replace(rcMenuScreen, "⏺ Sent three images: the seat map page before and after (#1338).",
		"⏺ Done.\n\n  ⚠ Your action:\n  1. Type /rc in this tile, then say \"send proof\"", 1)
	if got := rcProofStep(withAsk); got != "proof" {
		t.Errorf("ask waiting: step %q, want proof", got)
	}
	if rcMenuOpen(rcAskScreen + rcInput) {
		t.Error("no menu on a plain screen")
	}
}

// The same tile a few seconds earlier: its last turn's tool output listed a
// .jpg path. cs read it as an unsent shot and typed /remote-control.
func TestRCProofIgnoresToolOutputPath(t *testing.T) {
	screen := "❯ send proof\n\n⏺ Bash(ls shots)\n  ⎿  seatmap-after-highlighted.png\n     /Users/x/.claude/projects/p/tool-results/blob-1.jpg\n  ⎿  Shell cwd was reset\n\n⏺ Sent three images.\n" + rcInput
	if got := rcProofStep(screen); got != "" {
		t.Errorf("got %q, want \"\"", got)
	}
}
