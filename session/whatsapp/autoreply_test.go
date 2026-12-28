package whatsapp

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

func TestParsePlan(t *testing.T) {
	cases := []struct{ in, kind, text string }{
		{"ANSWER\nREPLY: settings madhe ja sir", "ANSWER", "settings madhe ja sir"},
		{"NONE", "NONE", ""},
		{"Answer is in the guide.\nDRAFT\nREPLY: baghto sir", "DRAFT", "baghto sir"},
		{"None of the guides fit.\nREPLY: hmm", "DRAFT", ""},
		{"Found the matching guide; writing the reply now.\n\nANSWER\nREPLY: sir he guide bagha\nhttps://x.in/g", "ANSWER", "sir he guide bagha\nhttps://x.in/g"},
		{"NO_REPLY", "NONE", ""},
		{"CALL\nREPLY: ok sir free hote hi call karta hun\nSUMMARY: x", "CALL", "ok sir free hote hi call karta hun"},
		{"just some text", "DRAFT", "just some text"},
		{"ANSWER\n(no reply line)", "DRAFT", "(no reply line)"},
		{"WORK\nREPLY: karun deto sir\nSUMMARY: wants layout", "DRAFT", "karun deto sir"}, // no title: never filed
		{"WORK\nREPLY: karun deto sir\nTITLE: Change seat layout\nSUMMARY: wants\nlayout B\nTELL: cc_x_i1", "WORK", "karun deto sir"},
	}
	for _, c := range cases {
		p := parsePlan(c.in)
		if p.Kind != c.kind || (c.text != "" && p.Text != c.text) {
			t.Errorf("%q → %+v, want %s %q", c.in, p, c.kind, c.text)
		}
	}
	p := parsePlan(cases[len(cases)-1].in)
	if p.Title != "Change seat layout" || p.Summary != "wants\nlayout B" || p.Tell != "cc_x_i1" {
		t.Errorf("work fields: %+v", p)
	}
}

