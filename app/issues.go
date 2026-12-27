package app

import (
	"claude-squad/config"
	"claude-squad/session"
	"claude-squad/ui"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// ⌥N: pick a project and some of its open GitHub issues (oldest first) and
// start one Claude session per issue with `gai issue <url>`. Every picked
// issue gets its session (tile) at once, showing "queued"; the gai runs go
// one after another in them: each gai attaches its issue to the project's
// single open PR, so running them together would race on that PR. cs answers
// gai's [Y/n] questions with the default (Enter) and skips its optional
// "Extra instructions for Claude" prompt the same way, except the PR rewrite:
// each rewrite (~40s with the local AI) replaces the previous one, so only
// the batch's last issue in a project rewrites it; the others answer n.

const issueJobTimeout = 5 * time.Minute

type issuesLoadedMsg struct {
	project string
	issues  []session.Issue
	err     error
}

type issueTickMsg struct{}

type issueJob struct {
	project  string
	issue    session.Issue
	name     string
	started  time.Time
	answered string // the last [Y/n] question answered, so it is answered once
}

type queuedIssue struct {
	project string
	issue   session.Issue
}

func loadIssues(project string) tea.Cmd {
	return func() tea.Msg {
		issues, err := session.ListOpenIssues(project)
		return issuesLoadedMsg{project: project, issues: issues, err: err}
	}
}

// openIssuePicker shows the picker for the active project.
func (m *home) openIssuePicker() tea.Cmd {
	project := m.projectTabs.Active()
	if project == "" {
		return m.handleError(fmt.Errorf("open a project first"))
	}
	m.newIssuePicker(project)
	m.state = stateIssuePicker
	return loadIssues(project)
}

// newIssuePicker opens the picker on project, showing its last issue list
// at once (if any) while the fresh one loads.
func (m *home) newIssuePicker(project string) {
	tick, slots := m.freeSlotTicks(project)
	m.newIssuePickerTicking(project, tick, "")
	m.issuePicker.Slots = slots
}

// freeSlotTicks: the picker opened by hand ticks as many issues as there are
// free session slots (the limit minus what's running), like the auto loop.
// None free → nothing ticked (-1), and the note says why.
func (m *home) freeSlotTicks(project string) (int, string) {
	limit, running := sessionLimit(project), m.autoRunning(project)
	free := limit - running
	if free <= 0 {
		return -1, fmt.Sprintf("%d running, none free: nothing ticked", running)
	}
	return free, fmt.Sprintf("%d running, %d free", running, free)
}

// newIssuePickerTicking opens the picker ticking tick issues (0: the
// default), with a note from the auto loop (autoissues.go).
func (m *home) newIssuePickerTicking(project string, tick int, note string) {
	m.issuePicker = ui.NewIssuePicker(project, projectNames(m.projectTabs.Projects())[project])
	m.issuePicker.TickLimit, m.issuePicker.Auto, m.issuePicker.AutoOn = tick, note, m.autoOn(project)
	showLimits(m.issuePicker)
	m.issuePicker.SetSize(m.screenWidth, m.screenHeight)
	m.issuePicker.SetSkipped(readSkipped(project))
	prefs := readPrefs(project)
	m.issuePicker.NewestFirst, m.issuePicker.Pinned, m.issuePicker.Me = prefs.NewestFirst, prefs.Pinned, session.Me(project)
	cached, ok := m.issueCache[project]
	if !ok {
		cached, ok = readIssueCache(project)
	}
	if ok {
		m.issuePicker.ShowCached(cached, m.busyIssues(project))
	}
}

// The last issue list is also kept on disk, so the picker isn't empty for
// the first seconds after cs restarts (it restarts itself on every build).
func issueCacheFile(project string) string {
	dir, err := config.GetConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "issues", galleryNameRe.ReplaceAllString(project, "-")+".json")
}

func readIssueCache(project string) ([]session.Issue, bool) {
	data, err := os.ReadFile(issueCacheFile(project))
	if err != nil {
		return nil, false
	}
	var c []cachedIssue
	if json.Unmarshal(data, &c) != nil {
		return nil, false
	}
	out := make([]session.Issue, len(c))
	for i, ci := range c {
		out[i] = ci.Issue
		out[i].PR, out[i].PRBot, out[i].PRMerged, out[i].QAFailed, out[i].WaitsFor = ci.PR, ci.PRBot, ci.PRMerged, ci.QAFailed, ci.WaitsFor
		out[i].NotBefore, out[i].WaitsRepo = ci.NotBefore, ci.WaitsRepo
		out[i].GatherPR, out[i].PRUnclear = ci.GatherPR, ci.PRUnclear
		out[i].Video, out[i].Research = ci.Video, ci.Research
	}
	return out, true
}

