package whatsapp

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const pitchDoc = `# playbook

## Campaign

- What to pitch (pick ONE that fits what they said):
  - Admission, fees, renewals and attendance in one place; fee reminders go on
    WhatsApp by themselves.
  - Seat layout: see which seat is free at a glance.
  - Own WhatsApp number for student messages.
- Offer (message 3): help on WhatsApp.

## When they already use something else (compare)

Ask ONE question at a time.

- Fee reminders go on WhatsApp by themselves.
- Drag-and-drop seat layout.
- Face scan or fingerprint attendance.

Source: the compare page.
`

func TestPitchLists(t *testing.T) {
	lists := pitchLists(strings.Split(pitchDoc, "\n"))
	if len(lists) != 2 || len(lists[0]) != 3 || len(lists[1]) != 3 {
		t.Fatalf("lists: %+v", lists)
	}
	if !strings.HasSuffix(lists[0][0].text, "WhatsApp by themselves.") {
		t.Errorf("wrapped bullet not joined: %q", lists[0][0].text)
	}
	// the real abhyaiska playbook, when it is on this Mac
	if b, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), "coding-line/abhyaiska", SupportDoc)); err == nil {
		if got := pitchLists(strings.Split(string(b), "\n")); len(got) != 2 || len(got[0]) < 3 || len(got[1]) < 5 {
			t.Errorf("abhyaiska playbook: found %d lists", len(got))
		}
	}
}

func TestParsePitchMap(t *testing.T) {
	m := parsePitchMap("1: 2\n2: 0\n3 - 3\n9: 1\nnoise", 3, 3)
	if m[0] != 1 || m[2] != 2 || len(m) != 2 {
		t.Errorf("got %v", m)
	}
}

func TestPitchKeep(t *testing.T) {
	scores := []pitchScore{{Sent: 8, Positive: 0}, {Sent: 5, Positive: 3}, {Sent: 0}}
	if got := pitchKeep([]int{0, 1, 2}, scores, 3); fmt.Sprint(got) != "[1 2]" {
		t.Errorf("got %v, want [1 2]: loser dropped, winner first", got)
	}
	if got := pitchKeep([]int{0, 1, 2}, scores, 1); fmt.Sprint(got) != "[1 2 0]" {
		t.Errorf("got %v: no point earned %d positives yet, nothing dropped", got, pitchMinBest)
	}
	two := []pitchScore{{Sent: 8}, {Sent: 9}, {Sent: 4, Positive: 2}}
	if got := pitchKeep([]int{0, 1}, two, 2); len(got) != 2 {
		t.Errorf("a list keeps two points: %v", got)
	}
}

// A lead got 8 messages on the seat layout (no answer) and 4 on fee
// reminders (all answered): the seat point is deleted from both lists, fee
// reminders go first, and nothing new is written.
func TestPitchLearnProject(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
	project := t.TempDir()
	_ = os.MkdirAll(filepath.Join(project, "docs"), 0o700)
	_ = os.WriteFile(filepath.Join(project, SupportDoc), []byte(pitchDoc), 0o600)
	now := time.Date(2026, 12, 15, 18, 0, 0, 0, ist)
	key := "919800000001@s.whatsapp.net"
	_ = changeCamp(func(s *campState) {
		s.Leads[key] = &CampLead{Key: key, Project: project, Added: now.AddDate(0, 0, -20)}
	})
	at := now.AddDate(0, 0, -10)
	for i := 0; i < 8; i++ {
		at = at.Add(time.Hour)
		storeMessages(key, Record{ID: fmt.Sprintf("s%d", i), At: at, FromMe: true, Text: "seat layout drag-drop se banta hai kya sir?"})
	}
	for i := 0; i < 4; i++ {
		at = at.Add(time.Hour)
		storeMessages(key, Record{ID: fmt.Sprintf("f%d", i), At: at, FromMe: true, Text: "fee reminder WhatsApp pe apne aap jaata hai kya?"},
			Record{ID: fmt.Sprintf("a%d", i), At: at.Add(time.Minute), Text: "haan batao"})
	}
	old := mapPitchFn
	mapPitchFn = func(_ string, points []string, msgs []pitchSent) (map[int]int, error) {
		m := map[int]int{}
		for i, s := range msgs {
			if strings.Contains(s.Text, "seat") {
				m[i] = 1 // the Campaign list's seat point
			} else {
				m[i] = 0
			}
		}
		return m, nil
	}
	t.Cleanup(func() { mapPitchFn = old })
	run, err := pitchLearnProject("claude", project, now)
	if err != nil || run == nil {
		t.Fatalf("run %v err %v", run, err)
	}
	b, _ := os.ReadFile(filepath.Join(project, SupportDoc))
	doc := string(b)
	if strings.Contains(doc, "  - Seat layout: see which seat") {
		t.Error("losing point still in the Campaign list")
	}
	if len(run.Removed) != 1 || run.Removed[0].Sent != 8 {
		t.Errorf("removed: %+v", run.Removed)
	}
	if !strings.Contains(doc, "- Drag-and-drop seat layout.") {
		t.Error("compare list's point was untried, must stay")
	}
	if !strings.Contains(doc, pitchResultsHd) || !strings.Contains(doc, "sent 4, positive answers 4") {
		t.Errorf("results section missing:\n%s", doc)
	}
	if !strings.Contains(doc, "- Offer (message 3)") || !strings.Contains(doc, "Source: the compare page.") {
		t.Error("lines around the lists were lost")
	}
	// second run: same data, nothing more to remove, file stable
	run2, _ := pitchLearnProject("claude", project, now)
	if len(run2.Removed) != 0 {
		t.Errorf("second run removed %+v", run2.Removed)
	}
}