// The whole auto-reply path with Claude, sending and gh faked.
func TestAutoReply(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
	project := filepath.Join(t.TempDir(), "abhyaiska")
	_ = os.MkdirAll(filepath.Join(project, "docs"), 0o700)
	_ = os.WriteFile(filepath.Join(project, SupportDoc), []byte("# Support\ncontacts: abhyasika, अभ्यासिका\n"), 0o600)
	other := t.TempDir() // a project with no support doc

	cust := types.NewJID("919049107348", types.DefaultUserServer)
	cust2 := types.NewJID("919000000002", types.DefaultUserServer)
	friend := types.NewJID("919000000003", types.DefaultUserServer)
	unsaved := types.NewJID("919000000004", types.DefaultUserServer)
	pushOnly := types.NewJID("919000000005", types.DefaultUserServer)
	_ = writeJSON(filepath.Join(Dir(), "chats.json"), []Chat{
		{JID: cust.String(), Name: "Jadhav Abhyasika Patan Akash Jadhav", Saved: true},
		{JID: cust2.String(), Name: "Ambition अभ्यासिका Pune", Saved: true},
		{JID: friend.String(), Name: "Rahul college", Saved: true},
		{JID: unsaved.String(), Name: "+91 90000 00004"},
		{JID: pushOnly.String(), Name: "Best Abhyasika Offers"}, // their own push/business name, not saved by the user
		{JID: "120363@g.us", Name: "Abhyasika owners", Group: true},
	})

	// Disable Ollama in test: messages must go through the mock claude
	// binary (say/out) so assertions on mocked replies work.
	t.Setenv("CS_NO_OLLAMA", "1")

	out := filepath.Join(t.TempDir(), "out")
	fake := filepath.Join(t.TempDir(), "claude")
	_ = os.WriteFile(fake, []byte("#!/bin/sh\ncat \""+out+"\"\n"), 0o755)
	say := func(s string) { _ = os.WriteFile(out, []byte(s), 0o600) }

	autoQuiet = 0
	var mu sync.Mutex
	var sent []string
	sendText = func(d Draft, text string) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		sent = append(sent, d.Chat+": "+text)
		return "SENT1", nil
	}
	var bodies []string
	fileIssue = func(p, title, body string) (int, error) {
		bodies = append(bodies, body)
		return 77, nil
	}
	told := ""
	tellTile = func(tile, note string) error { told = tile + " " + note; return nil }
	projectTiles = func(string) map[string]string { return map[string]string{"cc_abhyaiska_i12": "seat-layout-editor"} }

	r := &Runner{Log: t.Logf, Claude: fake, connectedAt: time.Now().Add(-time.Minute),
		Projects: func() []string { return []string{project, other} }}
	n := 0
	msg := func(chat types.JID, text string, group bool) string {
		n++
		id := "m" + string(rune('a'+n))
		r.onMessage(nil, &events.Message{
			Info:    types.MessageInfo{MessageSource: types.MessageSource{Chat: chat, Sender: chat, IsGroup: group}, ID: id, PushName: "Abhyasika fake push", Timestamp: time.Now()},
			Message: &waE2E.Message{Conversation: proto.String(text)},
		})
		return id
	}
	// settle waits for a draft to finish: up to 3 s when none is expected,
	// longer when the machine is busy and one is (wait := 60 steps of 50 ms).
	wait := 60
	settle := func(id string) Draft {
		for i := 0; i < wait; i++ {
			for _, d := range ReadDrafts() {
				if d.ID == id && d.State != "writing" {
					return d
				}
			}
			time.Sleep(50 * time.Millisecond)
		}
		return Draft{}
	}

	// Switch off (the default): nothing is linked by name.
	say("ANSWER\nREPLY: settings madhe ja sir")
	if d := settle(msg(cust, "seat kasa add karu", false)); d.ID != "" || len(ReadLinks()) != 0 {
		t.Fatalf("off: linked or answered: %+v %+v", d, ReadLinks())
	}

	_ = SetAutoMode("on")
	// Friends, unsaved numbers and groups are never linked by name.
	for _, c := range []types.JID{friend, unsaved, pushOnly} {
		if d := settle(msg(c, "abhyasika madhe seat kasa add karu", false)); d.ID != "" {
			t.Errorf("%s answered: %+v", c, d)
		}
	}
	if d := settle(msg(types.NewJID("120363", types.GroupServer), "hi", true)); d.ID != "" {
		t.Errorf("group answered: %+v", d)
	}

	wait = 400 // from here on every message gets a draft
	// A customer's how-to question goes out on its own.
	d := settle(msg(cust, "seat kasa add karu", false))
	if d.State != "auto" || d.SentID != "SENT1" || len(sent) != 1 {
		t.Fatalf("answer not auto-sent: %+v sent=%v", d, sent)
	}
	links := ReadLinks()
	if len(links) != 1 || !links[0].Auto || links[0].Mode != "auto" || links[0].Project != project {
		t.Fatalf("link: %+v", links)
	}
	notes, _ := os.ReadFile(ContactNotesPath(cust.String()))
	if !strings.Contains(string(notes), "Mode: auto") || !strings.Contains(string(notes), "auto-replied: settings madhe ja sir") {
		t.Errorf("contact notes:\n%s", notes)
	}

	// Seconds later: a draft, not a second auto-send (flood guard).
	if d := settle(msg(cust, "ani fees?", false)); d.State != "ready" || !strings.Contains(d.Note, "seconds ago") {
		t.Errorf("cap: %+v", d)
	}

	// A work ask: issue filed from Go, auto-send booked for its tile, holding reply sent.
	say("WORK\nREPLY: karun deto sir, zala ki sangto\nTITLE: Change seat layout for Ambition\nSUMMARY: wants the seat layout changed")
	d = settle(msg(cust2, "Layout change karun dya ki", false))
	if d.State != "auto" || d.Issue != 77 || d.Tile != "cc_abhyaiska_i77" || d.SentID != "SENT1" {
		t.Fatalf("work: %+v", d)
	}
	if starts := TakeIssueStarts(nil); len(starts) != 1 || starts[0].Number != 77 {
		t.Fatalf("no session asked for the filed issue: %+v", starts)
	}
	if len(bodies) != 1 || !strings.Contains(bodies[0], "> Layout change karun dya ki") || strings.Contains(bodies[0], "9000000002") {
		t.Errorf("issue body (quoted text, no number): %q", bodies)
	}
	booked := false
	for _, g := range Booked() {
		booked = booked || (g.Tile == "cc_abhyaiska_i77" && g.Chat == cust2.String())
	}
	if !booked {
		t.Errorf("no auto-send booked for the issue tile: %+v", Booked())
	}

	// A work ask an open tile already covers: told (no customer text), no issue.
	_ = changeAuto(func(s *autoState) { s.Sent = nil })
	say("WORK\nREPLY: baghto sir\nTITLE: Seat layout\nSUMMARY: x\nTELL: cc_abhyaiska_i12")
	d = settle(msg(cust, "Layout change karun dya ki please", false))
	if d.Tile != "cc_abhyaiska_i12" || d.Issue != 0 || len(bodies) != 1 || strings.Contains(told, "please") {
		t.Errorf("tell: %+v told=%q", d, told)
	}

	// The told tile may keep the promise too.
	bookedTell := false
	for _, g := range Booked() {
		bookedTell = bookedTell || g.Tile == "cc_abhyaiska_i12"
	}
	if !bookedTell {
		t.Errorf("told tile not booked: %+v", Booked())
	}

	// The window's m sets the chat to drafts: the notes' "Mode: auto" can't override it.
	_ = changeAuto(func(s *autoState) { s.Sent = nil })
	for _, l := range ReadLinks() {
		if l.JID == cust.String() {
			l.Mode = "draft"
			_ = SetLink(l)
		}
	}
	say("ANSWER\nREPLY: ho sir")
	if d := settle(msg(cust, "ani ek?", false)); d.State != "ready" {
		t.Errorf("link mode draft ignored: %+v", d)
	}
	for _, l := range ReadLinks() {
		if l.JID == cust.String() {
			l.Mode = "auto"
			_ = SetLink(l)
		}
	}

	// A work ask that can't go out on its own keeps what Enter needs to file it.
	_ = SetAutoMode("dry")
	say("WORK\nREPLY: karun deto sir\nTITLE: Add a field\nSUMMARY: wants a field")
	if d := settle(msg(cust, "ek field add kara", false)); d.State != "ready" || d.Title != "Add a field" || !strings.Contains(d.Note, "Enter files") {
		t.Errorf("work draft: %+v", d)
	}
	_ = SetAutoMode("on")

	// Too long for a person to type: a draft.
	say("ANSWER\nREPLY: " + strings.Repeat("sir he kara ", 50))
	if d := settle(msg(cust, "kasa karu", false)); d.State != "ready" || !strings.Contains(d.Note, "too long") {
		t.Errorf("long: %+v", d)
	}

	// Contact notes say draft: never sent on its own.
	_ = changeAuto(func(s *autoState) { s.Sent = nil })
	_ = os.WriteFile(ContactNotesPath(cust.String()), []byte("# x\nMode: draft\n## Log\n"), 0o600)
	say("ANSWER\nREPLY: ho sir")
	if d := settle(msg(cust, "ok ani?", false)); d.State != "ready" {
		t.Errorf("Mode: draft ignored: %+v", d)
	}

	// Calls (user, 2026-12-15): a reply that agrees to a call is held; a
	// CALL (last option) books a task for the developer, no time told.
	_ = os.WriteFile(ContactNotesPath(cust.String()), []byte("# x\nMode: auto\n## Log\n"), 0o600)
	var tasks []string
	callTask = func(name, key, what string) (string, error) {
		tasks = append(tasks, name+"|"+key+"|"+what)
		return "call task: booked", nil
	}
	_ = changeAuto(func(s *autoState) { s.Sent = nil })
	say("ANSWER\nREPLY: sure sir, what time suits you?")
	if d := settle(msg(cust, "Please call", false)); d.State != "ready" || !strings.Contains(d.Note, "call") || len(tasks) != 0 {
		t.Errorf("call promise sent: %+v", d)
	}
	_ = changeAuto(func(s *autoState) { s.Sent = nil })
	say("CALL\nREPLY: ok sir 4 baje call karta hun\nSUMMARY: DSC status")
	if d := settle(msg(cust, "still not working, call", false)); d.State != "ready" || !strings.Contains(d.Note, "time") || len(tasks) != 0 {
		t.Errorf("call time promised: %+v", d)
	}
	_ = changeAuto(func(s *autoState) { s.Sent = nil })
	before := len(sent)
	say("CALL\nREPLY: ok sir free hote hi call karta hun\nSUMMARY: DSC status check still fails after the video")
	if d := settle(msg(cust, "video dekha, still not working", false)); d.State != "auto" || len(sent) != before+1 ||
		len(tasks) != 1 || !strings.Contains(tasks[0], "DSC status check") || !strings.Contains(d.Note, "call task") {
		t.Errorf("call: %+v tasks=%v", d, tasks)
	}

	// Dry run: shown, never sent.
	_ = os.WriteFile(ContactNotesPath(cust.String()), []byte("# x\nMode: auto\n## Log\n"), 0o600)
	_ = changeAuto(func(s *autoState) { s.Sent = nil })
	say("ANSWER\nREPLY: ho sir")
	_ = SetAutoMode("dry")
	before = len(sent)
	if d := settle(msg(cust, "report kasa kadhu", false)); d.State != "ready" || !strings.Contains(d.Note, "dry run") || len(sent) != before {
		t.Errorf("dry: %+v", d)
	}

	// The user unlinks a name-linked chat: it is never linked by name again.
	_ = SetAutoMode("on")
	_ = SetLink(Link{JID: cust.String(), Name: "x"})
	wait = 60
	if d := settle(msg(cust, "hello?", false)); d.ID != "" || len(ReadLinks()) != 1 {
		t.Errorf("relinked after unlink: %+v %+v", d, ReadLinks())
	}
}