func writeIssueCache(project string, issues []session.Issue) {
	f := issueCacheFile(project)
	if f == "" || os.MkdirAll(filepath.Dir(f), 0o755) != nil {
		return
	}
	c := make([]cachedIssue, len(issues))
	for i, is := range issues {
		c[i] = cachedIssue{is, is.PR, is.PRBot, is.PRMerged, is.QAFailed, is.WaitsFor, is.NotBefore, is.WaitsRepo, is.GatherPR, is.PRUnclear, is.Video, is.Research}
	}
	if data, err := json.Marshal(c); err == nil {
		_ = os.WriteFile(f, data, 0o644)
	}
}

// Skipped issues are kept per project, but a skip belongs to the repo: copies
// of one repo (session/siblings.go) share their issues, so a skip in one
// holds in all of them. The five issues parked in "practice-stack copy" were
// started an hour later in "practice-stack" (2026-12-27, #4017-#4021).
func skippedFile(project string) string {
	if f := issueCacheFile(project); f != "" {
		return strings.TrimSuffix(f, ".json") + ".skipped.json"
	}
	return ""
}

// readSkipped is project's skips plus those of its open copies: /skip writes
// only the file of the folder it runs in.
func readSkipped(project string) map[int]bool {
	out := map[int]bool{}
	for _, p := range append([]string{project}, session.RepoSiblings(project)...) {
		data, err := os.ReadFile(skippedFile(p))
		if err != nil {
			continue
		}
		var nums []int
		if json.Unmarshal(data, &nums) == nil {
			for _, n := range nums {
				out[n] = true
			}
		}
	}
	return out
}

// keepCopySkips saves the copies' skips in project's own file too, so they
// still hold once a copy's tab is closed or its folder deleted.
func keepCopySkips(project string) {
	if len(session.RepoSiblings(project)) == 0 {
		return
	}
	var own []int
	if data, err := os.ReadFile(skippedFile(project)); err == nil && json.Unmarshal(data, &own) != nil {
		return // being written right now; the next scan has it
	}
	all := readSkipped(project)
	n := len(own)
	for _, i := range own {
		delete(all, i)
	}
	for i := range all {
		own = append(own, i)
	}
	if len(own) == n {
		return
	}
	if data, err := json.Marshal(own); err == nil {
		_ = os.WriteFile(skippedFile(project), data, 0o644)
	}
}

// writeSkipped saves the list for project and its open copies, so taking a
// skip back in one takes it back in all.
func writeSkipped(project string, nums []int) {
	data, err := json.Marshal(nums)
	if err != nil {
		return
	}
	for _, p := range append([]string{project}, session.RepoSiblings(project)...) {
		f := skippedFile(p)
		if f == "" || os.MkdirAll(filepath.Dir(f), 0o755) != nil {
			continue
		}
		_ = os.WriteFile(f, data, 0o644)
	}
}

// issuePrefs is how the picker lists a project's issues, kept per project.
type issuePrefs struct {
	NewestFirst bool `json:"newest_first,omitempty"`
	// Pinned people's issues come first, in the list and for the runner.
	Pinned []string `json:"pinned,omitempty"`
}

func prefsFile(project string) string {
	if f := issueCacheFile(project); f != "" {
		return strings.TrimSuffix(f, ".json") + ".prefs.json"
	}
	return ""
}

func readPrefs(project string) issuePrefs {
	var p issuePrefs
	if data, err := os.ReadFile(prefsFile(project)); err == nil {
		_ = json.Unmarshal(data, &p)
	}
	return p
}

func writePrefs(project string, p issuePrefs) {
	f := prefsFile(project)
	if f == "" || os.MkdirAll(filepath.Dir(f), 0o755) != nil {
		return
	}
	if data, err := json.Marshal(p); err == nil {
		_ = os.WriteFile(f, data, 0o644)
	}
}

// cachedIssue stores PR too (Issue leaves it out of its JSON).
type cachedIssue struct {
	session.Issue
	PR        int       `json:"pr"`
	PRBot     bool      `json:"pr_bot"`
	PRMerged  bool      `json:"pr_merged"`
	QAFailed  bool      `json:"qa_failed"`
	WaitsFor  int       `json:"waits_for,omitempty"`
	NotBefore time.Time `json:"not_before,omitzero"`
	WaitsRepo string    `json:"waits_repo,omitempty"`
	GatherPR  int       `json:"gather_pr,omitempty"`
	PRUnclear bool      `json:"pr_unclear,omitempty"`
	Video     bool      `json:"video,omitempty"`
	Research  bool      `json:"research,omitempty"`
}