func TestPitchTooFew(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	project := t.TempDir()
	_ = os.MkdirAll(filepath.Join(project, "docs"), 0o700)
	_ = os.WriteFile(filepath.Join(project, SupportDoc), []byte(pitchDoc), 0o600)
	run, _ := pitchLearnProject("claude", project, time.Now())
	b, _ := os.ReadFile(filepath.Join(project, SupportDoc))
	if run == nil || !strings.Contains(run.Note, "too few") || string(b) != pitchDoc {
		t.Errorf("run %+v; playbook must stay unchanged", run)
	}
}

func TestCodeCheckParse(t *testing.T) {
	sure, reply, fact := parseCodeCheck("SURE\nREPLY: sir, check kiya: face attendance bhi hai\nFACT: Attendance: face scan or fingerprint")
	if !sure || !strings.HasPrefix(reply, "sir, check kiya") || fact == "" {
		t.Errorf("%v %q %q", sure, reply, fact)
	}
	if s, _, f := parseCodeCheck("UNSURE\nREPLY: x\nFACT: none"); s || f != "" {
		t.Error("unsure / none")
	}
	// the steps after the first line go out too (2026-12-28)
	s, rep, f := parseCodeCheck("SURE\nREPLY: sir, ho jata hai. Steps:\n1. Entry & Exit kholo\n\n2. Add Device dabao\nFACT: Add Device")
	if !s || rep != "sir, ho jata hai. Steps:\n1. Entry & Exit kholo\n\n2. Add Device dabao" || f != "Add Device" {
		t.Errorf("several lines: %v %q %q", s, rep, f)
	}
	if s, _, _ := parseCodeCheck("SURE\nREPLY: sir, ho jata hai. Steps:\nFACT: x"); s {
		t.Error("a reply that stops at Steps: counted as sure")
	}
	if s, _, _ := parseCodeCheck("SURE\nREPLY: sir, ho jata hai\n\nI checked the device list for this."); s {
		t.Error("Claude's own remark after the reply counted as sure")
	}
	for text, want := range map[string]bool{
		"face ka check karke batata hun sir": true,
		"check karke steps bhejta hun":       true,
		"ha sir, hota hai":                   false,
	} {
		if holdingReply(text) != want {
			t.Errorf("holdingReply(%q) != %v", text, want)
		}
	}
}

func TestAddCheckedFact(t *testing.T) {
	project := t.TempDir()
	_ = os.MkdirAll(filepath.Join(project, "docs"), 0o700)
	p := filepath.Join(project, SupportDoc)
	_ = os.WriteFile(p, []byte("# playbook\n\n## Never\n- x\n"), 0o600)
	if err := addCheckedFact(project, "Attendance: face scan"); err != nil {
		t.Fatal(err)
	}
	if err := addCheckedFact(project, "attendance: FACE scan"); err == nil {
		t.Error("same fact twice")
	}
	_ = addCheckedFact(project, "Several branches")
	b, _ := os.ReadFile(p)
	s := string(b)
	if strings.Count(s, checkedHead) != 1 || !strings.Contains(s, "- Attendance: face scan") || !strings.Contains(s, "- Several branches") {
		t.Errorf("got:\n%s", s)
	}
}

