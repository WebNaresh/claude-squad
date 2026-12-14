package whatsapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLeadDue(t *testing.T) {
	now := time.Now()
	day := 24 * time.Hour
	them := func(ago time.Duration) Record { return Record{ID: ago.String(), At: now.Add(-ago), Text: "x"} }
	me := func(ago time.Duration) Record {
		return Record{ID: "m" + ago.String(), At: now.Add(-ago), FromMe: true, Text: "y"}
	}
	cases := []struct {
		name string
		recs []Record
		mark leadMark
		want bool
	}{
		{"empty", nil, leadMark{}, false},
		{"only me", []Record{me(5 * day)}, leadMark{}, false},
		{"quiet 5 days", []Record{them(6 * day), me(5 * day)}, leadMark{}, true},
		{"quiet 1 day", []Record{them(1 * day)}, leadMark{}, false},
		{"too old", []Record{them(60 * day)}, leadMark{}, false},
		{"not a lead", []Record{them(5 * day)}, leadMark{Done: true, Last: now.Add(-day)}, false},
		{"not a lead, then wrote again", []Record{them(4 * day)}, leadMark{Done: true, Last: now.Add(-10 * day)}, true},
		{"1 nudge, 3 days ago", []Record{them(10 * day), me(3 * day)}, leadMark{Count: 1, Last: now.Add(-3 * day)}, false},
		{"1 nudge, 8 days ago", []Record{them(15 * day), me(8 * day)}, leadMark{Count: 1, Last: now.Add(-8 * day)}, true},
		{"2 nudges", []Record{them(30 * day), me(9 * day)}, leadMark{Count: 2, Last: now.Add(-9 * day)}, false},
	}
	for _, c := range cases {
		if got, _ := leadDue(c.recs, c.mark, now); got != c.want {
			t.Errorf("%s: got %v", c.name, got)
		}
	}
}

func TestParseLead(t *testing.T) {
	if lead, text, _ := parseLead("LEAD\nREPLY: setup karun deu ka sir?"); !lead || text != "setup karun deu ka sir?" {
		t.Errorf("lead: %v %q", lead, text)
	}
	if lead, _, why := parseLead("NONE\nWHY: active customer"); lead || why != "active customer" {
		t.Errorf("none: %v %q", lead, why)
	}
	if lead, _, _ := parseLead("I think this is a lead."); lead {
		t.Error("narration became a lead")
	}
	if lead, _, _ := parseLead("LEAD"); lead {
		t.Error("lead without a reply")
	}
}

func TestScanLeads(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CLAUDE_SQUAD_HOME", home)
	_ = os.MkdirAll(Dir(), 0o700)
	project := t.TempDir()
	_ = os.MkdirAll(filepath.Join(project, "docs"), 0o700)
	_ = os.WriteFile(filepath.Join(project, SupportDoc), []byte("contacts: abhyasika\n"), 0o600)
	now := time.Now()
	day := 24 * time.Hour
	lead := "919800000001@s.whatsapp.net"
	recent := "919800000002@s.whatsapp.net"
	other := "919800000003@s.whatsapp.net"
	storeMessages(lead, Record{ID: "a1", At: now.Add(-6 * day), From: "Ram", Text: "abhyasika app vaparaycha ahe"},
		Record{ID: "a2", At: now.Add(-5 * day), FromMe: true, From: "me", Text: "demo deto"})
	storeMessages(recent, Record{ID: "b1", At: now.Add(-day), From: "Sham", Text: "abhyasika app kasa"})
	storeMessages(other, Record{ID: "c1", At: now.Add(-6 * day), From: "Friend", Text: "cricket?"})

	calls := 0
	answer := "LEAD\nREPLY: demo sathi kadhi vel ahe sir?"
	writeFollowUp = func(claude, p, key, name string, quiet time.Duration, nudge int) (string, error) {
		calls++
		if key != lead || p != project || nudge != 1 {
			t.Errorf("checked %s in %s (nudge %d)", key, p, nudge)
		}
		return answer, nil
	}
	r := &Runner{Log: t.Logf, Projects: func() []string { return []string{project} }}
	r.scanLeads()
	var d Draft
	for _, x := range ReadDrafts() {
		d = x
	}
	if calls != 1 || d.Kind != "LEAD" || d.State != "ready" || d.JID != lead || d.Reply != "demo sathi kadhi vel ahe sir?" {
		t.Fatalf("calls %d, draft %+v", calls, d)
	}
	if !strings.Contains(d.Note, "never sent on its own") {
		t.Errorf("note %q", d.Note)
	}
	r.scanLeads()
	if calls != 1 || len(ReadDrafts()) != 1 {
		t.Errorf("second scan checked again: %d calls", calls)
	}
	dropLeadDrafts(lead, "they wrote again")
	if x := ReadDrafts()[0]; x.State != "dropped" {
		t.Errorf("follow-up kept after they wrote: %+v", x)
	}
	if !strings.Contains(readFile(ContactNotesPath(lead)), "follow-up draft for you") {
		t.Error("contact log has no line")
	}

	// Switched off: no checks.
	_ = changeAuto(func(s *autoState) { s.LeadMarks = nil })
	_ = SetLeads(false)
	r.scanLeads()
	if calls != 1 {
		t.Error("checked while off")
	}
	// NONE: remembered, not asked again.
	_ = SetLeads(true)
	answer = "NONE\nWHY: active customer"
	r.scanLeads()
	r.scanLeads()
	if calls != 2 || !readAuto().LeadMarks[lead].Done {
		t.Errorf("NONE: %d calls, mark %+v", calls, readAuto().LeadMarks[lead])
	}
}

