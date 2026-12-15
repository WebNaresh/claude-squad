package whatsapp

import (
	"os"
	"testing"
	"time"
)

func TestLimitFailReset(t *testing.T) {
	at := time.Date(2026, 12, 15, 18, 38, 0, 0, ist)
	r, ok := limitFailReset("Claude: You've hit your 5-hour limit · resets 10:10pm (Asia/Calcutta)", at)
	if !ok || r.Hour() != 22 || r.Minute() != 10 || r.Day() != 15 {
		t.Errorf("got %v %v", r, ok)
	}
	r, _ = limitFailReset("resets 2am", time.Date(2026, 12, 15, 23, 0, 0, 0, ist))
	if r.Day() != 16 || r.Hour() != 2 {
		t.Errorf("next day: %v", r)
	}
}

// The #3 case (Ayush, 18:38): the draft failed on the limit; on the next
// look cs answers the chat again, once; a chat the developer answered is
// dropped instead.
func TestRetryLimitFailed(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
	now := time.Now()
	ayush, other := "918262900150@s.whatsapp.net", "919800000003@s.whatsapp.net"
	addDraft(Draft{ID: "a1", Key: ayush, Chat: "Ayush", At: now.Add(-time.Hour), State: "failed", Note: "Claude: You've hit your 5-hour limit · resets 10:10pm (Asia/Calcutta)"})
	addDraft(Draft{ID: "b1", Key: other, Chat: "Other", At: now.Add(-time.Hour), State: "failed", Note: "Claude: You've hit your 5-hour limit"})
	addDraft(Draft{ID: "c1", Key: "x@s.whatsapp.net", At: now.Add(-time.Hour), State: "failed", Note: "cs restarted while writing"})
	storeMessages(other, Record{ID: "m", At: now.Add(-30 * time.Minute), FromMe: true, Text: "answered by hand"})
	var asked []string
	old, oldAcct := answerAgainFn, claudeAccount
	answerAgainFn = func(_ *Runner, key string) { asked = append(asked, key) }
	claudeAccount = func() string { return "acct1" }
	t.Cleanup(func() { answerAgainFn, claudeAccount = old, oldAcct })
	r := &Runner{}
	r.retryLimitFailed(now)
	if len(asked) != 1 || asked[0] != ayush {
		t.Fatalf("asked %v, want only Ayush", asked)
	}
	for _, d := range ReadDrafts() {
		if d.ID == "b1" && d.State != "dropped" {
			t.Error("answered-by-hand chat must be dropped")
		}
		if d.ID == "a1" && d.State != "dropped" {
			t.Error("retried draft must leave the failed state (else retried forever)")
		}
	}
	// a later failure on the limit; account switch → answered at once
	addDraft(Draft{ID: "a2", Key: ayush, Chat: "Ayush", At: now, State: "failed", Note: "Claude: You've hit your 5-hour limit · resets 10:10pm"})
	r.retryLimitFailed(now.Add(time.Minute))
	if len(asked) != 1 {
		t.Fatalf("no trigger yet, asked %v", asked)
	}
	claudeAccount = func() string { return "acct2" }
	r.retryLimitFailed(now.Add(2 * time.Minute))
	if len(asked) != 2 {
		t.Errorf("account switch should answer again, asked %v", asked)
	}
}

func TestLeaky(t *testing.T) {
	for text, bad := range map[string]bool{
		"sir, check kiya: face attendance bhi hai 👍 eSSL face machine pe chalta hai": false,
		"sir, DATABASE_URL=postgres://u:p@host/db":                                   true,
		"sir key hai sk-ant-api03-abcdefghijklmnop":                                  true,
		"dekhiye apps/abhyasika-web/lib/biometric/machines.ts mein":                  true,
		"FACT: Attendance: face scan on AiFace models":                               false,
	} {
		if (leaky(text) != "") != bad {
			t.Errorf("leaky(%q) = %q", text, leaky(text))
		}
	}
}

func TestHotTurn(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
	now := time.Now()
	for msg, want := range map[string]bool{"What is the per month cost": true, "1 years ka??": true, "plan kasa hai": true, "Hello": false} {
		if hotTurn(Draft{Key: "91999@s.whatsapp.net", Message: msg, At: now}) != want {
			t.Errorf("%q: want %v", msg, want)
		}
	}
	storeMessages("91888@s.whatsapp.net", Record{ID: "x1", At: now.Add(-2 * time.Minute), FromMe: true, Text: "how many seats"})
	if !hotTurn(Draft{Key: "91888@s.whatsapp.net", Message: "Approx 200", At: now}) {
		t.Error("live chat should be fast")
	}
}
