package whatsapp

import (
	"os"
	"path/filepath"
	"strings"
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
	// a client asking a teammate by tag: theirs to answer (Kolte → Prajakta, 2026-12-15)
	g, _ := types.ParseJID(client)
	k, _ := types.ParseJID("244680008667359@lid")
	r.onMessage(nil, &events.Message{
		Info: types.MessageInfo{MessageSource: types.MessageSource{Chat: g, Sender: k, IsGroup: true}, ID: "k0", Timestamp: time.Now(), PushName: "x"},
		Message: &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String("@4067535360232 Ma'am, kindly schedule a meeting at 4 pm"),
			ContextInfo: &waE2E.ContextInfo{MentionedJID: []string{"4067535360232@lid"}}}},
	})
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

// A reply using a word from the playbook's never-say line is held.
func TestNeverSayHoldsReply(t *testing.T) {
	project := t.TempDir()
	_ = os.MkdirAll(filepath.Join(project, "docs"), 0o700)
	_ = os.WriteFile(filepath.Join(project, SupportDoc), []byte("never-say: whatsapp web, scan qr, ban\n"), 0o600)
	if neverSaid("sir open WhatsApp Web and link it", project) == "" {
		t.Fatal("never-say word sent")
	}
	if neverSaid("sir Banner change kar dijiye", project) != "" {
		t.Fatal("part of a word matched")
	}
	if neverSaid("sir sidebar me Link your WhatsApp dabaiye", project) != "" {
		t.Fatal("clean reply held")
	}
}

// A client's untagged group message that was waiting out the teammates'
// grace when the runner restarted (a rebuild) is answered on reconnect;
// a teammate's message, a team group and an untagged plain group are not
// (Olivia in Income N Filing, 2026-12-15 11:10).
func TestResumeClientGroup(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
	resetTeamCache()
	defer resetTeamCache()
	autoQuiet = 0
	old := groupGrace
	groupGrace = 300 * time.Millisecond
	defer func() { groupGrace = old }()
	now := time.Now()
	project := t.TempDir()
	team := "120363399468637296@g.us"
	_ = SetLink(Link{JID: team, Name: "PracticeStacks Team", Group: true, Project: project, Mode: "auto", Team: true})
	storeMessages(team, Record{ID: "t1", At: now.Add(-time.Hour), From: "Prajakta", Sender: "4067535360232@lid", Text: "ok"},
		Record{ID: "t2", At: now.Add(-30 * time.Second), From: "Prajakta", Sender: "4067535360232@lid", Text: "lets discuss"})
	client := "120363433436988475@g.us"
	_ = SetLink(Link{JID: client, Name: "Income N Filing X PracticeStacks", Group: true, Project: project, Mode: "auto"})
	storeMessages(client, Record{ID: "c1", At: now.Add(-40 * time.Second), From: "Olivia", Sender: "134926968029242@lid", Text: "This is Anish sir's login"})
	mates := "120363415304409627@g.us"
	_ = SetLink(Link{JID: mates, Name: "Joshi X PracticeStacks", Group: true, Project: project, Mode: "auto"})
	storeMessages(mates, Record{ID: "m1", At: now.Add(-20 * time.Second), From: "Prajakta", Sender: "4067535360232@lid", Text: "Yes sir"})
	plain := "120363407413121288@g.us"
	_ = SetLink(Link{JID: plain, Name: "OpenPlay", Group: true, Project: project, Mode: "auto", Auto: true})
	storeMessages(plain, Record{ID: "o1", At: now.Add(-20 * time.Second), From: "x", Sender: "999@lid", Text: "anyone playing?"})

	fake := filepath.Join(t.TempDir(), "claude")
	_ = os.WriteFile(fake, []byte("#!/bin/sh\necho 'NONE'\n"), 0o755)
	r := &Runner{Log: t.Logf, Claude: fake, connectedAt: now}
	r.resumeWaiting()
	var got []string
	for i := 0; i < 60 && len(got) == 0; i++ {
		time.Sleep(50 * time.Millisecond)
		for _, d := range ReadDrafts() {
			if d.State != "writing" {
				got = append(got, d.Key)
			}
		}
	}
	if len(got) != 1 || got[0] != client {
		t.Fatalf("resumed %v, want only the client group", got)
	}
}