func TestChatHistory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CLAUDE_SQUAD_HOME", home)
	_ = os.MkdirAll(Dir(), 0o700)
	projects := t.TempDir()
	claudeProjectsDir = func() string { return projects }
	at := time.Now().Add(-time.Hour).Truncate(time.Second)
	chat := "919800000009@s.whatsapp.net"
	storeMessages(chat,
		Record{ID: "1", At: at.Add(-time.Minute), From: "Rajan", Text: "follow up arrow chahiye"},
		Record{ID: "2", At: at, FromMe: true, From: "me", Text: "ho gaya sir", ByCS: true, Tile: "cc_ps_3"})
	logSent(SentEntry{At: at, Chat: chat, Kind: "message", Text: "ho gaya sir", Tile: "cc_ps_3", Session: "sess-1", Dir: "/x/practice-stack"})
	_ = os.MkdirAll(filepath.Join(projects, "-x-practice-stack"), 0o700)
	ts := func(d time.Duration) string { return at.Add(d).UTC().Format(time.RFC3339) }
	transcript := `{"type":"user","timestamp":"` + ts(-30*time.Minute) + `","message":{"content":"reply to Rajan about the arrows"}}
{"type":"assistant","timestamp":"` + ts(-time.Minute) + `","message":{"content":[{"type":"text","text":"Built the collapsible arrows; telling Rajan it is done."}]}}
{"type":"user","timestamp":"` + ts(-time.Minute) + `","message":{"content":[{"type":"tool_result","content":"ok"}]}}
{"type":"assistant","timestamp":"` + ts(5*time.Minute) + `","message":{"content":[{"type":"text","text":"Rajan said ok; deploy pending."}]}}
`
	_ = os.WriteFile(filepath.Join(projects, "-x-practice-stack", "sess-1.jsonl"), []byte(transcript), 0o600)

	storeMessages(chat, Record{ID: "3", At: at.Add(time.Minute), FromMe: true, From: "me", Text: "typed by hand"})
	convo, sessions := chatHistory(chat, 14)
	if !strings.Contains(convo, "developer] typed by hand") {
		t.Errorf("hand-typed message credited to a session:\n%s", convo)
	}
	if !strings.Contains(convo, "developer, sent by session cc_ps_3 (practice-stack)] ho gaya sir") {
		t.Errorf("convo:\n%s", convo)
	}
	for _, want := range []string{"its task: reply to Rajan about the arrows", "why it wrote): Built the collapsible arrows", "latest report: Rajan said ok; deploy pending."} {
		if !strings.Contains(sessions, want) {
			t.Errorf("sessions missing %q:\n%s", want, sessions)
		}
	}
}

func readFile(p string) string {
	b, _ := os.ReadFile(p)
	return string(b)
}

func TestInternalRefsNeverAutoSent(t *testing.T) {
	for _, s := range []string{"ho gaya sir, #3951 me hai", "PR merge hote hi live", "cc_practice-stack_3 kar raha hai", "dev branch pe hai"} {
		if !internalRe.MatchString(s) {
			t.Errorf("not caught: %q", s)
		}
	}
	for _, s := range []string{"settings madhe ja sir", "1. seat add kara\n2. save kara", "prepaid plan madhe ahe"} {
		if internalRe.MatchString(s) {
			t.Errorf("customer text caught: %q", s)
		}
	}
}

