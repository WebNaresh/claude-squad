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

func resetTeamCache() {
	teamCache.Lock()
	teamCache.users, teamCache.at = nil, time.Time{}
	teamCache.Unlock()
}

// "Joshi Shukla and Associates X PracticeStack": a client asks without
// tagging anyone; a teammate only says "Yes Sir". The client's message is
// answered after the teammate's grace; a teammate's own message is not; a
// team group and a group cs linked on its own still need a tag.
func TestClientGroupAnsweredWithoutTag(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
	resetTeamCache()
	defer resetTeamCache()
	_ = SetAutoMode("on")
	old := groupGrace
	groupGrace = 300 * time.Millisecond
	defer func() { groupGrace = old }()

	team := "120363399468637296@g.us"
	_ = SetLink(Link{JID: team, Name: "PracticeStacks Team", Group: true, Project: t.TempDir(), Mode: "auto", Team: true})
	storeMessages(team, Record{ID: "t1", At: time.Now().Add(-time.Hour), From: "Prajakta", Sender: "4067535360232@lid", Text: "ok"})

	project := t.TempDir()
	_ = os.MkdirAll(filepath.Join(project, "docs"), 0o700)
	_ = os.WriteFile(filepath.Join(project, SupportDoc), []byte("practice stack\n"), 0o600)
	client := "120363415304409627@g.us"
	_ = SetLink(Link{JID: client, Name: "Joshi Shukla and Associates X PracticeStack", Group: true, Project: project, Mode: "auto"})
	selfLinked := "120363407413121288@g.us"
	_ = SetLink(Link{JID: selfLinked, Name: "OpenPlay", Group: true, Project: project, Mode: "auto", Auto: true})

	fake := filepath.Join(t.TempDir(), "claude")
	_ = os.WriteFile(fake, []byte("#!/bin/sh\necho 'ANSWER\nREPLY: haan sir'\n"), 0o755)
	r := &Runner{Log: t.Logf, Claude: fake, connectedAt: time.Now().Add(-time.Minute)}
	send := func(chat, sender, id, text string) {
		g, _ := types.ParseJID(chat)
		s, _ := types.ParseJID(sender)
		r.onMessage(nil, &events.Message{
			Info:    types.MessageInfo{MessageSource: types.MessageSource{Chat: g, Sender: s, IsGroup: true}, ID: id, Timestamp: time.Now(), PushName: "x"},
			Message: &waE2E.Message{Conversation: proto.String(text)},
		})
	}
	send(client, "4067535360232@lid", "p1", "Yes Sir")           // teammate: not answered
	send(team, "135540645081092@lid", "s1", "Lets discuss")      // team group, no tag
	send(selfLinked, "999@lid", "o1", "anyone playing tonight?") // cs linked it on a tag: no tag now
	send(client, "244680008667359@lid", "k1", "How can I add one contact for all employees?")
	if len(ReadDrafts()) != 0 {
		t.Fatalf("answered before the teammate's grace: %+v", ReadDrafts())
	}
	var ds []Draft
	for end := time.Now().Add(8 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if ds = ReadDrafts(); len(ds) > 0 && ds[0].State != "writing" {
			break
		}
	}
	if len(ds) != 1 || ds[0].JID != client || ds[0].Message != "How can I add one contact for all employees?" {
		t.Fatalf("want one reply for the client's question, got %+v", ds)
	}
}

// A photo that tags the developer (Kolte group, 14 Dec 17:36) is seen: its
// caption is the text and its mention counts; a voice note waits for text.
func TestPhotoWithTagIsSeen(t *testing.T) {
	me := types.NewJID("919370928324", types.DefaultUserServer)
	m := &waE2E.Message{ImageMessage: &waE2E.ImageMessage{
		Caption:     proto.String("@919370928324 kindly check the services created"),
		ContextInfo: &waE2E.ContextInfo{MentionedJID: []string{me.String()}},
	}}
	if !forMe(msgContext(m), me, types.JID{}) {
		t.Fatal("tag on a photo not seen")
	}
	if got := incomingText(m); got != "[photo] @919370928324 kindly check the services created" {
		t.Fatalf("text %q", got)
	}
	if got := incomingText(&waE2E.Message{AudioMessage: &waE2E.AudioMessage{}}); got != "" {
		t.Fatalf("voice note answered before its transcript: %q", got)
	}
}

// A voice note in a linked chat is answered once its transcript is ready.
func TestVoiceNoteAnsweredAfterTranscript(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
	_ = SetAutoMode("on")
	c := types.NewJID("917890594600", types.DefaultUserServer)
	project := t.TempDir()
	_ = SetLink(Link{JID: c.String(), Name: "Income N Filing", Project: project, Mode: "auto"})
	fake := filepath.Join(t.TempDir(), "claude")
	_ = os.WriteFile(fake, []byte("#!/bin/sh\necho 'DRAFT\nREPLY: check karke batata hun'\n"), 0o755)
	r := &Runner{Log: t.Logf, Claude: fake, connectedAt: time.Now().Add(-time.Minute)}
	r.onMessage(nil, &events.Message{
		Info:    types.MessageInfo{MessageSource: types.MessageSource{Chat: c, Sender: c}, ID: "v1", Timestamp: time.Now()},
		Message: &waE2E.Message{AudioMessage: &waE2E.AudioMessage{PTT: proto.Bool(true)}},
	})
	time.Sleep(300 * time.Millisecond)
	if len(ReadDrafts()) != 0 {
		t.Fatal("answered before the transcript")
	}
	r.voiceTranscribed(nil, "v1", "blog mail kaise jata hai sabko?")
	var ds []Draft
	for end := time.Now().Add(8 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if ds = ReadDrafts(); len(ds) == 1 && ds[0].State != "writing" {
			break
		}
	}
	if len(ds) != 1 || ds[0].Message != "[voice note] blog mail kaise jata hai sabko?" {
		t.Fatalf("voice note not answered: %+v", ds)
	}
}
