package whatsapp

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

func TestForMe(t *testing.T) {
	me := types.NewJID("919800000001", types.DefaultUserServer)
	lid := types.NewJID("55501", types.HiddenUserServer)
	ci := func(mentions []string, participant string) *waE2E.ContextInfo {
		c := &waE2E.ContextInfo{MentionedJID: mentions}
		if participant != "" {
			c.Participant = proto.String(participant)
		}
		return c
	}
	cases := []struct {
		name string
		ci   *waE2E.ContextInfo
		want bool
	}{
		{"no context", nil, false},
		{"tagged by phone", ci([]string{"919800000001@s.whatsapp.net"}, ""), true},
		{"tagged by LID", ci([]string{"55501@lid"}, ""), true},
		{"someone else tagged", ci([]string{"919800000002@s.whatsapp.net"}, ""), false},
		{"reply to my message", ci(nil, "919800000001:3@s.whatsapp.net"), true},
		{"reply to someone else", ci(nil, "919800000009@s.whatsapp.net"), false},
	}
	for _, c := range cases {
		if got := forMe(c.ci, me, lid); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}

// A direct message in a linked chat goes: Claude writes → draft "ready";
// Claude's NONE drops it (one Sonnet decides, no local pre-check). History, own messages and unlinked chats get nothing.
func TestDraftFlow(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CLAUDE_SQUAD_HOME", home)
	_ = os.MkdirAll(Dir(), 0o700)
	project := t.TempDir()

	autoQuiet = 0
	answer := filepath.Join(t.TempDir(), "answer")
	_ = os.WriteFile(answer, []byte("Open Settings and press Save again.\n"), 0o600)
	fake := filepath.Join(t.TempDir(), "claude")
	_ = os.WriteFile(fake, []byte("#!/bin/sh\ncat "+answer+"\n"), 0o755)

	client := types.NewJID("919811111111", types.DefaultUserServer)
	_ = SetLink(Link{JID: client.String(), Name: "Client A", Project: project})
	r := &Runner{Log: t.Logf, Claude: fake, connectedAt: time.Now().Add(-time.Minute)}

	msg := func(id string, chat types.JID, fromMe bool, at time.Time) *events.Message {
		return &events.Message{
			Info:    types.MessageInfo{MessageSource: types.MessageSource{Chat: chat, Sender: chat, IsFromMe: fromMe}, ID: id, PushName: "A", Timestamp: at},
			Message: &waE2E.Message{Conversation: proto.String("Save button does nothing on the invoice page")},
		}
	}
	r.onMessage(nil, msg("old", client, false, time.Now().Add(-time.Hour)))                                  // history
	r.onMessage(nil, msg("mine", client, true, time.Now()))                                                  // own
	r.onMessage(nil, msg("other", types.NewJID("919822222222", types.DefaultUserServer), false, time.Now())) // not linked
	r.onMessage(nil, msg("q1", client, false, time.Now()))

	waitState := func(id, want string) Draft {
		for i := 0; i < 50; i++ {
			for _, d := range ReadDrafts() {
				if d.ID == id && d.State == want {
					return d
				}
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatalf("%s never reached %s: %+v", id, want, ReadDrafts())
		return Draft{}
	}
	d := waitState("q1", "ready")
	if d.Reply != "Open Settings and press Save again." {
		t.Errorf("reply %q", d.Reply)
	}
	if n := len(ReadDrafts()); n != 1 {
		t.Errorf("history, own and unlinked messages made drafts: %d drafts", n)
	}

	_ = os.WriteFile(answer, []byte("NONE\n"), 0o600)
	r.onMessage(nil, msg("chat", client, false, time.Now()))
	waitState("chat", "dropped")
}

// A direct chat WhatsApp sends under the person's LID still finds the link
// saved under their phone number (Pradip, 2026-12-14).
func TestFindLinkByLID(t *testing.T) {
	links := []Link{{JID: "919284217216@s.whatsapp.net", Project: "/p", Mode: "auto"}}
	info := types.MessageInfo{MessageSource: types.MessageSource{Chat: types.NewJID("123456789", types.HiddenUserServer),
		SenderAlt: types.JID{User: "919284217216", Device: 12, Server: types.DefaultUserServer}}}
	if _, ok := findLink(links, info, "919284217216@s.whatsapp.net"); !ok {
		t.Error("LID chat not matched by its stored key")
	}
	info.SenderAlt = types.JID{}
	if _, ok := findLink(links, info, "919284217216@s.whatsapp.net"); !ok {
		t.Error("no SenderAlt: not matched by key")
	}
}

// TestPausedSkipsSonnet: "■ stop auto" also stops the Sonnet calls, so a
// paused WhatsApp spends nothing of the Claude plan.
func TestPausedSkipsSonnet(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
	called := filepath.Join(t.TempDir(), "called")
	fake := filepath.Join(t.TempDir(), "claude")
	_ = os.WriteFile(fake, []byte("#!/bin/sh\ntouch "+called+"\necho NONE\n"), 0o755)
	if err := PauseAll(); err != nil {
		t.Fatal(err)
	}
	r := &Runner{Log: t.Logf, Claude: fake}
	d := Draft{ID: "p1", Chat: "Client", Message: "hello?", Project: t.TempDir(), At: time.Now(), State: "writing"}
	addDraft(d)
	r.writeDraft(d)
	if _, err := os.Stat(called); err == nil {
		t.Fatal("Claude was called while paused")
	}
	for _, x := range ReadDrafts() {
		if x.ID == "p1" && x.State != "dropped" {
			t.Fatalf("draft state %q, want dropped", x.State)
		}
	}
	if err := ResumeAll(); err != nil {
		t.Fatal(err)
	}
	r.writeDraft(Draft{ID: "p2", Chat: "Client", Message: "hello?", Project: t.TempDir(), At: time.Now(), State: "writing"})
	if _, err := os.Stat(called); err != nil {
		t.Fatal("Claude not called after resume")
	}
}
