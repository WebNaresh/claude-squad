package whatsapp

import (
	"os"
	"strings"
	"testing"
	"time"
)

// A filed work ask leaves one start request per issue; taking them empties
// the queue; a day-old request is dropped.
func TestIssueStartRequests(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
	RequestIssueSession("/x/practice-stack", 3991, "Xlrate")
	RequestIssueSession("/x/practice-stack", 3991, "Xlrate") // same issue again
	RequestIssueSession("/x/abhyaiska", 12, "Jadhav")
	RequestIssueSession("/x/practice-stack", 0, "none") // no issue: nothing
	got := TakeIssueStarts(nil)
	if len(got) != 2 || got[0].Number+got[1].Number != 3991+12 {
		t.Fatalf("requests: %+v", got)
	}
	if again := TakeIssueStarts(nil); len(again) != 0 {
		t.Fatalf("taken twice: %+v", again)
	}
	RequestIssueSession("/x/practice-stack", 5, "old")
	f := issueStartDir() + "/practice-stack-5.json"
	old := time.Now().Add(-25 * time.Hour)
	b, _ := os.ReadFile(f)
	_ = os.WriteFile(f, []byte(string(b[:len(b)-1])+`,"at":"`+old.Format(time.RFC3339)+`"}`), 0o600)
	if got := TakeIssueStarts(nil); len(got) != 0 {
		t.Fatalf("day-old request started: %+v", got)
	}
}

// The weekly review's request waits while the project is full, for longer
// than a day; a client's request is never held.
func TestIssueStartWaitsForASlot(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
	full := func(IssueStart) bool { return true }
	RequestIssueSessionWhenFree("/x/practice-stack", 4203, "weekly review", false)
	RequestIssueSession("/x/practice-stack", 3991, "Xlrate")
	if got := TakeIssueStarts(full); len(got) != 1 || got[0].Number != 3991 {
		t.Fatalf("with the project full: %+v", got)
	}
	SaveIssueStart(IssueStart{Project: "/x/practice-stack", Number: 4203, At: time.Now().Add(-48 * time.Hour), WhenFree: true})
	if got := TakeIssueStarts(nil); len(got) != 1 || got[0].Number != 4203 {
		t.Fatalf("after a slot freed: %+v", got)
	}
}

func TestReviewStatusSaysItWaits(t *testing.T) {
	project, now := reviewHome(t)
	_ = SetLink(Link{JID: "1@s.whatsapp.net", Name: "Client", Project: project, Mode: "auto"})
	changeReview(func(s *reviewState) { s.Open[project], s.Done[project] = 7, now })
	RequestIssueSessionWhenFree(project, 7, "weekly review", false)
	if s := strings.Join(ReviewStatus(now), "\n"); !strings.Contains(s, "waits for a free session slot") {
		t.Fatalf("waiting not shown: %s", s)
	}
	TakeIssueStarts(nil)
	if s := strings.Join(ReviewStatus(now), "\n"); strings.Contains(s, "waits for a free session slot") {
		t.Fatalf("still waiting after it started: %s", s)
	}
}