// busyIssues returns the issue numbers that already have a session in project.
func (m *home) busyIssues(project string) map[int]bool {
	busy := m.ownBusyIssues(project)
	siblingIssueBusy(project, m.list.ExternalSessions(), busy) // a copy's issues (siblings.go)
	return busy
}

// ownBusyIssues: busyIssues of this folder alone, without its copies'.
func (m *home) ownBusyIssues(project string) map[int]bool {
	busy := map[int]bool{}
	for _, e := range m.list.ExternalSessions() {
		if n := session.IssueNumberOf(e.Name); n > 0 && m.projectOf(e.Path) == project {
			busy[n] = true
		}
	}
	for _, j := range m.issueQueue {
		if j.project == project {
			busy[j.issue.Number] = true
		}
	}
	if m.issueJob != nil && m.issueJob.project == project {
		busy[m.issueJob.issue.Number] = true
	}
	return busy
}

// handleIssuePickerKey drives the picker.
func (m *home) handleIssuePickerKey(msg tea.KeyMsg) tea.Cmd {
	p := m.issuePicker
	if p.ChoosingPeople() {
		p.HandleKey(msg.String())
		if msg.String() == "p" {
			writePrefs(p.Project, issuePrefs{NewestFirst: p.NewestFirst, Pinned: p.Pinned})
		}
		return nil
	}
	switch msg.String() {
	case "left", "right", "alt+left", "alt+right", "alt+b", "alt+f":
		projects := m.projectTabs.ShownProjects()
		i := indexOf(projects, p.Project)
		if strings.HasSuffix(msg.String(), "left") || msg.String() == "alt+b" {
			i = (i - 1 + len(projects)) % len(projects)
		} else {
			i = (i + 1) % len(projects)
		}
		m.newIssuePicker(projects[i])
		return loadIssues(projects[i])
	case "o":
		is, ok := p.Current()
		if !ok {
			return nil
		}
		return func() tea.Msg {
			if err := session.OpenInBrowser(is.URL); err != nil {
				return err
			}
			return nil
		}
	}
	if msg.String() == "r" {
		// Reload the list now (a load can take a while on a big repo). The
		// ticks and the cursor stay. Pressed during a load it waits for that
		// one (8 at once made every load slower); after 30s it starts another,
		// so a hung load never locks r out.
		if d := p.RefreshingFor(); d > 0 && d < 30*time.Second {
			return nil // one already running: a second gh load only slows both
		}
		p.StartRefresh()
		logEvent("issue picker: refresh %s", filepath.Base(p.Project))
		return loadIssues(p.Project)
	}
	if msg.String() == "a" {
		m.toggleAuto(p.Project)
		p.AutoOn = m.autoOn(p.Project)
		return nil
	}
	switch msg.String() {
	case "g":
		p.EditAll = !p.EditAll
		return nil
	case "[", "]":
		delta := 1
		if msg.String() == "[" {
			delta = -1
		}
		if err := m.stepPerPR(p, delta); err != nil {
			return m.handleError(err)
		}
		return nil
	case "+", "=", "-":
		delta := 1
		if msg.String() == "-" {
			delta = -1
		}
		if err := m.stepLimit(p, delta); err != nil {
			return m.handleError(err)
		}
		// A new limit means a new number of free slots: tick that many.
		tick, slots := m.freeSlotTicks(p.Project)
		p.Slots = slots
		p.Retick(tick)
		return nil
	}
	if msg.String() == "s" && !p.Loading {
		p.ToggleOrder()
		writePrefs(p.Project, issuePrefs{NewestFirst: p.NewestFirst, Pinned: p.Pinned})
		return nil
	}
	done, start := p.HandleKey(msg.String())
	if k := msg.String(); (k == " " || k == "x") && !p.Loading {
		writeSkipped(p.Project, mergeSkipped(readSkipped(p.Project), p))
	}
	if !done {
		return nil
	}
	m.issuePicker = nil
	m.state = stateDefault
	m.autoPickerClosed(p.Project, start)
	if !start {
		return nil
	}
	for _, is := range p.Selected() {
		if _, err := session.QueueIssueSession(p.Project, is); err != nil {
			logEvent("issue queue: could not open #%d's tile: %v", is.Number, err)
		}
		m.issueQueue = append(m.issueQueue, queuedIssue{project: p.Project, issue: is})
	}
	// Show every new tile now, not on the next session refresh.
	if list, _, err := session.ListExternalSessions(); err == nil {
		m.setExternalSessions(list)
	}
	return tea.Batch(m.handleError(fmt.Errorf("opened %d issue session(s); gai attaches them to the PR one at a time", len(p.Selected()))),
		m.issueTick(0), m.refreshGrid())
}

