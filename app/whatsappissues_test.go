package app

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"claude-squad/session"
	"claude-squad/session/whatsapp"
)

// A weekly review's issue never makes a 7th session on a limit of 6: it waits
// before GitHub is asked, and again if the slot was taken meanwhile.
func TestReviewIssueWaitsForASlot(t *testing.T) {
	m, project := autoHome(t, defaultMaxSessions, 0, 0)
	whatsapp.RequestIssueSessionWhenFree(project, 4203, "weekly review", false)
	if m.takeWhatsAppIssues() != nil {
		t.Fatal("started with every slot taken")
	}

	six := m.list.ExternalSessions()
	oldFetch, oldClosed, oldList := fetchIssue, issueClosed, listExternal
	defer func() { fetchIssue, issueClosed, listExternal = oldFetch, oldClosed, oldList }()
	fetchIssue = func(_ string, n int) (session.Issue, error) { return session.Issue{Number: n}, nil }
	issueClosed = func(string, int) (bool, error) { return false, nil }
	listExternal = func() ([]*session.ExternalSession, map[string]string, error) { return six, nil, nil }

	m.list.SetExternal(six[:5]) // a slot frees
	cmd := m.takeWhatsAppIssues()
	if cmd == nil {
		t.Fatal("not started with a slot free")
	}
	m.startWhatsAppIssues(cmd().(waIssueStartsMsg)) // the runner took the slot meanwhile
	if len(m.issueQueue) != 0 {
		t.Fatal("queued past the limit")
	}
	if got := whatsapp.TakeIssueStarts(nil); len(got) != 1 || got[0].Number != 4203 {
		t.Fatalf("the request was lost: %+v", got)
	}
}

// A client's work ask still starts at once (user, 2026-12-14), and a review
// issue that is already on a PR isn't started a second time.
func TestClientAskIgnoresTheLimit(t *testing.T) {
	m, project := autoHome(t, defaultMaxSessions, 0, 0)
	whatsapp.RequestIssueSession(project, 3991, "Xlrate")
	if m.takeWhatsAppIssues() == nil {
		t.Fatal("a client's ask waited for a slot")
	}
	m, project = autoHome(t, 1, 0, 0)
	m.issueCache[project] = []session.Issue{{Number: 7, PR: 951}}
	whatsapp.SaveIssueStart(whatsapp.IssueStart{Project: project, Number: 7, At: time.Now(), WhenFree: true})
	if m.takeWhatsAppIssues() != nil {
		t.Fatal("started an issue that is already on a PR")
	}
}

// The runner gives the next free slot to the issue that already waits for one.
func TestWaitingReviewStartsFirst(t *testing.T) {
	_, project := autoHome(t, 0, 0, 0)
	issues := []session.Issue{{Number: 1}, {Number: 2}, {Number: 3}}
	whatsapp.RequestIssueSessionWhenFree(project, 3, "weekly review", false)
	got := startOrder(project, issues)
	if got[0].Number != 3 || got[1].Number != 1 || got[2].Number != 2 {
		t.Fatalf("order: %+v", got)
	}
}

// A waiting review also keeps to the issues-per-PR limit and to /skip; last
// week's review, already on the PR, still gets a session for new findings.
func TestReviewIssueOtherLimits(t *testing.T) {
	m, project := autoHome(t, 1, autoMaxPerPR(""), 1)
	whatsapp.RequestIssueSessionWhenFree(project, 200, "weekly review", false)
	if m.takeWhatsAppIssues() != nil || !whatsapp.WaitingForSlot(project)[200] {
		t.Fatal("a full PR: want it held")
	}
	whatsapp.RequestIssueSessionWhenFree(project, 100, "weekly review", true)
	if m.takeWhatsAppIssues() == nil {
		t.Fatal("new findings on last week's issue got no session")
	}

	m, project = autoHome(t, 1, 0, 1)
	setSkipped(t, project, 200)
	whatsapp.RequestIssueSessionWhenFree(project, 200, "weekly review", false)
	if m.takeWhatsAppIssues() != nil || whatsapp.WaitingForSlot(project)[200] {
		t.Fatal("a skipped issue: want the request dropped")
	}
}

func setSkipped(t *testing.T, project string, n int) {
	t.Helper()
	f := skippedFile(project)
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f, []byte(fmt.Sprintf("[%d]", n)), 0o644); err != nil {
		t.Fatal(err)
	}
}
