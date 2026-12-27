package whatsapp

import (
	"strings"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

// You delete or edit cs's reply on the phone: the review gets what the AI
// wrote and what you sent instead.
func TestCorrectionsOnPhone(t *testing.T) {
	project, now := reviewHome(t)
	r := &Runner{Log: func(string, ...any) {}}
	cust := types.NewJID("919000000001", types.DefaultUserServer)
	key := cust.String()
	at := now.Add(-3 * time.Hour)
	q := "library ka logo kaise change kare website par"
	reply := func(id, sent string, at time.Time) {
		addDraft(Draft{ID: id, JID: key, Key: key, Chat: "Test", Project: project, Message: q, Reply: "wrong " + id, State: "auto", Kind: "ANSWER", At: at, SentID: sent})
		storeMessages(key, Record{ID: sent, At: at.Add(time.Minute), FromMe: true, ByCS: true, Text: "wrong " + id})
	}
	change := func(id string, typ waE2E.ProtocolMessage_Type, text string, at time.Time, fromMe bool) bool {
		p := &waE2E.ProtocolMessage{Type: typ.Enum(), Key: &waCommon.MessageKey{ID: proto.String(id)}}
		if text != "" {
			p.EditedMessage = &waE2E.Message{Conversation: proto.String(text)}
		}
		return r.onOwnChange(nil, &events.Message{Info: types.MessageInfo{MessageSource: types.MessageSource{Chat: cust, Sender: cust, IsFromMe: fromMe}, ID: "p" + id, Timestamp: at},
			Message: &waE2E.Message{ProtocolMessage: p}})
	}
	find := func(id string) Draft {
		for _, d := range ReadDrafts() {
			if d.ID == id {
				return d
			}
		}
		return Draft{}
	}

	reply("a", "m1", at)
	CacheSave(project, q, "wrong a", "ANSWER", true)
	if got, _ := CacheLookup(project, q); got == "" {
		t.Fatal("setup: the answer was not saved")
	}
	if change("m1", waE2E.ProtocolMessage_REVOKE, "", at.Add(2*time.Minute), false) || find("a").State != "auto" {
		t.Fatal("the client's own delete counted as yours")
	}
	if !change("m1", waE2E.ProtocolMessage_REVOKE, "", at.Add(5*time.Minute), true) {
		t.Fatal("your delete was not seen")
	}
	storeMessages(key, Record{ID: "h1", At: at.Add(6 * time.Minute), FromMe: true, Text: "Settings madhe Logo dabaa"},
		Record{ID: "h2", At: at.Add(2 * time.Hour), FromMe: true, Text: "something else later"})
	if d := find("a"); d.State != "undone" || !deletedReply("a") {
		t.Fatalf("draft after the delete: %+v", d)
	}
	if got, _ := CacheLookup(project, q); got != "" {
		t.Errorf("the deleted answer would be given again: %q", got)
	}
	for _, m := range ReadMessages(key) {
		if m.ID == "m1" && m.Text != deletedText {
			t.Errorf("history still says it: %q", m.Text)
		}
	}

	reply("b", "m2", at.Add(150*time.Minute))
	change("m2", waE2E.ProtocolMessage_MESSAGE_EDIT, "right b", at.Add(152*time.Minute), true)
	if d := find("b"); d.Wrote != "wrong b" || d.Reply != "right b" || d.State != "auto" {
		t.Fatalf("draft after the edit: %+v", d)
	}

	cases, _ := reviewCases(project, now.Add(-reviewWindow), now)
	if len(cases) != 2 {
		t.Fatalf("cases: %+v", cases)
	}
	if c := cases[0]; c.Answered != "wrong a" || c.Instead != "Settings madhe Logo dabaa" || !c.bad {
		t.Errorf("deleted and retyped: %+v", c)
	}
	if c := cases[1]; c.Answered != "wrong b" || c.Instead != "right b" || !c.bad {
		t.Errorf("edited: %+v", c)
	}
}

// A message cs sent with no draft (campaign) is captured too; yours is not.
func TestCorrectionWithoutDraft(t *testing.T) {
	project, now := reviewHome(t)
	r := &Runner{Log: func(string, ...any) {}}
	key := "919000000002@s.whatsapp.net"
	_ = SetLink(Link{JID: key, Name: "Test", Project: project, Mode: "auto"})
	storeMessages(key, Record{ID: "c0", At: now.Add(-2 * time.Hour), Text: "price?"},
		Record{ID: "c1", At: now.Add(-time.Hour), FromMe: true, ByCS: true, Text: "bad pitch"},
		Record{ID: "h", At: now.Add(-50 * time.Minute), FromMe: true, Text: "typed by hand"})
	r.corrected(key, "h", "", deletedForAll, now)
	if n := len(ReadDrafts()); n != 0 {
		t.Fatalf("your own message became a case (%d)", n)
	}
	r.corrected(key, "c1", "", deletedForMe, now)
	d := ReadDrafts()
	if len(d) != 1 || d[0].State != "undone" || d[0].Message != "price?" || !strings.Contains(d[0].Note, "only on your side") {
		t.Fatalf("drafts: %+v", d)
	}
	for _, m := range ReadMessages(key) {
		if m.ID == "c1" && m.Text != "bad pitch" {
			t.Error("the client still sees it, the history must too")
		}
	}
}