func (m *home) issueTick(d time.Duration) tea.Cmd {
	return func() tea.Msg {
		time.Sleep(d)
		return issueTickMsg{}
	}
}

// stepIssues advances the issue queue: start the next gai issue, answer its
// [Y/n] questions, and move on once Claude is running in it.
func (m *home) stepIssues() tea.Cmd {
	if m.issueJob == nil {
		if len(m.issueQueue) == 0 {
			return nil
		}
		next := m.issueQueue[0]
		if len(session.RepoSiblings(next.project)) > 0 && !m.lanePrepped[next.project] {
			// A copy: its own PR first, off the screen's thread (gai pushes).
			if m.lanePrepped == nil {
				m.lanePrepped = map[string]bool{}
			}
			m.lanePrepped[next.project] = true
			open := m.appConfig.OpenProjects
			return func() tea.Msg { return laneReadyMsg{next.project, prepareLane(next.project, open)} }
		}
		delete(m.lanePrepped, next.project)
		m.issueQueue = m.issueQueue[1:]
		logEvent("issue queue: starting #%d in %s", next.issue.Number, filepath.Base(next.project))
		name, err := session.StartIssueSession(next.project, next.issue)
		if err != nil {
			return tea.Batch(m.handleError(err), m.issueTick(time.Second))
		}
		m.issueJob = &issueJob{project: next.project, issue: next.issue, name: name, started: time.Now()}
		return m.issueTick(time.Second)
	}

	j := m.issueJob
	line, alive := session.PaneLastLine(j.name)
	switch {
	case !alive || session.PaneDead(j.name):
		m.issueJob = nil
		return tea.Batch(m.handleError(fmt.Errorf("gai issue #%d stopped before Claude started; its tile shows why", j.issue.Number)), m.issueTick(0))
	case m.claudeRunningIn(j.name):
		session.KeepOnExit(j.name, false)
		m.issueJob = nil
		return m.issueTick(0)
	case time.Since(j.started) > issueJobTimeout:
		m.issueJob = nil
		return tea.Batch(m.handleError(fmt.Errorf("issue #%d is taking long; it stays in its session, moving on", j.issue.Number)), m.issueTick(0))
	case gaiListLine(line):
		// gai's "Multiple open PRs — select one" list: pick the PR this
		// project's issues go to.
		if j.answered != "pr" {
			if cmd := m.pickPR(j); cmd != nil {
				return tea.Batch(cmd, m.issueTick(time.Second))
			}
		}
	case isGaiPrompt(line) && promptKey(line) != j.answered:
		j.answered = promptKey(line)
		if strings.Contains(line, "Rewrite the PR title and body") && m.moreQueuedIn(j.project) {
			logEvent("issue queue: #%d answered n to %q (a later issue rewrites the PR)", j.issue.Number, line)
			_ = session.PressKeys(j.name, "n")
		} else if note := siblingNote(j.project); note != "" && gaiExtraPrompt(line) {
			logEvent("issue queue: #%d told Claude to stay in this copy's folder", j.issue.Number)
			_ = session.PressKeys(j.name, note)
		} else {
			logEvent("issue queue: #%d answered Enter to %q", j.issue.Number, line)
			_ = session.PressEnter(j.name)
		}
	}
	return m.issueTick(time.Second)
}

// claudeRunningIn reports whether Claude has started in a tmux session
// (it then shows up in `claude agents` with a status).
func (m *home) claudeRunningIn(name string) bool {
	for _, e := range m.list.ExternalSessions() {
		if e.Name == name && e.Status != "" {
			return true
		}
	}
	return false
}

// isGaiPrompt reports whether a gai issue screen line waits for an answer
// whose default (Enter) is right for an unattended run.
func isGaiPrompt(line string) bool {
	// [y/N]: gai on someone else's PR, where Enter means leave its text alone.
	return strings.Contains(line, "[Y/n]") || strings.Contains(line, "[y/N]") || gaiExtraPrompt(line) ||
		// On main, gai asks for the PR's branch: Enter takes its default, dev,
		// cut from main (a batch can now start on main; glitchgrab #585 sat here).
		(strings.HasPrefix(line, "Branch name [") && strings.Contains(line, "(n to abort)"))
}

