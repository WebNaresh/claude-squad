package whatsapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A suggestion that fits an open issue becomes a comment on it (with why),
// not a new issue; a held reply waits while the person types; anything
// shaped like a key never goes out on its own.
func TestWorkAskCommentsOnOpenIssue(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
	project := t.TempDir()
	_ = os.MkdirAll(filepath.Join(project, "docs"), 0o700)
	_ = os.WriteFile(filepath.Join(project, SupportDoc), []byte("contacts: practice stack\n"), 0o600)
	chat := "919472500012@s.whatsapp.net"
	_ = SetLink(Link{JID: chat, Name: "Cs Adv Rajan Kumar Practice Stack", Project: project, Mode: "auto"})
	_ = SetAutoMode("on")

	var sent []string
	sendText = func(d Draft, text string) (string, error) { sent = append(sent, text); return "S1", nil }
	openIssues = func(string) map[int]string { return map[int]string{3957: "[Feature] Show whose client it is"} }
	var commented []string
	commentIssue = func(p string, n int, body string) error {
		commented = append(commented, body)
		if n != 3957 {
			t.Errorf("commented on #%d", n)
		}
		return nil
	}
	filed := 0
	fileIssue = func(p, title, body string) (int, error) { filed++; return 1, nil }
	var told []string
	tellTile = func(tile, note string) error { told = append(told, tile+" "+note); return nil }
	projectTiles = func(string) map[string]string {
		return map[string]string{issueTile(project, 3957): "whose-client"}
	}
	waited := false
	waitWhileTyping = func(string, time.Time) { waited = true }

	r := &Runner{Log: t.Logf}
	msg := "yes so that baar baar kisi ko jakr nhi dekhana pade kiska client hai"
	d := Draft{ID: "w1", JID: chat, Key: chat, Chat: "Cs Adv Rajan Kumar Practice Stack", Message: msg, Project: project, At: time.Now(), State: "writing"}
	addDraft(d)
	r.decide(d, parsePlan("WORK\nREPLY: haan sir, wahi kar rahe hain\nSUMMARY: He explains why: staff must see whose client it is without asking.\nISSUE: #3957"))

	var got Draft
	for _, x := range ReadDrafts() {
		if x.ID == "w1" {
			got = x
		}
	}
	if got.State != "auto" || got.Issue != 3957 || !strings.Contains(got.Note, "commented on #3957") || filed != 0 {
		t.Fatalf("draft %+v, filed %d", got, filed)
	}
	if len(commented) != 1 || !strings.Contains(commented[0], "> "+msg) || !strings.Contains(commented[0], "Why it is on this issue") ||
		!strings.Contains(commented[0], "staff must see whose client") || strings.Contains(commented[0], "919472500012") {
		t.Errorf("comment body:\n%s", commented)
	}
	if len(told) != 1 || !strings.HasPrefix(told[0], issueTile(project, 3957)) || strings.Contains(told[0], msg) {
		t.Errorf("open tile of #3957 not told (or got the raw text): %v", told)
	}
	if len(sent) != 1 || !waited {
		t.Errorf("sent %v, waited for typing %v", sent, waited)
	}
	booked := false
	for _, g := range Booked() {
		if g.Tile == issueTile(project, 3957) && g.Chat == chat {
			booked = true
		}
	}
	if !booked {
		t.Error("auto-send not booked for #3957's tile")
	}

	// An issue number that isn't open: a new issue instead.
	d2 := Draft{ID: "w2", JID: chat, Key: chat, Chat: "Rajan", Message: "naya kuch", Project: project, At: time.Now(), State: "writing"}
	addDraft(d2)
	_ = changeAuto(func(s *autoState) { s.Sent = nil })
	r.decide(d2, parsePlan("WORK\nREPLY: kar dete hain sir\nTITLE: Something new\nSUMMARY: x\nISSUE: 12"))
	if filed != 1 || len(commented) != 1 {
		t.Errorf("closed issue: filed %d, comments %d", filed, len(commented))
	}

	// A summary carrying something key-shaped is never posted to GitHub.
	d4 := Draft{ID: "w4", JID: chat, Key: chat, Chat: "Rajan", Message: "x", Project: project, At: time.Now(), State: "writing"}
	addDraft(d4)
	_ = changeAuto(func(s *autoState) { s.Sent = nil })
	r.decide(d4, parsePlan("WORK\nREPLY: haan sir\nSUMMARY: token ghp_abcdefghijklmnopqrstuvwxyz123\nISSUE: 3957"))
	if len(commented) != 1 {
		t.Errorf("key-shaped summary was commented: %d", len(commented))
	}

	// A reply quoting something shaped like a key is a draft.
	d3 := Draft{ID: "w3", JID: chat, Key: chat, Chat: "Rajan", Message: "key do", Project: project, At: time.Now(), State: "writing"}
	addDraft(d3)
	_ = changeAuto(func(s *autoState) { s.Sent = nil })
	r.decide(d3, parsePlan("ANSWER\nREPLY: ye lo sk-abcdefghijklmnopqrstuv"))
	for _, x := range ReadDrafts() {
		if x.ID == "w3" && (x.State != "ready" || !strings.Contains(x.Note, "key or token")) {
			t.Errorf("secret not held: %+v", x)
		}
	}
}

