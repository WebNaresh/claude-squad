package app

import (
	"context"

	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"claude-squad/session"
)

// Copies of one repo (session/siblings.go): "practice-stack" and
// "practice-stack copy" open as two projects so two batches of issues run
// at once. Each folder is its own lane: its own branch and PR, issues the
// other one runs are busy here too, and Claude in one never touches the
// other folder (a copy's #2876 session copied its files into the original
// to screenshot them on the original's dev server, 2026-12-21).

// siblingNote is the extra instruction gai passes to Claude in a project
// with copies, or "" without any. One line: gai reads one.
func siblingNote(project string) string {
	sib := session.RepoSiblings(project)
	if len(sib) == 0 {
		return ""
	}
	var names []string
	for _, s := range sib {
		names = append(names, fmt.Sprintf("%q", s))
	}
	return fmt.Sprintf("This folder (%q) is one of several copies of this repo; the other copies are %s and other sessions work there. "+
		"Read, write, run and test only inside this folder: never edit, copy, restore or check out files in another copy, and never use a dev server that runs from another copy (it does not show your change). "+
		"If you need the app running, start it from this folder on a free port.",
		project, strings.Join(names, ", "))
}

// laneFirst reports whether project comes first among its repo's open
// projects (the original): it keeps gai's usual "dev" branch; later copies
// get dev2, dev3, …
func laneFirst(project string, open []string) bool {
	url := session.OriginURL(project)
	if url == "" {
		return true
	}
	for _, p := range open {
		if session.OriginURL(p) == url {
			return p == project
		}
	}
	return true
}

// laneBlocked says why project must not start issues now because it shares
// its checked-out branch with an earlier copy, after trying to move it onto
// a branch of its own; "" = go ahead. running: issue sessions open in it
// (their files would change under them, so it waits).
func laneBlocked(project string, open []string, running int) string {
	other := session.SharedBranch(project)
	if other == "" || laneFirst(project, open) {
		return ""
	}
	branch := session.CheckedOutBranch(project)
	if running > 0 {
		return fmt.Sprintf("it is on %s, the same branch as %s; it moves to its own branch once its %d session(s) close", branch, filepath.Base(other), running)
	}
	nb, err := session.OwnLaneBranch(project)
	if err != nil {
		return fmt.Sprintf("it is on %s, the same branch as %s, and can't move to its own branch: %v", branch, filepath.Base(other), err)
	}
	logEvent("lanes: %s was on %s like %s; moved to its own branch %s", filepath.Base(project), branch, filepath.Base(other), nb)
	return ""
}

// prepareLane runs right before gai starts an issue in a project with
// copies. gai attaches an issue to the only open PR of yours without
// asking (#2619 went onto the original's #4116 that way), so each copy
// first gets a PR of its own: on the default branch, gai opens it on "dev"
// (the first copy) or the first free devN; on a branch with no open PR,
// gai opens one from it. Refused while it shares a branch with an earlier
// copy (laneBlocked moves it once it can).
func prepareLane(project string, open []string) error {
	if len(session.RepoSiblings(project)) == 0 {
		return nil
	}
	first := laneFirst(project, open)
	if other := session.SharedBranch(project); other != "" && !first {
		return fmt.Errorf("%s is on the same branch as %s; it gets its own branch once its sessions close", filepath.Base(project), filepath.Base(other))
	}
	branch := session.CheckedOutBranch(project)
	args := []string{"pr", "--allow-empty", "--yes", "--no-generate"}
	if branch == "" {
		return fmt.Errorf("%s has no branch checked out", filepath.Base(project))
	}
	if branch == session.DefaultBranch(project) {
		name := "dev"
		if !first {
			var err error
			if name, err = session.FreeLaneName(project); err != nil {
				return err
			}
		}
		args = append(args, "--branch="+name)
	} else if n, err := openPRFrom(project, branch); err != nil {
		return fmt.Errorf("can't check %s's PR: %v", branch, err)
	} else if n != "" {
		return nil // the lane has its PR
	}
	if err := runLanePR(project, args); err != nil {
		return err
	}
	logEvent("lanes: %s: opened its own PR from %s (gai %s)", filepath.Base(project), session.CheckedOutBranch(project), strings.Join(args, " "))
	return nil
}

