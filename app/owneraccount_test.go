package app

import (
	"strings"
	"testing"
	"time"
)

// Claude's two account questions after a switch, as a tile shows them
// (screenshots, 2026-12-08), answered the way the user did by hand.
func TestOwnerDialogKeys(t *testing.T) {
	owner := strings.Join([]string{
		":: This session belongs to another account, so nothing was sent. Send a message to choose which account to use.",
		"",
		"❯ continue",
		"",
		"────────────────────────────",
		" This session belongs to another account",
		"",
		" Started as    pradip@practicestacks.in",
		" Logged in as  support@practicestacks.in",
		"",
		" ❯ Exit Claude Code",
		"   Change login",
		"   Copy to support@practicestacks.in and continue",
		"   Continue, and don't ask again for pradip@practicestacks.in",
		"   → support@practicestacks.in",
		"",
		" Enter to confirm · n to exit",
		"──────────────── 🟢 practice-stack-#3717 ─",
	}, "\n")
	copyQ := strings.Join([]string{
		" Copy this session to support@practicestacks.in?",
		"",
		" Continuing this conversation in a new account shares its history, including the files that Claude read, with that account.",
		"",
		"   Continue",
		" ❯ Go Back",
		"",
		" Enter to confirm · n to cancel",
		"──────────────── 🟢 practice-stack-#3717 ─",
	}, "\n")
	limitMenu := strings.Join([]string{
		"❯ /rate-limit-options",
		"",
		"────────────────────────────",
		" What do you want to do?",
		"",
		" ❯ 1. Stop and wait for limit to reset",
		"   2. Wait here, then continue automatically at 10:20pm",
		"   3. Switch to usage credits",
		"   4. Upgrade your plan",
		"",
		" Enter to confirm · n to cancel",
		" Work on GitHub issue #3730 in Navibyte-Innovations-Pvt-Ltd/pr… ─",
	}, "\n")
	desktop := strings.Replace(copyQ, "support@practicestacks.in?", "Claude Desktop?", 1)
	notice := ":: This session belongs to another account, so nothing was sent. Send a message to choose which account to use.\n\n❯ \n"
	answered := owner + "\n\n:: Copied to support@practicestacks.in. The original stays with pradip@practicestacks.in.\n\n❯ continue\n"

	cases := []struct {
		name, screen, choice string
		keys                 []string
	}{
		{"owner question: copy and continue", owner, "Copy to support@practicestacks.in and continue", []string{"Down", "Down", "Enter"}},
		{"copy question: continue", copyQ, "Continue", []string{"Up", "Enter"}},
		{"already on the option", strings.Replace(strings.Replace(owner, " ❯ Exit", "   Exit", 1), "   Copy to", " ❯ Copy to", 1), "Copy to support@practicestacks.in and continue", []string{"Enter"}},
		{"usage-limit menu: wait, never pay", limitMenu, "Wait here, then continue automatically at 10:20pm", []string{"Down", "Enter"}},
		{"Claude Desktop copy is not this", desktop, "", nil},
		{"notice only, no question", notice, "", nil},
		{"question answered and gone", answered, "", nil},
	}
	for _, c := range cases {
		keys, choice := ownerDialogKeys(c.screen)
		if strings.Join(keys, ",") != strings.Join(c.keys, ",") || choice != c.choice {
			t.Errorf("%s: got %v %q, want %v %q", c.name, keys, choice, c.keys, c.choice)
		}
	}
}

