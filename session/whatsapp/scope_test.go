package whatsapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/types"
)

// Only the chosen project's customers are messaged; another project's
// client, a team group and an unlinked group never are.
func TestAutoReplyOnlyForOneProject(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	os.MkdirAll(Dir(), 0o700)
	root := t.TempDir()
	mk := func(name string) string {
		p := filepath.Join(root, name)
		os.MkdirAll(filepath.Dir(filepath.Join(p, SupportDoc)), 0o755)
		os.WriteFile(filepath.Join(p, SupportDoc), []byte("Rooms"), 0o644)
		return p
	}
	lib, tax := mk("library"), mk("tax")
	owner, client, team, other := "911@s.whatsapp.net", "912@s.whatsapp.net", "913@g.us", "914@g.us"
	_ = SetLink(Link{JID: owner, Name: "Owner", Project: lib, Mode: "auto"})
	_ = SetLink(Link{JID: client, Name: "Client", Project: tax, Mode: "auto"})
	_ = SetLink(Link{JID: team, Name: "Team", Group: true, Project: lib, Mode: "auto", Team: true})
	_ = SetAutoMode("on")
	if err := SetAutoScope([]string{"nope"}); err == nil {
		t.Error("an unknown project was accepted")
	}
	if !answering(client) || !answering(other) {
		t.Error("no limit set: every chat is answered")
	}
	if err := SetAutoScope([]string{"Library"}); err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]bool{owner: true, client: false, team: false, other: false} {
		if answering(k) != want {
			t.Errorf("answering(%s) = %v", k, !want)
		}
	}
	reacted := 0
	old := reactTo
	reactTo = func(Draft, string) error { reacted++; return nil }
	defer func() { reactTo = old }()
	r := &Runner{Log: func(string, ...any) {}}
	for i, kind := range []string{"REACT", "ANSWER", "WORK", "CALL", "DRAFT"} {
		d := Draft{ID: kind, JID: client, Key: client, Project: tax, Message: "hi", At: time.Now().Add(time.Duration(i) * time.Second), State: "writing"}
		addDraft(d)
		r.decide(d, replyPlan{Kind: kind, Text: "ok sir", Title: "x", Summary: "y"})
	}
	if reacted != 0 {
		t.Error("a 👍 went to a chat outside the limit")
	}
	for _, d := range ReadDrafts() {
		if d.State != "ready" && d.State != "dropped" {
			t.Errorf("%s: %s %s", d.ID, d.State, d.Note)
		}
		if d.ID == "ANSWER" && !strings.Contains(d.Note, "only for library") {
			t.Errorf("no reason given: %q", d.Note)
		}
	}
	_ = SetAutoMode("off")
	_ = SetAutoMode("on")
	if len(AutoScope()) != 1 {
		t.Error("switching off and on lost the limit")
	}
}

// A stranger who asks about the project is answered; other strangers, chats
// switched off and other projects' enquiries are left alone.
func TestStrangerAskingIsLinked(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	os.MkdirAll(Dir(), 0o700)
	root := t.TempDir()
	var projects []string
	for name, line := range map[string]string{"library": "enquiry: library software", "tax": "enquiry: tax software"} {
		p := filepath.Join(root, name)
		os.MkdirAll(filepath.Dir(filepath.Join(p, SupportDoc)), 0o755)
		os.WriteFile(filepath.Join(p, SupportDoc), []byte(line+"\n"), 0o644)
		projects = append(projects, p)
		_ = SetLink(Link{JID: name + "@s.whatsapp.net", Project: p, Mode: "auto"})
	}
	r := &Runner{Log: func(string, ...any) {}, Projects: func() []string { return projects }}
	ask := func(user, text string) bool {
		jid := types.NewJID(user, types.DefaultUserServer)
		_, ok := r.enquiryLink(types.MessageInfo{MessageSource: types.MessageSource{Chat: jid, Sender: jid}, PushName: "New"}, jid.String(), text)
		return ok
	}
	if ask("9190001", "library software price?") {
		t.Error("linked while auto-reply is off")
	}
	_ = SetAutoMode("on")
	if err := SetAutoScope([]string{"library"}); err != nil {
		t.Fatal(err)
	}
	_ = SetLink(Link{JID: "9190004@s.whatsapp.net", Project: projects[0], Mode: "off"})
	for _, c := range []struct {
		user, text string
		want       bool
	}{
		{"9190001", "Sir Library Software price?", true},
		{"9190002", "kal milte hai", false},
		{"9190003", "tax software price?", false},
		{"9190004", "library software price?", false},
	} {
		if got := ask(c.user, c.text); got != c.want {
			t.Errorf("%q: linked %v", c.text, got)
		}
	}
	if !answering("9190001@s.whatsapp.net") {
		t.Error("the stranger is linked but not answered")
	}
}

// A customer's ready-made help message is answered, but never makes them a
// campaign lead (sales messages to someone who already uses the product).
func TestHelpMessageIsAnsweredNotCampaigned(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	os.MkdirAll(Dir(), 0o700)
	p := filepath.Join(t.TempDir(), "library")
	os.MkdirAll(filepath.Dir(filepath.Join(p, SupportDoc)), 0o755)
	os.WriteFile(filepath.Join(p, SupportDoc), []byte("enquiry: demo of library\nhelp: help with my library\n"), 0o644)
	_ = SetAutoMode("on")
	r := &Runner{Log: func(string, ...any) {}, Projects: func() []string { return []string{p} }}
	jid := types.NewJID("9190011", types.DefaultUserServer)
	storeMessages(jid.String(), Record{ID: "1", From: "New", Text: "I need help with My Library", At: time.Now()})
	if n := enrolEnquiries([]string{p}); n != 0 {
		t.Errorf("a help message became %d campaign leads", n)
	}
	info := types.MessageInfo{MessageSource: types.MessageSource{Chat: jid, Sender: jid}, PushName: "New"}
	if _, ok := r.enquiryLink(info, jid.String(), "I need help with My Library"); !ok {
		t.Error("a help message from an unsaved number is not answered")
	}
}
