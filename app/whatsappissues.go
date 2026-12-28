package app

// WhatsApp work asks start their session at once (user, 2026-12-14). The
// WhatsApp runner files the issue and leaves a request
// (whatsapp.RequestIssueSession); every auto tick the screen takes the
// requests, looks the issues up and queues them exactly as Enter in the
// issue picker does, past the session limit: a client was told "will update
// you". The weekly review's issue has no client waiting (WhenFree): it starts
// only when the project is under its limit and its PR has room.

import (
	"claude-squad/session"
	"claude-squad/session/whatsapp"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"

	tea "github.com/charmbracelet/bubbletea"
)

type waIssueStartsMsg struct {
	issues []queuedIssue
	failed []string
	// whenFree: the requests behind the issues that must stay within the
	// session limit, by project#number.
	whenFree map[string]whatsapp.IssueStart
}

func issueKey(project string, n int) string { return fmt.Sprint(project, "#", n) }

// listExternal is swapped in tests: the real one lists the user's sessions.
var listExternal = session.ListExternalSessions

// holdForSlot: r's project has no free session slot now, or its PR has no
// room for one more issue. A request that is done with isn't held: taking it
// then only drops it.
func (m *home) holdForSlot(r whatsapp.IssueStart) bool {
	if !m.sessionsLoaded {
		return true
	}
	if m.startDone(r) != "" {
		return false
	}
	if m.autoRunning(r.Project) >= sessionLimit(r.Project) {
		return true
	}
	issues := m.issueCache[r.Project]
	if issueOnPR(issues, r.Number) {
		return false // it takes no new place on the PR
	}
	room, _ := prRoom(r.Project, issues)
	return room-joining(issues, m.ownBusyIssues(r.Project)) <= 0
}

func issueOnPR(issues []session.Issue, n int) bool {
	return slices.ContainsFunc(issues, func(is session.Issue) bool { return is.Number == n && is.PR > 0 })
}

// startDone says why a request that waited has nothing left to start ("" =
// it still has): meanwhile you skipped the issue, or it got its session some
// other way (also in a copy of the project).
func (m *home) startDone(r whatsapp.IssueStart) string {
	switch {
	case readSkipped(r.Project)[r.Number]:
		return "is skipped"
	case m.busyIssues(r.Project)[r.Number], m.issueQueued(r.Project, r.Number):
		return "already has its session"
	case !r.Again && issueOnPR(m.issueCache[r.Project], r.Number):
		return "is already on a PR"
	}
	return ""
}

// takeWhatsAppIssues reads the waiting requests and fetches their issues.
func (m *home) takeWhatsAppIssues() tea.Cmd {
	var reqs []whatsapp.IssueStart
	for _, r := range whatsapp.TakeIssueStarts(m.holdForSlot) {
		if r.WhenFree {
			if why := m.startDone(r); why != "" {
				logEvent("whatsapp %s: #%d in %s %s; not started", r.Chat, r.Number, filepath.Base(r.Project), why)
				continue
			}
		}
		reqs = append(reqs, r)
	}
	if len(reqs) == 0 {
		return nil
	}
	return func() tea.Msg {
		msg := waIssueStartsMsg{whenFree: map[string]whatsapp.IssueStart{}}
		for _, r := range reqs {
			if r.WhenFree { // it may have waited for days
				if closed, err := issueClosed(r.Project, r.Number); err == nil && closed {
					continue
				}
			}
			is, err := fetchIssue(r.Project, r.Number)
			if err != nil {
				msg.failed = append(msg.failed, fmt.Sprintf("#%d (%s): %v", r.Number, filepath.Base(r.Project), err))
				continue
			}
			if r.WhenFree {
				msg.whenFree[issueKey(r.Project, r.Number)] = r
			}
			msg.issues = append(msg.issues, queuedIssue{project: r.Project, issue: is})
		}
		return msg
	}
}

var issueClosed = session.IssueClosed

// fetchIssue reads one issue the way the picker lists them.
var fetchIssue = func(project string, n int) (session.Issue, error) {
	cmd := exec.Command("gh", "issue", "view", strconv.Itoa(n), "--json", "number,title,url,body,createdAt")
	cmd.Dir = project
	out, err := cmd.Output()
	if err != nil {
		return session.Issue{}, fmt.Errorf("gh issue view: %w", err)
	}
	var is session.Issue
	if err := json.Unmarshal(out, &is); err != nil || is.Number == 0 {
		return session.Issue{}, fmt.Errorf("gh gave no issue")
	}
	return is, nil
}

// startWhatsAppIssues queues the fetched issues (skipping ones already
// queued or running) and starts the queue if it was idle.
func (m *home) startWhatsAppIssues(msg waIssueStartsMsg) tea.Cmd {
	for _, f := range msg.failed {
		logEvent("whatsapp work ask: could not start a session on %s", f)
	}
	idle := m.issueJob == nil && len(m.issueQueue) == 0
	var started []string
	for _, q := range msg.issues {
		if m.issueQueued(q.project, q.issue.Number) {
			continue
		}
		why := "a client is waiting"
		if r, ok := msg.whenFree[issueKey(q.project, q.issue.Number)]; ok {
			// Count again: the background runner may have taken the slot
			// while GitHub was asked.
			if list, _, err := listExternal(); err == nil {
				m.setExternalSessions(list)
			}
			if m.holdForSlot(r) {
				whatsapp.SaveIssueStart(r)
				continue
			}
			if m.startDone(r) != "" {
				continue
			}
			why = r.Chat + ", a slot is free"
		}
		if _, err := session.QueueIssueSession(q.project, q.issue); err != nil {
			logEvent("whatsapp work ask: could not open #%d's tile: %v", q.issue.Number, err)
			continue
		}
		m.issueQueue = append(m.issueQueue, q)
		started = append(started, "#"+strconv.Itoa(q.issue.Number))
		logEvent("whatsapp work ask: queued #%d in %s (%s)", q.issue.Number, filepath.Base(q.project), why)
	}
	if len(started) == 0 {
		if len(msg.failed) > 0 { // say it: a client is waiting on it
			return m.handleError(fmt.Errorf("WhatsApp work ask: could not start a session on %s", msg.failed[0]))
		}
		return nil
	}
	if list, _, err := listExternal(); err == nil {
		m.setExternalSessions(list)
	}
	cmds := []tea.Cmd{m.handleError(fmt.Errorf("WhatsApp work ask: started a session on %v", started)), m.refreshGrid()}
	if idle {
		cmds = append(cmds, m.issueTick(0))
	}
	return tea.Batch(cmds...)
}

// issueQueued: the issue is already waiting, starting or running.
func (m *home) issueQueued(project string, n int) bool {
	if m.issueJob != nil && m.issueJob.project == project && m.issueJob.issue.Number == n {
		return true
	}
	for _, q := range m.issueQueue {
		if q.project == project && q.issue.Number == n {
			return true
		}
	}
	return m.claudeRunningIn(session.IssueSessionName(project, n))
}

// startOrder is the picker's order, with an issue that already waits for a
// slot (the weekly review's) in front: each freed slot would otherwise go to
// the next issue somebody asked for, and it would never start.
func startOrder(project string, issues []session.Issue) []session.Issue {
	out := session.ByPriority(issues, session.Me(project), readPrefs(project).Pinned)
	waiting := whatsapp.WaitingForSlot(project)
	first := func(is session.Issue) int {
		if waiting[is.Number] {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(out, func(a, b session.Issue) int { return first(a) - first(b) })
	return out
}
