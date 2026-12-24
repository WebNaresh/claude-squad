package app

import (
	"claude-squad/session"
	"claude-squad/ui"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
)

// A project with no open issue, no session and no recent Claude use leaves the
// tab row. It stays in open_projects, so its issues are still read and a new
// one brings the tab back (closing a tab would stop that).
const (
	tabQuietAfter = 7 * 24 * time.Hour
	tabQuietEvery = 30 * time.Second
)

type quietTabsMsg struct {
	quiet map[string]bool
	used  map[string]time.Time
}

var transcriptDirRe = regexp.MustCompile(`[^a-zA-Z0-9]`)

// lastClaudeUse is when Claude last wrote a transcript for project: this sees
// sessions started outside cs too. Zero when it never ran there.
func lastClaudeUse(project string) time.Time {
	home, err := os.UserHomeDir()
	if err != nil {
		return time.Time{}
	}
	dir := filepath.Join(home, ".claude", "projects", transcriptDirRe.ReplaceAllString(project, "-"))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return time.Time{}
	}
	var last time.Time
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		if info, err := e.Info(); err == nil && info.ModTime().After(last) {
			last = info.ModTime()
		}
	}
	return last
}

// hasOpenIssue reports an open issue that wasn't skipped.
func hasOpenIssue(issues []session.Issue, skipped map[int]bool) bool {
	for _, is := range issues {
		if !skipped[is.Number] {
			return true
		}
	}
	return false
}

// readQuietTabs works out the quiet projects. loaded holds the issue lists the
// window has; other projects use the saved list. A project whose issues can't
// be read (no GitHub remote) counts as having none. added is when projects
// were added as tabs. Sessions are checked by the tab row itself, so a new one
// shows at once.
func readQuietTabs(projects []string, loaded map[string][]session.Issue, added map[string]time.Time, now time.Time) quietTabsMsg {
	msg := quietTabsMsg{quiet: map[string]bool{}, used: map[string]time.Time{}}
	for _, p := range projects {
		issues, ok := loaded[p]
		if !ok {
			issues, _ = readIssueCache(p)
		}
		if hasOpenIssue(issues, readSkipped(p)) {
			continue
		}
		msg.used[p] = lastClaudeUse(p)
		recent := msg.used[p]
		if added[p].After(recent) {
			recent = added[p]
		}
		msg.quiet[p] = now.Sub(recent) > tabQuietAfter
	}
	return msg
}

// refreshQuietTabs re-reads them at most every tabQuietEvery.
func (m *home) refreshQuietTabs() tea.Cmd {
	if time.Since(m.quietAt) < tabQuietEvery {
		return nil
	}
	m.quietAt = time.Now()
	projects := append([]string(nil), m.projectTabs.Projects()...)
	loaded := make(map[string][]session.Issue, len(m.issueCache))
	for p, issues := range m.issueCache {
		loaded[p] = issues
	}
	added := make(map[string]time.Time, len(m.appConfig.ProjectAdded))
	for p, t := range m.appConfig.ProjectAdded {
		added[p] = t
	}
	return func() tea.Msg { return readQuietTabs(projects, loaded, added, time.Now()) }
}

func (m *home) applyQuietTabs(msg quietTabsMsg) {
	m.projectTabs.SetQuiet(msg.quiet)
	m.tabLastUsed = msg.used
}

// tabPicker is the list of all projects (⌃Space R, or the "⋯ N more" chip):
// open one, move its tab, hide or show it.
type tabPicker struct {
	projects []string
	names    []string
	status   []string
	off      []bool // not on the tab row
	at       int
	top      int // first project drawn; rows: how many fit (0 = all)
	rows     int
	// left is the selected tab, hidden in this list: closing the list leaves it.
	left string
}

var (
	tabPickerBox = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("#0078d4")).Padding(1, 2)
	tabPickerSel  = lipgloss.NewStyle().Background(lipgloss.Color("#0078d4")).Foreground(lipgloss.Color("#ffffff")).Bold(true)
	tabPickerDim  = lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#A49FA5", Dark: "#777777"})
	tabPickerHead = lipgloss.NewStyle().Bold(true)
)

// tabPickerFirstRow is the first project row inside the box: border, padding,
// title, blank line. tabPickerChrome is every line that isn't a project.
const (
	tabPickerFirstRow = 4
	tabPickerChrome   = 9
)

// window returns the projects drawn, [from, to), keeping the cursor in it.
func (p *tabPicker) window() (from, to int) {
	n := len(p.projects)
	if p.rows <= 0 || p.rows >= n {
		return 0, n
	}
	p.top = min(max(p.top, p.at-p.rows+1), p.at, n-p.rows)
	return p.top, p.top + p.rows
}