func TestStopLeadAndScanNow(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
	key := "919800000001@s.whatsapp.net"
	StopLead(key)
	m := readAuto().LeadMarks[key]
	recs := []Record{{ID: "1", At: time.Now().Add(-5 * 24 * time.Hour), Text: "abhyasika"}}
	if due, _ := leadDue(recs, m, time.Now()); due {
		t.Error("dropped follow-up still due")
	}
	if due, _ := leadDue(append(recs, Record{ID: "2", At: time.Now().Add(time.Hour), Text: "hi"}), m, time.Now().Add(5*24*time.Hour)); !due {
		t.Error("they wrote again but stayed stopped")
	}
	r := &Runner{connectedAt: time.Now(), leadsAt: time.Now()}
	if r.leadScanDue() {
		t.Error("scan due right after linking")
	}
	if err := RequestLeadScan(); err != nil || !r.leadScanDue() || r.leadScanDue() {
		t.Error("scan now: not picked up once")
	}
	if LeadsLastRun() != "" {
		t.Error("last run shown before any scan")
	}
}

func TestUnanswered(t *testing.T) {
	now := time.Now()
	recs := []Record{{ID: "1", At: now.Add(-2 * time.Hour), FromMe: true}, {ID: "2", At: now.Add(-3 * time.Minute), Text: "Hi"}, {ID: "3", At: now.Add(-time.Minute), Text: "fees?"}}
	if got := unanswered(recs, now); len(got) != 2 || got[0].ID != "2" {
		t.Errorf("got %+v", got)
	}
	if unanswered(append(recs, Record{ID: "4", At: now, FromMe: true}), now) != nil {
		t.Error("answered chat counted")
	}
	if unanswered(recs, now.Add(2*time.Hour)) != nil {
		t.Error("old message counted")
	}
}

// A message that waited over a runner restart is answered on reconnect; one
// already handled, or too old, is left alone.
func TestResumeWaiting(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
	autoQuiet = 0
	fake := filepath.Join(t.TempDir(), "claude")
	_ = os.WriteFile(fake, []byte("#!/bin/sh\necho 'NONE'\n"), 0o755)
	project := t.TempDir()
	now := time.Now()
	fresh, old := "919800000101@s.whatsapp.net", "919800000102@s.whatsapp.net"
	for _, k := range []string{fresh, old} {
		_ = SetLink(Link{JID: k, Name: k[:6], Project: project, Mode: "auto"})
	}
	storeMessages(fresh, Record{ID: "f1", At: now.Add(-30 * time.Second), Text: "payment collection status?"})
	storeMessages(old, Record{ID: "o1", At: now.Add(-time.Hour), Text: "old"})
	// a draft whose writer died with the old runner does not block it
	addDraft(Draft{ID: "dead", JID: fresh, Key: fresh, At: now.Add(-20 * time.Second), State: "writing"})
	r := &Runner{Log: t.Logf, Claude: fake, connectedAt: now}
	r.resumeWaiting()
	var got []string
	for i := 0; i < 50 && len(got) == 0; i++ {
		time.Sleep(50 * time.Millisecond)
		for _, d := range ReadDrafts() {
			if d.State != "writing" && d.ID != "dead" {
				got = append(got, d.Key)
			}
		}
	}
	if len(got) != 1 || got[0] != fresh {
		t.Fatalf("resumed %v", got)
	}
	r.resumeWaiting() // handled now: not again
	time.Sleep(200 * time.Millisecond)
	if n := len(ReadDrafts()); n != 2 {
		t.Errorf("answered twice: %d drafts", n)
	}
}

// Claude failing (a usage limit before cs moves to the next account) is
// asked again; the reply still goes out.
func TestClaudeRetried(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
	old := claudeRetry
	claudeRetry = []time.Duration{10 * time.Millisecond, 10 * time.Millisecond}
	defer func() { claudeRetry = old }()
	dir := t.TempDir()
	fake := filepath.Join(dir, "claude")
	// fails the first time (prints a limit line), answers the second
	_ = os.WriteFile(fake, []byte("#!/bin/sh\nif [ -f "+dir+"/once ]; then echo NONE; exit 0; fi\ntouch "+dir+"/once\necho 'Claude usage limit reached'\nexit 1\n"), 0o755)
	d := Draft{ID: "r1", JID: "919800000201@s.whatsapp.net", Key: "919800000201@s.whatsapp.net", Chat: "R", Message: "ok", Project: dir, At: time.Now(), State: "writing"}
	addDraft(d)
	r := &Runner{Log: t.Logf, Claude: fake}
	r.writeDraft(d)
	if got := ReadDrafts()[0]; got.State != "dropped" {
		t.Fatalf("not retried: %+v", got)
	}
	if !strings.Contains(strings.Join(FeedTail(5), "\n"), "usage limit reached") {
		t.Error("the limit line is not in the live feed")
	}
}