// A demo or training ask in a client group is agreed and they pick the time;
// one-to-one chats keep the guide-first call rule (user, 2026-12-15, Kolte).
func TestGroupDemoRule(t *testing.T) {
	g := groupCallRule(Draft{JID: "120363432092515014@g.us"})
	if !strings.Contains(g, "CALL at once") || !strings.Contains(g, "timing bata dijiye") {
		t.Fatalf("group rule: %q", g)
	}
	if groupCallRule(Draft{JID: "917890594600@s.whatsapp.net"}) != "" {
		t.Fatal("one-to-one chat got the group demo rule")
	}
}

// A group confirming the time the client gave goes out on its own; a time
// cs names itself, or any time in a one-to-one chat, is held.
func TestCallTimeHeld(t *testing.T) {
	grp, one := "120363432092515014@g.us", "919049107348@s.whatsapp.net"
	ok := replyPlan{Kind: "CALL", Text: "ok sir 4 PM pe team GST ka demo rakhte hain"}
	if callTimeHeld(Draft{JID: grp, Message: "Sir 4 PM for team Gst"}, ok) {
		t.Error("group confirming their own time held")
	}
	if !callTimeHeld(Draft{JID: grp, Message: "training deni hai"}, ok) {
		t.Error("cs picked a time itself in a group: not held")
	}
	if !callTimeHeld(Draft{JID: one, Message: "call me at 4 pm"}, ok) {
		t.Error("one-to-one time not held")
	}
	if callTimeHeld(Draft{JID: grp}, replyPlan{Kind: "CALL", Text: "ji sir, timing bata dijiye"}) {
		t.Error("no time named: held")
	}
}

// A note for the developer gets a 👍 on its own, no words, even in a
// draft-mode chat (user, 2026-12-15, Prajakta's meeting note).
func TestReactOnNote(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
	_ = SetAutoMode("on")
	if p := parsePlan("REACT"); p.Kind != "REACT" {
		t.Fatalf("parse: %+v", p)
	}
	chat := "918767019852@s.whatsapp.net"
	_ = SetLink(Link{JID: chat, Name: "Prajakta", Project: t.TempDir(), Mode: "draft"})
	var reacted []string
	old := reactTo
	reactTo = func(d Draft, key string) error { reacted = append(reacted, d.ID); return nil }
	defer func() { reactTo = old }()
	d := Draft{ID: "n1", JID: chat, Key: chat, Chat: "Prajakta", Message: "in kolte gst meeting kindly explain service vs compliance", At: time.Now(), State: "writing"}
	addDraft(d)
	(&Runner{Log: t.Logf}).decide(d, replyPlan{Kind: "REACT"})
	var got Draft
	for _, x := range ReadDrafts() {
		if x.ID == "n1" {
			got = x
		}
	}
	if len(reacted) != 1 || got.State != "auto" || got.Reply != "👍" {
		t.Fatalf("reacted %v, draft %+v", reacted, got)
	}
	if teammateRule("120363432092515014@g.us") != "" {
		t.Error("teammate rule in a group")
	}
}

// After cs answers or reacts, the messages since our last one are marked
// read (by sender in a group), never older ones.
func TestUnreadIDs(t *testing.T) {
	recs := []Record{{ID: "a", Sender: "1@lid"}, {ID: "me1", FromMe: true}, {ID: "b", Sender: "1@lid"}, {ID: "c", Sender: "2@lid"}, {ID: "d", Sender: "1@lid"}}
	got := unreadIDs(recs)
	if len(got["1@lid"]) != 2 || got["1@lid"][0] != "b" || len(got["2@lid"]) != 1 {
		t.Fatalf("%v", got)
	}
	if len(unreadIDs([]Record{{ID: "x", FromMe: true}})) != 0 {
		t.Fatal("own message marked")
	}
}