// A burst ("Hi", "Sir", "Hello", the question) is answered once.
func TestBurstIsOneDraft(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
	autoQuiet = 300 * time.Millisecond
	defer func() { autoQuiet = 0 }()
	fake := filepath.Join(t.TempDir(), "claude")
	_ = os.WriteFile(fake, []byte("#!/bin/sh\necho 'DRAFT\nREPLY: ho sir'\n"), 0o755)
	c := types.NewJID("919811111111", types.DefaultUserServer)
	_ = SetLink(Link{JID: c.String(), Name: "Client", Project: t.TempDir()})
	r := &Runner{Log: t.Logf, Claude: fake, connectedAt: time.Now().Add(-time.Minute)}
	for i, text := range []string{"Hi", "Sir", "Hello", "Layout change karun dya ki"} {
		r.onMessage(nil, &events.Message{
			Info:    types.MessageInfo{MessageSource: types.MessageSource{Chat: c, Sender: c}, ID: "b" + string(rune('0'+i)), Timestamp: time.Now()},
			Message: &waE2E.Message{Conversation: proto.String(text)},
		})
		time.Sleep(50 * time.Millisecond)
	}
	var ds []Draft
	for end := time.Now().Add(8 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if ds = ReadDrafts(); len(ds) == 1 && ds[0].State == "ready" {
			break
		}
	}
	if len(ds) != 1 || ds[0].Message != "Hi\nSir\nHello\nLayout change karun dya ki" || ds[0].State != "ready" {
		t.Fatalf("burst: %+v", ds)
	}
}