func TestOwnerResend(t *testing.T) {
	notice := "∷ This session belongs to another account, so nothing was\n  sent. Send a message to choose which account to use." // wrapped by Claude
	limited := "● Skill(prepare)\n  Loaded skill\n  ⎿ You've hit your 5-hour limit · resets 10:20pm\n\n❯ /remote-control\n\n" + notice + "\n\n❯ Once fixed, resend your message"
	cases := []struct{ name, screen, want string }{
		{"limited, cs's command refused: continue", limited, "continue"},
		{"user's message refused: sent again", "● Read 2 files\n\n❯ continue\n\n:: Remote Control disconnected\n" + notice + "\n\n❯ ", "continue"},
		{"user's own words refused: those words", "● done\n\n❯ fix the header too\n\n" + notice + "\n❯ ", "fix the header too"},
		{"idle, only a command refused: nothing", "● done\n\n❯ /remote-control\n\n" + notice + "\n❯ ", ""},
		{"Claude worked since: nothing", limited + "\n● Bash(ls)", ""},
		{"no notice: nothing", "⚠ Usage limit reached\n❯ ", ""},
	}
	for _, c := range cases {
		if got := ownerResend(c.screen); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestOwnerNoticeLast(t *testing.T) {
	n := "∷ This session belongs to another account, so nothing was\n  sent. Send a message to choose which account to use."
	if !ownerNoticeLast("⏺ Bash(ls)\n∷ Remote Control disconnected\n" + n + "\n❯ Once fixed, resend your message") {
		t.Error("notice after Claude's last step: want true")
	}
	if ownerNoticeLast(n + "\n⏺ Done.") {
		t.Error("Claude answered after the notice: want false")
	}
}

func TestDialogSettled(t *testing.T) {
	dialogSeen = map[string]seenDialog{}
	t0 := time.Unix(1000, 0)
	// The user is at these tiles: the full 3s wait applies.
	for _, n := range []string{"t", "l"} {
		noteUserKey(n, t0)
	}
	copyKeys := []string{"Down", "Down", "Enter"}
	copyChoice := "Copy to a@b.in and continue"
	if dialogSettled("t", copyKeys, copyChoice, t0) {
		t.Fatal("answered the moment it opened")
	}
	if dialogSettled("t", copyKeys, copyChoice, t0.Add(2*time.Second)) {
		t.Fatal("answered before it sat still")
	}
	// The user pressed Down: fewer keys left, the wait starts again.
	moved := []string{"Down", "Enter"}
	if dialogSettled("t", moved, copyChoice, t0.Add(5*time.Second)) {
		t.Fatal("answered while the user was moving")
	}
	if !dialogSettled("t", moved, copyChoice, t0.Add(9*time.Second)) {
		t.Fatal("never answered a question left alone")
	}
	limit := "Wait here, then continue automatically"
	dialogSeen = map[string]seenDialog{}
	dialogSettled("l", []string{"Enter"}, limit, t0)
	if dialogSettled("l", []string{"Enter"}, limit, t0.Add(10*time.Second)) {
		t.Fatal("usage-limit menu answered before 45s")
	}
	if !dialogSettled("l", []string{"Enter"}, limit, t0.Add(46*time.Second)) {
		t.Fatal("usage-limit menu never answered")
	}
}

// #1306 (2026-12-09): the copy question with the tile's status lines under it
// stayed open; the footer was more than 6 lines from the bottom.
func TestOwnerDialogKeysUnderStatusLines(t *testing.T) {
	screen := strings.Join([]string{
		"❯ /remote-control",
		"",
		"❯ send prrof",
		"────────────────────────────────────────",
		"  Copy this session to support@practicestacks.in?",
		"",
		"  Continuing this conversation in a new account shares its history, including",
		"  the files that Claude read, with that account.",
		"",
		"    Continue",
		"  ❯ Go Back",
		"",
		"  Enter to confirm · n to cancel",
		"",
		"────────────────────── 🟢 stop-hook-feedback-prepare-app-#1306 ─",
		"",
		"  🟢 [CAVEMAN] #1306",
		"  ⏵⏵ auto mode on (shift+tab to cycle) · PR #1313 · esc to interrupt",
		"                                        ✔ Update installed · /restart to apply",
		"",
		"",
	}, "\n")
	keys, choice := ownerDialogKeys(screen)
	if choice != "Continue" || strings.Join(keys, ",") != "Up,Enter" {
		t.Fatalf("got %v %q", keys, choice)
	}
}

// Claude's Dec 2026 wording: lowercase footer, "Change login" and a
// two-line "don't ask again" option (user's screenshot, 13 Dec 13:07).
func TestOwnerDialogKeysLowercaseFooter(t *testing.T) {
	screen := `
 This session belongs to another account

 Started as    support@practicestacks.in
 Logged in as  pradip@practicestacks.in

   Exit Claude Code
   Change login
 ❯ Copy to pradip@practicestacks.in and continue
   Continue, and don't ask again for
   support@practicestacks.in → pradip@practicestacks.in

 enter to confirm · n to exit
 🟢 document-upload-verification-system-#3891
`
	keys, choice := ownerDialogKeys(screen)
	if strings.Join(keys, ",") != "Enter" || choice != "Copy to pradip@practicestacks.in and continue" {
		t.Fatalf("keys %v choice %q", keys, choice)
	}
	// Cursor on "Exit Claude Code": two Downs, never Enter on Exit.
	screen2 := strings.Replace(strings.Replace(screen, " ❯ Copy", "   Copy", 1), "   Exit Claude", " ❯ Exit Claude", 1)
	keys, _ = ownerDialogKeys(screen2)
	if strings.Join(keys, ",") != "Down,Down,Enter" {
		t.Fatalf("from Exit: %v", keys)
	}
}

// The notice wrapped after ", so" on a narrow tile (#3913, 13 Dec 00:08): cs
// must still send continue to open Claude's account question.
func TestOwnerResendWrappedNotice(t *testing.T) {
	screen := `● Done with the import.
     5. Your LAST message must be the whole closing reply.
∷ This session belongs to another account, so
  nothing was sent. Send a message to choose which
  account to use.
∷ Remote Control disconnected — signed-in claude.ai
  account or organization changed on this machine
───────────── 🟢 bulk-client-import-template-errors-#3913 ─
❯ Once fixed, resend your message
───────────────────────────────────────────────────────────
  ⚠ Usage limit reached · limit resets 2:20am ·
  clau.de/wrap-up`
	if got := ownerResend(screen); got != "continue" {
		t.Fatalf("ownerResend = %q, want continue", got)
	}
	if !ownerNoticeLast(screen) {
		t.Fatal("wrapped notice not seen")
	}
}

func TestOwnerNoticeWrapsAnywhere(t *testing.T) {
	for _, notice := range []string{
		"∷ This session belongs to another account,\n  so nothing was sent.",
		"∷ This session belongs to another\n  account, so nothing was sent.",
		"∷ This session belongs to another account, so nothing was sent.",
	} {
		screen := "● Done.\n" + notice + "\n❯ \n  ⚠ Usage limit reached · limit resets 2:20am"
		if !ownerNoticeLast(screen) {
			t.Errorf("notice not seen in %q", notice)
		}
		if got := ownerResend(screen); got != "continue" {
			t.Errorf("ownerResend(%q) = %q, want continue", notice, got)
		}
	}
	// A reply quoting the notice is not the notice.
	if ownerNoticeLast("● Fixed it.\n  cs now reads \"This session belongs to another account, so nothing was sent\"\n❯ ") {
		t.Error("quoted notice read as the notice")
	}
	if ownerNoticeLast("● Fixed it.\n  cs now reads “This session belongs to another account, so nothing was sent”\n❯ ") {
		t.Error("curly-quoted notice read as the notice")
	}
	// The account question itself (head alone) is not the notice.
	if ownerNoticeLast("● Done.\nThis session belongs to another account\n  1. Copy to x and continue") {
		t.Error("account question read as the notice")
	}
}

// Nobody typed into the tile: answered after 1s, not 3s (14 Dec 13:58).
func TestDialogSettledQuickWhenUserAway(t *testing.T) {
	dialogSeen = map[string]seenDialog{}
	t0 := time.Unix(5000, 0)
	keys, choice := []string{"Enter"}, "Continue"
	if dialogSettled("away", keys, choice, t0) {
		t.Fatal("answered the moment it opened")
	}
	if !dialogSettled("away", keys, choice, t0.Add(1100*time.Millisecond)) {
		t.Fatal("waited the full 3s with nobody at the tile")
	}
	// "continue" typed 3s before the question opened doesn't slow it.
	dialogSeen = map[string]seenDialog{}
	noteUserKey("typed", t0.Add(-3*time.Second))
	dialogSettled("typed", keys, choice, t0)
	if !dialogSettled("typed", keys, choice, t0.Add(1100*time.Millisecond)) {
		t.Fatal("a key from before the question kept the 3s wait")
	}
	// A key while the question is open: the full wait.
	dialogSeen = map[string]seenDialog{}
	dialogSettled("here", keys, choice, t0)
	noteUserKey("here", t0.Add(500*time.Millisecond))
	if dialogSettled("here", keys, choice, t0.Add(1100*time.Millisecond)) {
		t.Fatal("answered fast while the user was pressing keys in it")
	}
	if !dialogSettled("here", keys, choice, t0.Add(3100*time.Millisecond)) {
		t.Fatal("never answered after the user stopped")
	}
}

// A loaded Mac: the question cs just answered is still on screen after the
// 2s pause. It must not be answered again within 5s (keys would land in the
// next question).
func TestDialogNotAnsweredTwiceWhileRedrawing(t *testing.T) {
	dialogSeen, lastAnswer = map[string]seenDialog{}, map[string]seenDialog{}
	t0 := time.Unix(9000, 0)
	keys, choice := []string{"Down", "Down", "Enter"}, "Copy to a@b.in and continue"
	lastAnswer["slow"] = seenDialog{choice + "|" + strings.Join(keys, ","), t0}
	dialogSettled("slow", keys, choice, t0.Add(2*time.Second))
	if dialogSettled("slow", keys, choice, t0.Add(4*time.Second)) {
		t.Fatal("answered the same question again 2s after seeing it")
	}
	if !dialogSettled("slow", keys, choice, t0.Add(7100*time.Millisecond)) {
		t.Fatal("never answered a question that really came back")
	}
}

// A narrow tile wraps the options (#3831, 2026-12-16): cs joins the pieces
// and still picks "Copy to … and continue".
func TestOwnerDialogWrapped(t *testing.T) {
	screen := strings.Join([]string{
		"────────────────────────────────",
		"This session belongs to another account",
		"",
		"Started as    official@navibyte.in",
		"Logged in as  support@practicestacks.in",
		"",
		"❯ Exit Claude Code",
		"  Change login",
		"  Copy to support@practicestacks.in and",
		"  continue",
		"  Continue, and don't ask again for",
		"  official@navibyte.in →",
		"  support@practicestacks.in",
		"",
		"enter to confirm · n to exit",
		"🟢 test-deepsink-captcha-extension-cost-#3831",
	}, "\n")
	keys, choice := ownerDialogKeys(screen)
	if choice != "Copy to support@practicestacks.in and continue" {
		t.Fatalf("choice %q", choice)
	}
	if strings.Join(keys, " ") != "Down Down Enter" {
		t.Errorf("keys %v", keys)
	}
}

// The copy question's address wraps in a narrow tile too.
func TestCopyDialogWrapped(t *testing.T) {
	screen := strings.Join([]string{
		"Copy this session to",
		"support@practicestacks.in?",
		"Continuing this conversation copies its",
		"history, a new copy under this account.",
		"❯ Cancel",
		"  Continue",
		"",
		"enter to confirm · n to exit",
	}, "\n")
	keys, choice := ownerDialogKeys(screen)
	if choice != "Continue" || strings.Join(keys, " ") != "Down Enter" {
		t.Fatalf("choice %q keys %v", choice, keys)
	}
}

// An API error below the account notice (2.1.358 marks it "∷"): the chat went
// on and failed for another reason, so nothing is sent again for the account.
func TestOwnerNoticeThenAPIError(t *testing.T) {
	screen := "❯ fix the invoice total\n\n∷ This session belongs to another account, so nothing was sent.\n\n" +
		"∷ Copied to a@b.c.\n\n∷ API Error: The response stopped arriving.\n\n❯ Send a message to try again\n"
	if ownerNoticeLast(screen) {
		t.Error("the account notice still counts as last, above an API error")
	}
	if got := ownerResend(screen); got != "" {
		t.Errorf("ownerResend = %q, want none", got)
	}
}