func (p *tabPicker) render() string {
	nameW, statusW := 0, 0
	for i := range p.projects {
		nameW = max(nameW, runewidth.StringWidth(p.names[i]))
		statusW = max(statusW, runewidth.StringWidth(p.status[i]))
	}
	from, to := p.window()
	title := "Projects"
	if to-from < len(p.projects) {
		title += fmt.Sprintf(" (%d-%d of %d)", from+1, to, len(p.projects))
	}
	rows := []string{tabPickerHead.Render(title), ""}
	place := 0
	for i := range p.projects {
		num := " –"
		if !p.off[i] {
			place++
			num = fmt.Sprintf("%2d", place)
		}
		if i < from || i >= to {
			continue
		}
		name := runewidth.FillRight(p.names[i], nameW)
		status := runewidth.FillRight(p.status[i], statusW)
		switch {
		case i == p.at:
			rows = append(rows, tabPickerSel.Render(" "+num+"  "+name+"   "+status+" "))
		case p.off[i]:
			rows = append(rows, tabPickerDim.Render(" "+num+"  "+name+"   "+status+" "))
		default:
			rows = append(rows, " "+num+"  "+name+"   "+tabPickerDim.Render(status)+" ")
		}
	}
	rows = append(rows, "", tabPickerDim.Render("– is off the row, behind ⋯ N more; it keeps running. H puts it back."),
		tabPickerDim.Render("↑↓ choose · ← → move · H hide/show · Enter open · Esc close"))
	return tabPickerBox.Render(strings.Join(rows, "\n"))
}

// openTabPicker lists every project in tab order. The cursor starts on the
// first one off the row when the "⋯ N more" chip was clicked, else on the
// selected tab.
func (m *home) openTabPicker(fromChip bool) tea.Cmd {
	if len(m.projectTabs.Projects()) == 0 {
		return m.handleError(fmt.Errorf("no projects yet: ⌃Space A adds one"))
	}
	m.tabPicker = &tabPicker{}
	at := m.projectTabs.Active()
	if hidden := m.projectTabs.HiddenProjects(); fromChip && len(hidden) > 0 {
		at = hidden[0]
	}
	m.fillTabPicker(at)
	m.state = stateTabPicker
	return nil
}

// fillTabPicker re-reads the list's rows, with the cursor on project at.
func (m *home) fillTabPicker(at string) {
	p := m.tabPicker
	p.projects = append([]string(nil), m.projectTabs.Projects()...)
	p.names = ui.TabNames(p.projects)
	p.status, p.off = make([]string, len(p.projects)), make([]bool, len(p.projects))
	shown := m.projectTabs.ShownProjects()
	for i, project := range p.projects {
		sessions := ""
		if n := m.list.CountInProject(project) + m.externalCount(project); n == 1 {
			sessions = "1 session"
		} else if n > 1 {
			sessions = fmt.Sprintf("%d sessions", n)
		}
		switch {
		case containsString(m.appConfig.HiddenProjects, project):
			p.off[i] = true
			p.status[i] = "hidden by you"
			if sessions != "" {
				p.status[i] += " · " + sessions
			}
		case !containsString(shown, project):
			p.off[i] = true
			p.status[i] = "quiet · never used"
			if t := m.tabLastUsed[project]; !t.IsZero() {
				p.status[i] = "quiet · used " + ago(t)
			}
		default:
			p.status[i] = sessions
		}
	}
	p.at = max(0, indexOf(p.projects, at))
	m.sizeTabPicker()
}

// sizeTabPicker fits the open list to the window; a longer one scrolls.
func (m *home) sizeTabPicker() {
	if m.tabPicker != nil && m.screenHeight > 0 {
		m.tabPicker.rows = max(3, m.screenHeight-tabPickerChrome)
	}
}

// pickTab closes the list and, for i >= 0, opens that project. A hidden one's
// tab stays until you leave it.
func (m *home) pickTab(i int) tea.Cmd {
	p := m.tabPicker
	m.tabPicker = nil
	m.state = stateDefault
	if i < 0 || i >= len(p.projects) {
		if p.left != "" && p.left == m.projectTabs.Active() {
			return m.switchProject(m.projectTabs.Next()) // you hid the tab you were on
		}
		return nil
	}
	return m.switchProject(m.projectTabs.Select(indexOf(m.projectTabs.Projects(), p.projects[i])))
}