// Not sure → a draft waits for the developer; nothing is sent.
func TestCodeCheckUnsureDrafts(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
	old := runCodeCheckFn
	runCodeCheckFn = func(string, Draft, string) (string, error) { return "UNSURE\nREPLY: sir, shayad hai", nil }
	t.Cleanup(func() { runCodeCheckFn = old })
	r := &Runner{}
	d := Draft{ID: "m1", JID: "919800000002@s.whatsapp.net", Chat: "Test", Message: "face hai kya", Project: t.TempDir()}
	r.codeCheck(d, d.JID, time.Now().Add(-time.Minute))
	var got *Draft
	for _, x := range ReadDrafts() {
		if x.ID == "m1-check" {
			x := x
			got = &x
		}
	}
	if got == nil || got.State != "ready" || got.Reply != "sir, shayad hai" {
		t.Errorf("draft: %+v", got)
	}
}

// A link Claude made up is held for the developer, never sent on its own.
func TestCodeCheckHoldsUnknownLink(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
	old := runCodeCheckFn
	runCodeCheckFn = func(string, Draft, string) (string, error) {
		return "SURE\nREPLY: sir, ye lijiye https://amzn.to/madeup1\nFACT: none", nil
	}
	t.Cleanup(func() { runCodeCheckFn = old })
	d := Draft{ID: "m2", JID: "919800000003@s.whatsapp.net", Chat: "Test", Message: "link do", Project: t.TempDir()}
	(&Runner{}).codeCheck(d, d.JID, time.Now().Add(-time.Minute))
	for _, x := range ReadDrafts() {
		if x.ID == "m2-check" {
			if x.State != "ready" || !strings.Contains(x.Note, "not in the playbook") {
				t.Errorf("draft: %+v", x)
			}
			return
		}
	}
	t.Error("no draft")
}

// The code check runs in a copy that holds only tracked source and docs.
func TestCodeSandbox(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	repo := t.TempDir()
	run := func(a ...string) {
		if out, err := exec.Command("git", append([]string{"-C", repo}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	run("init", "-q")
	for name, body := range map[string]string{"app/page.tsx": "x", "docs/a.md": "y", ".env": "KEY=1", "config/secrets.ts": "k", "creds.json": "{}"} {
		_ = os.MkdirAll(filepath.Dir(filepath.Join(repo, name)), 0o700)
		_ = os.WriteFile(filepath.Join(repo, name), []byte(body), 0o600)
	}
	run("add", "-A")
	old := codeBoxRoot
	root := t.TempDir()
	codeBoxRoot = func() string { return root }
	t.Cleanup(func() { codeBoxRoot = old })
	box, err := codeSandbox(repo)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"app/page.tsx": true, "docs/a.md": true, ".env": false, "config/secrets.ts": false, "creds.json": false} {
		_, err := os.Stat(filepath.Join(box, name))
		if (err == nil) != want {
			t.Errorf("%s in sandbox = %v, want %v", name, err == nil, want)
		}
	}
}

func TestPendingFacts(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
	project := t.TempDir()
	_ = os.MkdirAll(filepath.Join(project, "docs"), 0o700)
	_ = os.WriteFile(filepath.Join(project, SupportDoc), []byte("# playbook\n"), 0o600)
	if addPendingFact(project, "Attendance: face scan", "Abhishek") != 1 || addPendingFact(project, "attendance: FACE scan", "x") != 0 {
		t.Fatal("queue / dedupe")
	}
	b, _ := os.ReadFile(filepath.Join(project, SupportDoc))
	if strings.Contains(string(b), "face scan") {
		t.Fatal("a pending fact must not reach the playbook")
	}
	if _, err := DecideFact(1, true); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(filepath.Join(project, SupportDoc))
	if !strings.Contains(string(b), "Attendance: face scan") || len(PendingFacts()) != 0 {
		t.Errorf("after add: %s", b)
	}
}
