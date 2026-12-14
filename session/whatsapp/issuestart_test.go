package whatsapp

import (
	"os"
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
	got := TakeIssueStarts()
	if len(got) != 2 || got[0].Number+got[1].Number != 3991+12 {
		t.Fatalf("requests: %+v", got)
	}
	if again := TakeIssueStarts(); len(again) != 0 {
		t.Fatalf("taken twice: %+v", again)
	}
	RequestIssueSession("/x/practice-stack", 5, "old")
	f := issueStartDir() + "/practice-stack-5.json"
	old := time.Now().Add(-25 * time.Hour)
	b, _ := os.ReadFile(f)
	_ = os.WriteFile(f, []byte(string(b[:len(b)-1])+`,"at":"`+old.Format(time.RFC3339)+`"}`), 0o600)
	if got := TakeIssueStarts(); len(got) != 0 {
		t.Fatalf("day-old request started: %+v", got)
	}
}