// moveTab moves the chosen project one place left (dir -1) or right (1) on
// the tab row and saves the order.
func (m *home) moveTab(dir int) tea.Cmd {
	project := m.tabPicker.projects[m.tabPicker.at]
	order := moveProjectTab(m.projectTabs.Projects(), project, dir, session.OriginURL,
		func(p string) bool { return containsString(m.appConfig.OpenProjects, p) })
	if order == nil {
		if !containsString(m.appConfig.OpenProjects, project) {
			return m.handleError(fmt.Errorf("%s is only here while its session runs; add it with ⌃Space A to move it", m.tabPicker.names[m.tabPicker.at]))
		}
		return nil // already first or last
	}
	if err := m.appConfig.SetProjectOrder(order); err != nil {
		return m.handleError(fmt.Errorf("could not save the project order: %w", err))
	}
	logEvent("tab order: %v", ui.TabNames(m.appConfig.OpenProjects))
	m.refreshTabs(m.projectTabs.Active())
	m.fillTabPicker(project)
	return nil
}

// moveProjectTab returns tabs with project moved past its neighbour in dir,
// or nil when it can't move. Copies of one repo move as one block in their own
// order: the first of them is the original (laneFirst), and groupSameRepo
// would pull a split pair together again. Temporary tabs (not saved) stay last.
func moveProjectTab(tabs []string, project string, dir int, origin func(string) string, saved func(string) bool) []string {
	type block struct {
		url   string
		tabs  []string
		saved bool
	}
	var blocks []block
	at := -1
	for _, t := range tabs {
		url := origin(t)
		if n := len(blocks); n == 0 || url == "" || blocks[n-1].url != url {
			blocks = append(blocks, block{url: url})
		}
		b := &blocks[len(blocks)-1]
		b.tabs = append(b.tabs, t)
		b.saved = b.saved || saved(t)
		if t == project {
			at = len(blocks) - 1
		}
	}
	to := at + dir
	if at < 0 || to < 0 || to >= len(blocks) || !blocks[at].saved || !blocks[to].saved {
		return nil
	}
	blocks[at], blocks[to] = blocks[to], blocks[at]
	var out []string
	for _, b := range blocks {
		out = append(out, b.tabs...)
	}
	return out
}

// toggleTabHidden hides the chosen project, or shows one that is off the row
// (hidden by you or quiet; a quiet one then stays for tabQuietAfter). The last
// tab on the row can't be hidden.
func (m *home) toggleTabHidden() tea.Cmd {
	p := m.tabPicker
	project := p.projects[p.at]
	hide := !p.off[p.at]
	if hide {
		m.projectTabs.SetHidden(append(append([]string(nil), m.appConfig.HiddenProjects...), project))
		if !m.projectTabs.AnyTabKept() {
			m.projectTabs.SetHidden(m.appConfig.HiddenProjects)
			return m.handleError(fmt.Errorf("%s is the last project on the row; show another one first", p.names[p.at]))
		}
	}
	err := m.appConfig.SetProjectHidden(project, hide)
	m.projectTabs.SetHidden(m.appConfig.HiddenProjects)
	if !hide {
		m.projectTabs.Unquiet(project)
		m.quietAt = time.Time{} // a read under way may still call it quiet
	}
	if project == m.projectTabs.Active() {
		p.left = ""
		if hide {
			p.left = project
		}
	}
	m.fillTabPicker(project)
	if err != nil {
		return m.handleError(fmt.Errorf("could not save hidden projects: %w", err))
	}
	logEvent("tab %s: hidden=%v", p.names[p.at], hide)
	return nil
}

func (m *home) handleTabPickerKey(msg tea.KeyMsg) tea.Cmd {
	p := m.tabPicker
	if p == nil {
		m.state = stateDefault
		return nil
	}
	switch msg.String() {
	case "up", "k":
		p.at = (p.at - 1 + len(p.projects)) % len(p.projects)
	case "down", "j":
		p.at = (p.at + 1) % len(p.projects)
	case "left", "K", "shift+up", "alt+shift+up":
		return m.moveTab(-1)
	case "right", "J", "shift+down", "alt+shift+down":
		return m.moveTab(1)
	case "h", "H":
		return m.toggleTabHidden()
	case "enter":
		return m.pickTab(p.at)
	case "esc", "ctrl+q":
		return m.pickTab(-1)
	}
	return nil
}

// handleTabPickerMouse opens a clicked row; a click outside the box closes it.
func (m *home) handleTabPickerMouse(msg tea.MouseMsg) tea.Cmd {
	p := m.tabPicker
	if p == nil || msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return nil
	}
	box := p.render()
	h, w := lipgloss.Height(box), lipgloss.Width(box)
	top, left := max(0, (m.screenHeight-h)/2), max(0, (m.screenWidth-w)/2)
	if msg.X < left || msg.X >= left+w || msg.Y < top || msg.Y >= top+h {
		return m.pickTab(-1)
	}
	from, to := p.window()
	if i := from + msg.Y - top - tabPickerFirstRow; i >= from && i < to {
		return m.pickTab(i)
	}
	return nil
}
