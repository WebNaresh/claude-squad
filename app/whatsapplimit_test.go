package app

import (
	"claude-squad/session"
	"claude-squad/session/whatsapp"
	"path/filepath"
	"testing"
	"time"
)

// WhatsApp's own Claude call hitting the limit starts the account switch on
// the next limit check, counted against the account it was hit on.
func TestWhatsAppLimitStartsSwitch(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CLAUDE_SQUAD_HOME", filepath.Join(home, "cs"))
	t.Setenv("HOME", home)
	limitOwner = map[string]string{}
	chromeReset = func(string) string { return "" }
	useAccount = func(string) error { return nil }
	defer func() { useAccount = session.UseAccount; takeWhatsAppLimits = whatsapp.TakeClaudeLimits }()

	setCurrent(t, home, "B") // switched since; the limit was A's
	at := time.Now().Add(time.Hour).Truncate(time.Minute)
	takeWhatsAppLimits = func() []whatsapp.ClaudeLimit { return []whatsapp.ClaudeLimit{{At: at, Account: "A"}} }
	done := map[string]bool{}
	switchOnWhatsAppLimits(done, time.Now())
	gk := "acct|" + at.Format(time.RFC3339)
	if !done[gk] {
		t.Fatal("no switch attempted")
	}
	if limitOwner[gk] != "A" {
		t.Fatalf("owner = %q, want A", limitOwner[gk])
	}
	if done[gk+"|ok"] {
		t.Fatal("switched away from B on A's limit")
	}
}
