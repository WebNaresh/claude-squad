package app

import (
	"claude-squad/config"
	"claude-squad/session"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// Auto issue loop. For each project with auto on, every few seconds cs
// counts its Claude sessions; when fewer than sessionLimit run and the
// open PR has room (autoMaxPerPR(project) issues), it opens the issue picker on that
// project with as many issues ticked as there are free slots (oldest first,
// never skipped ones). Only on the tab you're on: other tabs show "·N free"
// and ask when you open them. Enter starts them (the usual
// queued gai flow), Esc means "not now": it asks again only after another
// session of that project closes. It never opens while you type
// (typingPause), while another dialog is up, or while an issue queue runs.
// A full PR is said once, in the message line. It is on for every project;
// a in the picker switches it off (or back on) for that project.

const (
	autoEvery      = 5 * time.Second
	autoListMaxAge = time.Minute
)

// autoMaxPerPR: issues one PR of project takes (session-limits.json,
// user 2026-12-16); the file is read at most every 5 s.
var perPRCache struct {
	sync.Mutex
	l  sessionLimits
	at time.Time
}

func autoMaxPerPR(project string) int {
	perPRCache.Lock()
	defer perPRCache.Unlock()
	if time.Since(perPRCache.at) > 5*time.Second {
		perPRCache.l, perPRCache.at = readSessionLimits(), time.Now()
	}
	return perPRCache.l.perPROf(project)
}

type autoTickMsg struct{}

func autoTick() tea.Cmd {
	return func() tea.Msg {
		time.Sleep(autoEvery)
		return autoTickMsg{}
	}
}

// The loop is on for every project unless switched off: a marker file next
// to the project's issue cache (not config.json, which a running cs keeps in
// memory and rewrites, so an edit from outside would be lost).
func autoOffFile(project string) string {
	if f := issueCacheFile(project); f != "" {
		return strings.TrimSuffix(f, ".json") + ".auto-off"
	}
	return ""
}

// autoOn reports whether the loop runs for project.
func (m *home) autoOn(project string) bool {
	f := autoOffFile(project)
	if f == "" {
		return false
	}
	_, err := os.Stat(f)
	return err != nil
}

// toggleAuto switches the loop for project.
func (m *home) toggleAuto(project string) {
	f := autoOffFile(project)
	if f == "" {
		return
	}
	if m.autoOn(project) {
		if err := os.MkdirAll(filepath.Dir(f), 0o755); err == nil {
			_ = os.WriteFile(f, []byte("auto issue loop off for "+project+"\n"), 0o644)
		}
	} else {
		_ = os.Remove(f)
	}
	logEvent("auto issues %s: %v", filepath.Base(project), m.autoOn(project))
}

// autoRunning counts the Claude sessions of project: cs agents, sessions
// with a Claude status, issue sessions (also while queued or still in gai),
// but not plain terminals.
func (m *home) autoRunning(project string) int {
	n := m.list.CountInProject(project)
	for _, e := range m.list.ExternalSessions() {
		if m.projectOf(e.Path) != project {
			continue
		}
		if e.Status != "" || session.IssueNumberOf(e.Name) > 0 ||
			strings.HasPrefix(e.Name, session.ExternalPrefix) {
			n++
		}
	}
	return n
}

// prRoom returns how many more issues the project's PR takes, and the PR
// (0 when there is none to go to). Which PR is session.ChoosePR's call, made
// when the list loads; another PR's count never holds the batch back.
func prRoom(project string, issues []session.Issue) (room, pr int) {
	for _, is := range issues {
		if is.GatherPR > 0 {
			pr = is.GatherPR
			break
		}
	}
	if pr == 0 {
		return autoMaxPerPR(project), 0
	}
	n := 0
	for _, is := range issues {
		if is.PR == pr {
			n++
		}
	}
	return autoMaxPerPR(project) - n, pr
}

// prUnclear reports whether human PRs are open but none can be picked: gai
// will ask, and only the user can answer.
func prUnclear(issues []session.Issue) bool {
	return len(issues) > 0 && issues[0].PRUnclear
}

// joining counts the issues whose session is running but which aren't on a
// PR yet. gai adds each to the batch PR a minute or so after it starts, so
// they already take a place: counting only the PR's own list let a second
// issue start in that gap (practice-stack, 13 Oct: PR #2435 at 14 of 15,
// #2414 started, #2415 started 53s later, the PR ended at 16).
func joining(issues []session.Issue, busy map[int]bool) int {
	n := 0
	for _, is := range issues {
		if busy[is.Number] && is.PR == 0 {
			n++
		}
	}
	return n
}

// stepAuto runs autoCheck and schedules the next one.
func (m *home) stepAuto() tea.Cmd {
	return tea.Batch(m.autoCheck(), m.refreshTabChecks(), m.refreshQuietTabs(), m.takeWhatsAppIssues(), autoTick())
}

// autoCheck works out, for every auto project, how many issues could start
// now. Other tabs get a "·N free" badge; the tab you're on gets the picker,
// once you've stopped typing and no other dialog or issue queue is busy.
func (m *home) autoCheck() tea.Cmd {
	if !m.sessionsLoaded {
		return nil
	}
	if m.autoDeclined == nil {
		m.autoDeclined, m.autoFetched, m.autoSaid = map[string]int{}, map[string]time.Time{}, map[string]string{}
	}
	var cmds []tea.Cmd
	fetching := false
	for _, p := range m.projectTabs.Projects() {
		m.projectTabs.SetFree(p, 0)
		if !m.autoOn(p) {
			// No auto loop, but its issues still decide if the tab shows.
			if time.Since(m.autoFetched[p]) > autoListMaxAge && !fetching {
				fetching = true
				m.autoFetched[p] = time.Now()
				cmds = append(cmds, loadIssues(p))
			}
			continue
		}
		running := m.autoRunning(p)
		free := sessionLimit(p) - running
		// Loaded even when no session can start: the strip above the tiles
		// reads this list, and a project at its limit showed no PR or open
		// counts after every cs restart.
		issues, cached := m.issueCache[p]
		if (!cached || time.Since(m.autoFetched[p]) > autoListMaxAge) && !fetching {
			// One list load per check; the next check decides on it.
			fetching = true
			m.autoFetched[p] = time.Now()
			cmds = append(cmds, loadIssues(p))
		}
		if !cached || free <= 0 {
			continue
		}
		busy, skipped := m.busyIssues(p), readSkipped(p)
		room, pr := prRoom(p, issues)
		room -= joining(issues, m.ownBusyIssues(p))
		if room <= 0 {
			if key := fmt.Sprint(pr, "full"); m.autoSaid[p] != key && p == m.projectTabs.Active() {
				m.autoSaid[p] = key
				cmds = append(cmds, m.handleError(fmt.Errorf("auto: PR #%d of %s has %d issues (the limit): merge it to start more",
					pr, filepath.Base(p), autoMaxPerPR(p))))
			}
			continue
		}
		offer := 0
		for _, is := range issues {
			if is.PR == 0 && !is.Waits() && !busy[is.Number] && !skipped[is.Number] {
				offer++
			}
		}
		n := min(free, room, offer)
		if prUnclear(issues) {
			n = min(n, 1) // one tile asks which PR; the rest wait for the answer
		}
		if n <= 0 {
			continue
		}
		if p != m.projectTabs.Active() {
			m.projectTabs.SetFree(p, n) // asked when you open that tab
			continue
		}
		// Esc on the last offer: quiet until a session here closes.
		if d, ok := m.autoDeclined[p]; ok {
			if running > d {
				m.autoDeclined[p] = running
			}
			if running >= m.autoDeclined[p] {
				continue
			}
			delete(m.autoDeclined, p)
		}
		if m.state != stateDefault || m.issuePicker != nil || m.issueJob != nil || len(m.issueQueue) > 0 ||
			time.Since(m.lastKey) < typingPause || daemonRunning() {
			continue // the background runner starts them on its own
		}
		delete(m.autoSaid, p)
		cmds = append(cmds, m.offerIssues(p, n, running, room, pr))
	}
	return tea.Batch(cmds...)
}

// offerIssues opens the picker on project with n issues ticked.
func (m *home) offerIssues(project string, n, running, room, pr int) tea.Cmd {
	slots := "slot"
	if n > 1 {
		slots = "slots"
	}
	limit := sessionLimit(project)
	note := fmt.Sprintf("%d free %s (%d of %d sessions running)", limit-running, slots, running, limit)
	if pr > 0 {
		note += fmt.Sprintf(" · PR #%d has room for %d more", pr, room)
	}
	note += " · enter starts the ticked ones, esc: not now"
	logEvent("auto issues: offering %d issue(s) in %s (%d running, PR room %d)", n, filepath.Base(project), running, room)
	m.newIssuePickerTicking(project, n, note)
	m.state = stateIssuePicker
	m.autoPrompt = project
	return loadIssues(project)
}

// autoPickerClosed records how an auto offer ended: Esc declines until a
// session of the project closes.
func (m *home) autoPickerClosed(project string, started bool) {
	if m.autoPrompt != project {
		m.autoPrompt = ""
		return
	}
	m.autoPrompt = ""
	if started {
		delete(m.autoDeclined, project)
		return
	}
	m.autoDeclined[project] = m.autoRunning(project)
	logEvent("auto issues: declined in %s; asks again when a session closes", filepath.Base(project))
}

// daemonRunning reports whether the background issue runner is up
// (issuesdaemon.go); the window then leaves starting issues to it.
var daemonRunning = func() bool { return config.LockHolder(config.IssuesDaemonLock) != 0 }

const (
	autoStopLabel  = " ■ stop "
	autoStartLabel = " ▶ start "
)

// clickAutoButton stops or starts the auto pickup for the project on screen
// (the strip's button). Stopping leaves open sessions running; it only keeps
// new issues from starting, here and in the background runner.
func (m *home) clickAutoButton() tea.Cmd {
	project := m.projectTabs.Active()
	if project == "" {
		return nil
	}
	m.toggleAuto(project)
	m.gridRenderKey = "" // redraw the strip now
	if m.autoOn(project) {
		return m.handleError(fmt.Errorf("auto pickup started for %s: new issues start when a slot frees", filepath.Base(project)))
	}
	return m.handleError(fmt.Errorf("auto pickup stopped for %s: open sessions keep running, no new issue starts (▶ start to resume)", filepath.Base(project)))
}

// autoKeyLabel is ⌃Space G's label: what pressing it does for the project
// on screen.
func (m *home) autoKeyLabel() string {
	if p := m.projectTabs.Active(); p != "" && !m.autoOn(p) {
		return "start auto"
	}
	return "stop auto"
}