// A playbook key line far down a long playbook is still read, and the reply
// writer gets the whole of a 15k playbook (abhyaiska #1356).
func TestLongPlaybook(t *testing.T) {
	project := t.TempDir()
	_ = os.MkdirAll(filepath.Join(project, "docs"), 0o700)
	long := strings.Repeat("filler line about the app.\n", 600) // ~16k chars
	_ = os.WriteFile(filepath.Join(project, SupportDoc), []byte(long+"## Campaign\nowner-status: paid, trial\nnever-say: qr\n"), 0o600)
	if got := playbookRaw(project, "owner-status"); got != "paid, trial" {
		t.Fatalf("key line past 12k: %q", got)
	}
	if l := playbookList(project, "never-say"); len(l) != 1 || l[0] != "qr" {
		t.Fatalf("never-say past 12k: %v", l)
	}
	if !strings.Contains(playbookText(project), "owner-status:") {
		t.Fatal("reply writer lost the end of a 16k playbook")
	}
}

// A trial that already ended reads "trial ended", never "trial ends".
func TestOwnerTrialEnded(t *testing.T) {
	old := campNow
	defer func() { campNow = old }()
	campNow = func() time.Time { return time.Date(2026, 12, 15, 12, 0, 0, 0, ist) }
	if s := (OwnerStatus{TrialEnds: "2026-11-03T00:00:00Z"}).summary(); !strings.Contains(s, "trial ended 3 Nov") {
		t.Fatalf("ended: %q", s)
	}
	if s := (OwnerStatus{TrialEnds: "2026-12-29T00:00:00Z"}).summary(); !strings.Contains(s, "trial ends 29 Dec") {
		t.Fatalf("running: %q", s)
	}
}

// A teammate's one-to-one chat links itself to their team group's project
// on the first message; a stranger's does not; one you unlinked stays so
// (user, 2026-12-15: Siddhi's "is this good enough to post on linkedin").
func TestTeammateChatLinks(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
	resetTeamCache()
	defer resetTeamCache()
	_ = SetAutoMode("on")
	project := t.TempDir()
	team := "120363430800575161@g.us"
	_ = SetLink(Link{JID: team, Name: "PracticeStacks Marketing", Group: true, Project: project, Mode: "auto", Team: true})
	storeMessages(team, Record{ID: "m1", At: time.Now().Add(-time.Hour), From: "Siddhi", Sender: "917030756856@s.whatsapp.net", Text: "post ready"})
	r := &Runner{Log: t.Logf}
	info := func(user string) types.MessageInfo {
		j := types.NewJID(user, types.DefaultUserServer)
		return types.MessageInfo{MessageSource: types.MessageSource{Chat: j, Sender: j}, PushName: "x"}
	}
	if l, ok := r.teammateLink(nil, info("917030756856"), "917030756856@s.whatsapp.net"); !ok || l.Project != project || l.Mode != "auto" || !l.Mate || teammateRule("917030756856@s.whatsapp.net") == "" {
		t.Fatalf("teammate not linked: %+v %v", l, ok)
	}
	if _, ok := r.teammateLink(nil, info("919999999999"), "919999999999@s.whatsapp.net"); ok {
		t.Fatal("stranger linked")
	}
	storeMessages(team, Record{ID: "m2", At: time.Now().Add(-time.Hour), From: "Pradip", Sender: "919284217216@s.whatsapp.net", Text: "ok"})
	resetTeamCache()
	_ = changeAuto(func(s *autoState) { s.Never = append(s.Never, "919284217216@s.whatsapp.net") })
	if _, ok := r.teammateLink(nil, info("919284217216"), "919284217216@s.whatsapp.net"); ok {
		t.Fatal("a teammate you unlinked was linked again")
	}
}
