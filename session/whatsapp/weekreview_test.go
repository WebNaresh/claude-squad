package whatsapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func reviewHome(t *testing.T) (project string, now time.Time) {
	t.Helper()
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	project = filepath.Join(t.TempDir(), "proj")
	_ = os.MkdirAll(filepath.Join(project, "docs"), 0o755)
	_ = os.MkdirAll(Dir(), 0o700)
	if err := os.WriteFile(filepath.Join(project, SupportDoc), []byte("# Playbook\nThe library opens Fees from the menu.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return project, time.Now()
}

func TestReviewDue(t *testing.T) {
	loc := time.FixedZone("IST", 19800)
	sun := time.Date(2026, 12, 27, 12, 0, 0, 0, loc)
	s := reviewState{}
	if reviewDue(s, "p", sun) {
		t.Fatal("due before the first look was saved")
	}
	s.Since = sun
	if reviewDue(s, "p", sun.Add(time.Hour)) {
		t.Fatal("due on the day it was built")
	}
	if reviewDue(s, "p", time.Date(2026, 12, 28, 9, 59, 0, 0, loc)) || !reviewDue(s, "p", time.Date(2026, 12, 28, 10, 0, 0, 0, loc)) {
		t.Fatal("not due from Monday 10:00")
	}
	s.Done = map[string]time.Time{"p": time.Date(2026, 12, 28, 10, 5, 0, 0, loc)}
	if reviewDue(s, "p", time.Date(2027, 1, 3, 23, 0, 0, 0, loc)) || !reviewDue(s, "p", time.Date(2027, 1, 5, 8, 0, 0, 0, loc)) {
		t.Fatal("once a week, and a missed Monday is made up")
	}
}

// What the review sees: your edit, your delete, an answer you beat it to.
func TestReviewCases(t *testing.T) {
	project, now := reviewHome(t)
	at := now.Add(-24 * time.Hour)
	add := func(id, state, reply string, f func(*Draft)) {
		d := Draft{ID: id, JID: id, Key: id, Chat: "Olivia Fernandes", Project: project, Message: "q " + id, Reply: reply, State: state, At: at, By: "Cloudflare"}
		if f != nil {
			f(&d)
		}
		addDraft(d)
	}
	add("a", "auto", "open Fees", func(d *Draft) { d.SentID = "m1" })
	storeMessages("a", Record{ID: "m1", At: at.Add(time.Minute), FromMe: true, ByCS: true, Text: "open Fees"},
		Record{ID: "m2", At: at.Add(2 * time.Minute), Text: "it is not there"})
	add("b", "sent", "mine", func(d *Draft) { d.Wrote = "the AI's" })
	add("c", "dropped", "", nil)                                     // nothing was written
	add("d", "dropped", "", func(d *Draft) { d.Wrote = "too late" }) // you answered first
	add("g", "dropped", "waited", nil)                               // you answered while the draft waited
	add("e", "undone", "bad", nil)
	add("f", "ready", "nudge", func(d *Draft) { d.Kind = "LEAD" })
	add("old", "auto", "x", func(d *Draft) { d.At = now.Add(-9 * 24 * time.Hour) })
	cases, _ := reviewCases(project, now.Add(-reviewWindow), now)
	got := map[string]reviewCase{}
	for _, c := range cases {
		got[strings.TrimPrefix(c.Asked, "q ")] = c
	}
	if len(got) != 5 {
		t.Fatalf("cases: %+v", got)
	}
	if a := got["a"]; len(a.After) != 1 || a.After[0] != "client: it is not there" || a.By != "Cloudflare" {
		t.Errorf("after the reply: %+v", a)
	}
	if b := got["b"]; b.Answered != "the AI's" || b.Instead != "mine" {
		t.Errorf("your edit: %+v", b)
	}
	if got["d"].Answered != "too late" || got["g"].Answered != "waited" || !got["e"].bad {
		t.Errorf("answered first / deleted: %+v", got)
	}
}

func TestReviewFilesOnceAndHoldsPlaybook(t *testing.T) {
	project, now := reviewHome(t)
	r := &Runner{Log: func(string, ...any) {}}
	addDraft(Draft{ID: "a", JID: "a", Key: "a", Chat: "Olivia Library", From: "Olivia", Project: project, Message: "where", Reply: "there", State: "auto", At: now.Add(-time.Hour)})

	oJudge, oFile, oTitle, oDone, oPriv, oComment, oStart := judgeWeekFn, fileIssue, issueByTitle, issueDone, repoPrivate, commentIssue, RequestIssueSessionWhenFree
	defer func() {
		judgeWeekFn, fileIssue, issueByTitle, issueDone, repoPrivate, commentIssue, RequestIssueSessionWhenFree = oJudge, oFile, oTitle, oDone, oPriv, oComment, oStart
	}()
	problems := ""
	judgeWeekFn = func(string, string, []reviewCase) (reviewVerdict, error) {
		return parseVerdict(`ok {"cases":[{"n":1,"asked":"Olivia asked | @x","answered":"b","after":"c"}],"problems":[`+problems+`]}`, 1)
	}
	var bodies []string
	var comments, starts int
	fileIssue = func(_, title, body string) (int, error) { bodies = append(bodies, title+"\n"+body); return 7, nil }
	issueByTitle = func(string, string) (int, error) { return 0, nil }
	commentIssue = func(string, int, string) error { comments++; return nil }
	RequestIssueSessionWhenFree = func(_ string, _ int, _ string, again bool) {
		starts++
		if again != (starts > 1) {
			t.Errorf("start %d: again = %v", starts, again)
		}
	}

	if _, err := r.reviewProject(project, now); err != nil || len(bodies) != 0 || fileExists(heldPlaybook(project)) {
		t.Fatalf("a good week filed an issue: %v %v", err, bodies)
	}
	problems = `{"cases":[1,99],"wrong":"Olivia at the library was told +91 98765 43210, see #12","fix":"say x@y.com","where":"playbook"}`
	repoPrivate = func(string) error { return os.ErrPermission }
	if _, err := r.reviewProject(project, now); err == nil || len(bodies) != 0 || fileExists(heldPlaybook(project)) {
		t.Fatalf("filed in a repo that is not private: %v %v", err, bodies)
	}
	repoPrivate = func(string) error { return nil }
	if _, err := r.reviewProject(project, now); err != nil || len(bodies) != 1 || starts != 1 {
		t.Fatalf("not filed: %v %v", err, bodies)
	}
	for _, no := range []string{"Olivia", "98765", "#12", "x@y.com", "@x", "99"} {
		if strings.Contains(bodies[0], no) {
			t.Errorf("%q reached the issue:\n%s", no, bodies[0])
		}
	}
	if !strings.Contains(bodies[0], "(name) at the library") {
		t.Errorf("an ordinary word was hidden:\n%s", bodies[0])
	}
	// the session's edit doesn't reach clients yet; a fact you approve does
	p := filepath.Join(project, SupportDoc)
	_ = os.WriteFile(p, []byte("# Playbook\nNEW RULE\n"), 0o644)
	if err := addCheckedFact(project, "The export is a CSV."); err != nil {
		t.Fatal(err)
	}
	if s := playbookText(project); strings.Contains(s, "NEW RULE") || !strings.Contains(s, "export is a CSV") {
		t.Fatalf("replies read: %s", s)
	}
	// still open next week: a comment, not a second issue
	if _, err := r.reviewProject(project, now.Add(time.Minute)); err != nil || len(bodies) != 1 || comments != 1 || starts != 2 {
		t.Fatalf("second issue: %v issues=%d comments=%d", err, len(bodies), comments)
	}
	// closed by hand, not merged: the edit still waits for you
	issueDone = func(string, int) (bool, string, error) { return true, "", nil }
	r.reviewTick(now)
	if s := playbookText(project); strings.Contains(s, "NEW RULE") || len(readReview().Open) != 0 {
		t.Fatalf("an unmerged edit went live: %s", s)
	}
	changeReview(func(s *reviewState) { s.Open[project] = 8 })
	// merged, but the file here has a rule the PR did not
	file := filepath.Join(project, SupportDoc)
	now0, _ := os.ReadFile(file)
	issueDone = func(string, int) (bool, string, error) { return true, string(now0), nil }
	_ = os.WriteFile(file, append(append([]byte{}, now0...), "\nSNEAKED IN\n"...), 0o644)
	r.reviewTick(now)
	if s := playbookText(project); strings.Contains(s, "SNEAKED") || len(readReview().Open) != 1 {
		t.Fatalf("an edit outside the merged PR went live: %s", s)
	}
	_ = os.WriteFile(file, now0, 0o644)
	SetReview(false)
	if !strings.Contains(ReviewStatus(now)[0], "OFF") {
		t.Error("switched off, not shown")
	}
	r.reviewTick(now)
	if s := playbookText(project); !strings.Contains(s, "NEW RULE") || len(readReview().Open) != 0 {
		t.Fatalf("after the merge replies still read: %s", s)
	}
}

func TestApprovedPlaybook(t *testing.T) {
	project, _ := reviewHome(t)
	file := filepath.Join(project, SupportDoc)
	if err := holdPlaybook(project); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(heldPlaybook(project), []byte("# P\nold rule\nfact you approved\n"), 0o600)
	merged := "# P\n## Always\nrule a\n## Never\nrule b\n"
	for text, want := range map[string]bool{
		merged:                       true,
		merged + "fact you approved": true,
		merged + "sneaked in":        false,
		"# P\n## Always\nrule b\n## Never\nrule a\n": false, // moved to the other heading
		"# P\n## Always\nrule a\n## Never\n":         false, // a merged rule is missing
		"# P\nold rule\nfact you approved\n":         false, // not pulled yet
	} {
		_ = os.WriteFile(file, []byte(text), 0o600)
		if approvedPlaybook(project, merged) != want {
			t.Errorf("want %v for %q", want, text)
		}
	}
}
