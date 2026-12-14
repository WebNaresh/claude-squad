package app

// WhatsApp work asks start their session at once (user, 2026-12-14). The
// WhatsApp runner files the issue and leaves a request
// (whatsapp.RequestIssueSession); every auto tick the screen takes the
// requests, looks the issues up and queues them exactly as Enter in the
// issue picker does, past the session limit: a client was told "will update
// you".

import (
	"claude-squad/session"
	"claude-squad/session/whatsapp"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"

	tea "github.com/charmbracelet/bubbletea"
)

type waIssueStartsMsg struct {
	issues []queuedIssue
	failed []string
}

// takeWhatsAppIssues reads the waiting requests and fetches their issues.
func takeWhatsAppIssues() tea.Cmd {
	reqs := whatsapp.TakeIssueStarts()
	if len(reqs) == 0 {
		return nil
	}
	return func() tea.Msg {
		var msg waIssueStartsMsg
		for _, r := range reqs {
			is, err := fetchIssue(r.Project, r.Number)
			if err != nil {
				msg.failed = append(msg.failed, fmt.Sprintf("#%d (%s): %v", r.Number, filepath.Base(r.Project), err))
				continue
			}
			msg.issues = append(msg.issues, queuedIssue{project: r.Project, issue: is})
		}
		return msg
	}
}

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
		if _, err := session.QueueIssueSession(q.project, q.issue); err != nil {
			logEvent("whatsapp work ask: could not open #%d's tile: %v", q.issue.Number, err)
			continue
		}
		m.issueQueue = append(m.issueQueue, q)
		started = append(started, "#"+strconv.Itoa(q.issue.Number))
		logEvent("whatsapp work ask: queued #%d in %s (a client is waiting)", q.issue.Number, filepath.Base(q.project))
	}
	if len(started) == 0 {
		if len(msg.failed) > 0 { // say it: a client is waiting on it
			return m.handleError(fmt.Errorf("WhatsApp work ask: could not start a session on %s", msg.failed[0]))
		}
		return nil
	}
	if list, _, err := session.ListExternalSessions(); err == nil {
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