// runLanePR runs gai in project; a var so tests don't push.
var runLanePR = func(project string, args []string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "gai", args...)
	cmd.Dir = project
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("gai pr: %v: %s", err, strings.ReplaceAll(lastLines(string(out), 3), "\n", " / "))
	}
	return nil
}

// siblingIssueBusy adds the issues open in project's copies to busy: one
// issue is worked on in one folder only.
func siblingIssueBusy(project string, sessions []*session.ExternalSession, busy map[int]bool) {
	for _, s := range session.RepoSiblings(project) {
		for _, e := range sessions {
			if e.Path == s || strings.HasPrefix(e.Path, s+string(filepath.Separator)) {
				if n := session.IssueNumberOf(e.Name); n > 0 {
					busy[n] = true
				}
			}
		}
	}
}

var prRowBranchRe = regexp.MustCompile(`^\s*(?:▶)?\s*#(\d+):\s*@\S+\s*·\s*(\S+)\s*·`)

// lanePRKeys answers gai's PR list for a project with copies when cs has
// no PR of its own for it yet: the row from this folder's branch (gai's
// list can show the lane's new PR before cs's list does), else "Create a
// new PR", never a copy's PR.
func lanePRKeys(screen, project string) (keys []string, ok bool) {
	if len(session.RepoSiblings(project)) == 0 {
		return nil, false
	}
	branch := session.CheckedOutBranch(project)
	for _, l := range strings.Split(screen, "\n") {
		if mm := prRowBranchRe.FindStringSubmatch(l); mm != nil && branch != "" && mm[2] == branch {
			n, _ := strconv.Atoi(mm[1])
			return prKeys(screen, n)
		}
	}
	return newPRKeys(screen)
}

// newPRKeys moves gai's cursor to its "Create a new PR" row and presses Enter.
func newPRKeys(screen string) (keys []string, ok bool) {
	cursor, at, row := -1, -1, 0
	for _, l := range strings.Split(screen, "\n") {
		isPR := prRowRe.MatchString(l)
		isNew := strings.Contains(l, "Create a new PR")
		if !isPR && !isNew {
			continue
		}
		if strings.Contains(l, "▶") {
			cursor = row
		}
		if isNew {
			at = row
		}
		row++
	}
	if at < 0 || cursor < 0 {
		return nil, false
	}
	key := "Down"
	if at < cursor {
		key = "Up"
	}
	for i := 0; i < abs(at-cursor); i++ {
		keys = append(keys, key)
	}
	return append(keys, "Enter"), true
}

// groupSameRepo keeps each copy's tab right after the first tab of its repo
// (the user: "after practice tab, then it will be practice tab copy").
func groupSameRepo(tabs []string) []string {
	out := make([]string, 0, len(tabs))
	placed := map[string]bool{}
	for _, t := range tabs {
		if placed[t] {
			continue
		}
		out = append(out, t)
		placed[t] = true
		url := session.OriginURL(t)
		if url == "" {
			continue
		}
		for _, u := range tabs {
			if !placed[u] && session.OriginURL(u) == url {
				out = append(out, u)
				placed[u] = true
			}
		}
	}
	return out
}

// laneReadyMsg: prepareLane finished for project in the window's queue.
type laneReadyMsg struct {
	project string
	err     error
}

// laneReady starts the queued issue, or drops the project's queued issues
// with the reason when its lane can't get a PR of its own.
func (m *home) laneReady(msg laneReadyMsg) tea.Cmd {
	if msg.err == nil {
		return m.stepIssues() // lanePrepped is set: it starts now
	}
	delete(m.lanePrepped, msg.project)
	var keep []queuedIssue
	for _, q := range m.issueQueue {
		if q.project == msg.project {
			session.CloseQueuedIssue(q.project, q.issue.Number)
			continue
		}
		keep = append(keep, q)
	}
	m.issueQueue = keep
	logEvent("issue queue: %s not started: %v", filepath.Base(msg.project), msg.err)
	return tea.Batch(m.handleError(fmt.Errorf("issues in %s not started: %v", filepath.Base(msg.project), msg.err)), m.issueTick(time.Second))
}

// pickedLabel names gai's row cs picked, for the log: target, else (a copy)
// the PR from its own branch or a new one.
func pickedLabel(target int, project string) string {
	if target > 0 {
		return fmt.Sprintf("PR #%d", target)
	}
	return "this copy's own PR from " + session.CheckedOutBranch(project) + " (or a new one)"
}