// A linked chat in auto mode gets even an unsure (DRAFT) reply directly
// (user, 2026-12-14: "for the linked client it should directly reply").
func TestAutoChatSendsUnsureReply(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
	project := t.TempDir()
	_ = os.MkdirAll(filepath.Join(project, "docs"), 0o700)
	_ = os.WriteFile(filepath.Join(project, SupportDoc), []byte("contacts: abhyasika\n"), 0o600)
	chat := "919284217216@s.whatsapp.net"
	_ = SetLink(Link{JID: chat, Name: "Pradip", Project: project, Mode: "auto"})
	_ = SetAutoMode("on")
	var sent []string
	sendText = func(d Draft, text string) (string, error) { sent = append(sent, text); return "S", nil }
	waitWhileTyping = func(string, time.Time) {}
	r := &Runner{Log: t.Logf}
	d := Draft{ID: "p1", JID: chat, Key: chat, Chat: "Pradip", Message: "i want to know more about my abhyasika", Project: project, At: time.Now(), State: "writing"}
	addDraft(d)
	r.decide(d, parsePlan("DRAFT\nREPLY: sure sir, what do you want to know?"))
	if len(sent) != 1 || ReadDrafts()[0].State != "auto" {
		t.Fatalf("not sent directly: %v %+v", sent, ReadDrafts()[0])
	}
	// A chat set to drafts still asks.
	_ = SetLink(Link{JID: chat, Name: "Pradip", Project: project, Mode: "draft"})
	d2 := Draft{ID: "p2", JID: chat, Key: chat, Chat: "Pradip", Message: "x", Project: project, At: time.Now(), State: "writing"}
	addDraft(d2)
	_ = changeAuto(func(s *autoState) { s.Sent = nil })
	r.decide(d2, parsePlan("DRAFT\nREPLY: ok sir"))
	if len(sent) != 1 {
		t.Error("drafts-mode chat was sent to")
	}
}

func TestTypingHoldsBatch(t *testing.T) {
	key := "919800000077@s.whatsapp.net"
	setTyping(key, true, time.Now())
	if !typingNow(key) {
		t.Fatal("typing not seen")
	}
	setTyping(key, false, time.Now())
	if typingNow(key) {
		t.Fatal("paused still typing")
	}
	setTyping(key, true, time.Now().Add(-time.Minute))
	if typingNow(key) {
		t.Fatal("old notice counted")
	}
}

func TestParsePlanIssue(t *testing.T) {
	p := parsePlan("WORK\nREPLY: haan sir\nSUMMARY: belongs there\nISSUE: #3957")
	if p.Kind != "WORK" || p.Issue != 3957 {
		t.Errorf("%+v", p)
	}
}

// A group linked for auto-reply is answered by cs even while a session
// follows it; the session is not asked to reply too.
func TestLinkedGroupAnsweredByCS(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
	g := "120363432092515014@g.us"
	if answering(g) {
		t.Fatal("answered while the switch is off")
	}
	_ = SetAutoMode("on")
	if !answering(g) {
		t.Fatal("a group that tags you is not answered (every group is)")
	}
	r := &Runner{Log: t.Logf, Projects: func() []string { return nil }}
	l, ok := r.autoLinkGroup(g, "Kolte Group")
	if !ok || !l.Group || l.Mode != "auto" || l.Project == "" {
		t.Fatalf("group not linked: %+v", l)
	}
	_ = SetLink(Link{JID: g, Name: "Kolte Group", Group: true, Project: t.TempDir(), Mode: "draft"})
	if answering(g) {
		t.Fatal("drafts-mode group answered")
	}
	_ = SetLink(Link{JID: g, Name: "Kolte Group", Group: true, Project: t.TempDir(), Mode: "auto", Auto: true})
	_ = SetLink(Link{JID: g}) // unlinked by the user: never again
	if answering(g) {
		t.Fatal("unlinked group still answered")
	}
	if _, ok := r.autoLinkGroup(g, "Kolte Group"); ok {
		t.Fatal("unlinked group linked again")
	}
}
