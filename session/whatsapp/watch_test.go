package whatsapp

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

const sagar = "919999900000@s.whatsapp.net"

func watchHome(t *testing.T) {
	t.Helper()
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
}

// A tile sends; the person answers twice. Unseen lists both until the tile
// reads the chat, so a draft written before the second one isn't sent.
func TestUnseenAfterSend(t *testing.T) {
	watchHome(t)
	now := time.Now()
	storeMessages(sagar, Record{ID: "a", At: now.Add(-time.Hour), From: "Sagar", Text: "old"})
	watchSent("cc_ps_3", "/repo", sagar, "Sagar", nil)
	if n := len(Unseen("cc_ps_3", sagar)); n != 0 {
		t.Fatalf("old message counted as new: %d", n)
	}
	storeMessages(sagar,
		Record{ID: "b", At: now.Add(time.Second), From: "Sagar", Text: "Its sorted now"},
		Record{ID: "c", At: now.Add(5 * time.Second), From: "Sagar", Text: "Kal afternoon me it started working agn"})
	if n := len(Unseen("cc_ps_3", sagar)); n != 2 {
		t.Fatalf("unseen = %d, want 2", n)
	}
	if n := len(Unseen("cc_other", sagar)); n != 0 {
		t.Fatalf("another tile is not guarded: %d", n)
	}
	MarkSeen("cc_ps_3", sagar)
	if n := len(Unseen("cc_ps_3", sagar)); n != 0 {
		t.Fatalf("after read: %d", n)
	}
}

// Both messages reach the tile in one note; a closed tile gets a draft.
func TestDeliverReplies(t *testing.T) {
	watchHome(t)
	watchSent("cc_ps_3", "/repo", sagar, "Xlrate", nil)
	now := time.Now()
	storeMessages(sagar,
		Record{ID: "b", At: now.Add(time.Second), From: "Sagar", Text: "Its sorted now"},
		Record{ID: "c", At: now.Add(2 * time.Second), From: "Sagar", Text: "Kal afternoon me"})
	var got []string
	old := typeInto
	defer func() { typeInto = old }()
	typeInto = func(tile, text string) error { got = append(got, tile+"|"+text); return nil }
	r := &Runner{Log: func(string, ...any) {}}
	r.deliverReplies(sagar)
	if len(got) != 1 || !strings.Contains(got[0], "cc_ps_3|") || !strings.Contains(got[0], "2 new message(s)") || !strings.Contains(got[0], "cs whatsapp read "+sagar+" ") {
		t.Fatalf("note = %q", got)
	}
	// The sender's words never go into the prompt (prompt injection).
	if strings.Contains(got[0], "Its sorted now") {
		t.Fatalf("message text pasted into the tile: %q", got[0])
	}
	r.deliverReplies(sagar) // nothing new: no second note
	if len(got) != 1 {
		t.Fatalf("delivered twice")
	}
	storeMessages(sagar, Record{ID: "d", At: now.Add(3 * time.Second), From: "Sagar", Text: "thanks"})
	typeInto = func(string, string) error { return errors.New("no tile") }
	r.Claude = "/nonexistent-claude"
	r.deliverReplies(sagar)
	found := false
	for _, d := range ReadDrafts() {
		if d.ID == "d" && d.Project == "/repo" {
			found = true
		}
	}
	if !found {
		t.Fatalf("closed tile: no draft in the WhatsApp window")
	}
}

func TestUnwatch(t *testing.T) {
	watchHome(t)
	watchSent("cc_a", "/r", sagar, "Sagar", nil)
	watchSent("cc_a", "/r", "120@g.us", "Group", nil)
	watchSent("cc_b", "/r", "919000000000@s.whatsapp.net", "Other", nil)
	if n := Unwatch(sagar, ""); n != 1 {
		t.Fatalf("unwatch chat = %d", n)
	}
	if n := Unwatch("", "cc_a"); n != 1 {
		t.Fatalf("unwatch tile = %d", n)
	}
	if len(ReadWatches()) != 1 {
		t.Fatalf("left %v", ReadWatches())
	}
}

// A chat name set by group members never reaches the command line.
func TestReplyNoteHasNoName(t *testing.T) {
	watchHome(t)
	evil := "120363000000000001@g.us"
	watchSent("cc_ps_3", "/repo", evil, "x$(touch /tmp/pwn)`id`", nil)
	storeMessages(evil, Record{ID: "z", At: time.Now().Add(time.Second), From: "A", Text: "hi"})
	var got string
	old := typeInto
	defer func() { typeInto = old }()
	typeInto = func(_, text string) error { got = text; return nil }
	(&Runner{Log: func(string, ...any) {}}).deliverReplies(evil)
	if strings.ContainsAny(got, "$`") || !strings.Contains(got, evil) {
		t.Fatalf("note = %q", got)
	}
	if safeJID.MatchString("1@g.us;rm -rf ~") {
		t.Fatal("unsafe id accepted")
	}
}