// extraPrompt is gai's last question before it runs on its own.
const extraPrompt = "Extra instructions for Claude (optional — Ctrl+V pastes an image):"

// gaiExtraPrompt reports whether line is that question, also when the tile is
// narrower than it: bash then wraps the prompt over itself, and at 42 columns
// (8 tiles) the row reads "� Ctrl+V pastes an image): de (optional —".
func gaiExtraPrompt(line string) bool {
	return strings.HasPrefix(line, "Extra instructions for Claude") ||
		strings.Contains(line, "Ctrl+V") && strings.Contains(line, "image)")
}

// extraPromptUntouched reports whether that question is on line with nothing
// typed after it (what follows can be the prompt's own wrapped leftovers).
func extraPromptUntouched(line string) bool {
	_, rest, ok := strings.Cut(line, "image):")
	return ok && gaiExtraPrompt(line) && strings.Contains(extraPrompt, strings.TrimSpace(rest))
}

// promptKey names a gai question, to answer each once. The extra one is
// always the same key: its row changes as the answer is typed into it.
func promptKey(line string) string {
	if gaiExtraPrompt(line) {
		return "extra"
	}
	return line
}

// moreQueuedIn reports whether another picked issue of project waits its turn.
func (m *home) moreQueuedIn(project string) bool {
	for _, q := range m.issueQueue {
		if q.project == project {
			return true
		}
	}
	return false
}

// prRowRe matches a row of gai's PR list:
// "  ▶ #2305: @login · dev · 2026-11-02 · 3 issues · title".
var prRowRe = regexp.MustCompile(`^\s*(▶)?\s*#(\d+):`)

// gaiListLine reports whether a pane's last line can be the bottom of gai's PR
// list: a "#N:" row, the cursor row, or the "Create a new PR" row gai always
// ends it with. Callers confirm with gaiAsksPR.
func gaiListLine(line string) bool {
	return strings.HasPrefix(line, "#") || strings.HasPrefix(line, "▶") || line == "Create a new PR"
}

// gaiAsksPR reports whether gai's PR question is on screen: several PRs, or
// a lone PR that is someone else's (it stays for the user: no target matches).
func gaiAsksPR(screen string) bool {
	return strings.Contains(screen, "Multiple open PRs") || strings.Contains(screen, "only open PR is someone else's")
}

// pickPR answers gai's "Multiple open PRs — select one" for an issue job:
// the PR session.ChoosePR settled on, if it has room. It moves gai's cursor
// there and presses Enter. With no such PR in the list it leaves the question
// for the user (the tile waits, the job times out and the queue moves on).
func (m *home) pickPR(j *issueJob) tea.Cmd {
	screen := session.PaneScreen(j.name)
	if !gaiAsksPR(screen) {
		return nil
	}
	target := 0
	if room, pr := prRoom(j.project, m.issueCache[j.project]); pr > 0 && room > 0 {
		target = pr
	}
	j.answered = "pr"
	keys, ok := prKeys(screen, target)
	if !ok && target == 0 {
		keys, ok = lanePRKeys(screen, j.project) // a copy: its own PR or a new one
	}
	if !ok {
		logEvent("issue queue: #%d gai asks which PR; no PR of this project's issues in its list, left to you", j.issue.Number)
		return m.handleError(fmt.Errorf("issue #%d: gai asks which PR to use; pick one in its tile", j.issue.Number))
	}
	_ = session.SendKeys(j.name, keys...)
	logEvent("issue queue: #%d picked %s in gai's list", j.issue.Number, pickedLabel(target, j.project))
	return nil
}

// prKeys returns the keys that move gai's PR list cursor to PR target and
// press Enter, or ok=false when target isn't in the list.
func prKeys(screen string, target int) (keys []string, ok bool) {
	cursor, at := -1, -1
	row := 0
	for _, l := range strings.Split(screen, "\n") {
		mm := prRowRe.FindStringSubmatch(l)
		if mm == nil {
			continue
		}
		if mm[1] != "" {
			cursor = row
		}
		if n, _ := strconv.Atoi(mm[2]); n == target {
			at = row
		}
		row++
	}
	if target == 0 || at < 0 || cursor < 0 {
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

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// mergeSkipped is the picker's skips plus earlier ones it doesn't list (an
// issue skipped with /skip while already in a PR is hidden from the picker
// and must stay skipped).
func mergeSkipped(before map[int]bool, p *ui.IssuePicker) []int {
	out := p.Skipped()
	for n := range before {
		if !p.Lists(n) {
			out = append(out, n)
		}
	}
	return out
}
