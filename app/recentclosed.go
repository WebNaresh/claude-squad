package app

import (
	"claude-squad/config"
	"claude-squad/session"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Recently closed: the last Claude sessions closed with ⌃Space W, or ended
// with /exit inside the tile (endedOnItsOwn), in the current project, in the left column above the terminal, so one closed by
// mistake (or forgotten) is one click away: ↺ resumes its conversation in a
// new tile. Kept in recent-closed.json across restarts.
//
// Archived: sessions closed with "a" (Archive) in the close question. They
// are listed apart under "Archived", never fall off the list, and stay until
// reopened or removed with ✕.

const (
	recentShown   = 3
	recentKept    = 30 // closed (not archived) entries kept, all projects
	recentOpenW   = 9  // " ↺ reopen"
	recentDropW   = 2  // " ✕" on archived rows
	archivedHead  = "Archived"
	archivedShown = 5 // more sit behind a "N more" row
)

type closedEntry struct {
	Project   string    `json:"project"`
	Name      string    `json:"name"`
	Title     string    `json:"title"`
	SessionID string    `json:"session_id"`
	Issue     int       `json:"issue"`
	At        time.Time `json:"at"`
	Archived  bool      `json:"archived,omitempty"`
}

var recentOpenStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#3fb950"))

func recentFile() string {
	dir, err := config.GetConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "recent-closed.json")
}

func loadRecent() []closedEntry {
	var out []closedEntry
	data, err := os.ReadFile(recentFile())
	if err != nil {
		// First run: fill it from the closes activity.log already recorded
		// ("session closed: cc_<folder>_i<N>"), so earlier closes show too.
		out = backfillRecent()
		saveRecent(out)
		return out
	}
	_ = json.Unmarshal(data, &out)
	return out
}

// backfillRecent rebuilds the list from activity.log(.old): issue sessions
// only, each matched to its conversation by the session-naming hook's title
// ("…-#<N>"), newest first.
func backfillRecent() []closedEntry {
	dir, err := config.GetConfigDir()
	if err != nil {
		return nil
	}
	home, _ := os.UserHomeDir()
	named := filepath.Join(home, ".claude", ".session-named")
	projects := config.LoadConfig().OpenProjects
	var out []closedEntry
	seen := map[string]bool{}
	for _, f := range []string{"activity.log", "activity.log.old"} { // newest file first
		path := filepath.Join(dir, f)
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		day := modTime(path)
		lines := strings.Split(string(data), "\n")
		for i := len(lines) - 1; i >= 0; i-- {
			l := lines[i]
			k := strings.Index(l, " session closed: ")
			if k < 0 {
				continue
			}
			name := strings.TrimSpace(l[k+len(" session closed: "):])
			n := session.IssueNumberOf(name)
			if n == 0 || seen[name] {
				continue
			}
			project := ""
			for _, p := range projects {
				if strings.HasPrefix(name, session.ExternalPrefix+filepath.Base(p)+"_i") {
					project = p
				}
			}
			if project == "" {
				continue
			}
			sid, title := conversationOfIssue(named, n)
			if sid == "" {
				continue
			}
			at := day
			if t, err := time.Parse("15:04:05.000", l[:min(12, len(l))]); err == nil {
				at = time.Date(day.Year(), day.Month(), day.Day(), t.Hour(), t.Minute(), t.Second(), 0, day.Location())
				if at.After(day) {
					at = at.AddDate(0, 0, -1)
				}
			}
			seen[name] = true
			out = append(out, closedEntry{Project: project, Name: name, Title: "🟢 " + title, SessionID: sid, Issue: n, At: at})
			if len(out) == recentKept {
				return out
			}
		}
	}
	return out
}

// conversationOfIssue finds the session named after issue n ("…-#n").
func conversationOfIssue(named string, n int) (sid, title string) {
	matches, _ := filepath.Glob(filepath.Join(named, "*.title"))
	var newest time.Time
	for _, f := range matches {
		data, err := os.ReadFile(f)
		t := strings.TrimSpace(string(data))
		if err != nil || !strings.HasSuffix(t, fmt.Sprintf("-#%d", n)) {
			continue
		}
		if mt := modTime(f); mt.After(newest) {
			newest, sid, title = mt, strings.TrimSuffix(filepath.Base(f), ".title"), t
		}
	}
	return sid, title
}

func saveRecent(list []closedEntry) {
	if inTest {
		return
	}
	if data, err := json.Marshal(list); err == nil {
		_ = os.WriteFile(recentFile(), data, 0o600)
	}
}

// noteClosed records a closed Claude session (newest first).
func (m *home) noteClosed(e closedEntry) {
	if e.SessionID == "" {
		return
	}
	m.recent = keepRecent(append([]closedEntry{e}, m.recent...))
	saveRecent(m.recent)
	m.layoutLeft()
}

// keepRecent drops repeats of a session (the first, newest, wins) and keeps
// every archived entry but only the newest recentKept closed ones.
func keepRecent(in []closedEntry) []closedEntry {
	var list []closedEntry
	seen := map[string]bool{}
	closed := 0
	for _, x := range in {
		if seen[x.SessionID] {
			continue
		}
		seen[x.SessionID] = true
		if !x.Archived {
			if closed == recentKept {
				continue
			}
			closed++
		}
		list = append(list, x)
	}
	return list
}

// dropArchived takes an archived session off the list for good (✕).
func (m *home) dropArchived(e closedEntry) {
	var list []closedEntry
	for _, x := range m.recent {
		if x.SessionID != e.SessionID {
			list = append(list, x)
		}
	}
	m.recent = list
	logEvent("archived session removed from the list: %s (%s)", e.Name, e.SessionID)
	saveRecent(list)
	m.layoutLeft()
}

// projectRecent is the active project's last closed sessions that aren't
// open again.
func (m *home) projectRecent() []closedEntry { return m.projectClosed(false, recentShown) }

// projectArchived is every archived session of the active project that
// isn't open again, newest first.
func (m *home) projectArchived() []closedEntry { return m.projectClosed(true, 0) }

func (m *home) projectClosed(archived bool, limit int) []closedEntry {
	project := m.projectTabs.Active()
	open := map[string]bool{}
	for _, e := range m.list.ExternalSessions() {
		if e.SessionID != "" {
			open[e.SessionID] = true
		}
	}
	var out []closedEntry
	for _, e := range m.recent {
		if e.Project == project && e.Archived == archived && !open[e.SessionID] {
			out = append(out, e)
			if len(out) == limit {
				break
			}
		}
	}
	return out
}

// recentRow is one clickable row of the two lists.
type recentRow struct {
	e      closedEntry
	header bool
	more   bool // "N more" / "show fewer": opens or closes the Archived list
}

// recentRows is what the left column shows, top to bottom: "Recently
// closed" and its rows, then "Archived" and its rows. A section with no
// rows isn't shown.
func (m *home) recentRows() []recentRow {
	var rows []recentRow
	if list := m.projectRecent(); len(list) > 0 {
		rows = append(rows, recentRow{header: true, e: closedEntry{Title: "Recently closed"}})
		for _, e := range list {
			rows = append(rows, recentRow{e: e})
		}
	}
	if list := m.projectArchived(); len(list) > 0 {
		rows = append(rows, recentRow{header: true, e: closedEntry{Title: fmt.Sprintf("%s (%d)", archivedHead, len(list)), Archived: true}})
		shown := list
		if !m.archivedAll && len(list) > archivedShown {
			shown = list[:archivedShown]
		}
		for _, e := range shown {
			rows = append(rows, recentRow{e: e})
		}
		switch {
		case len(shown) < len(list):
			rows = append(rows, recentRow{more: true, e: closedEntry{Title: fmt.Sprintf("▸ %d more", len(list)-len(shown))}})
		case len(list) > archivedShown:
			rows = append(rows, recentRow{more: true, e: closedEntry{Title: "▴ show fewer"}})
		}
	}
	return rows
}

// recentHeight is the rows the lists take.
func (m *home) recentHeight() int { return len(m.recentRows()) }

// renderRecent draws the lists, or "" when nothing was closed here.
func (m *home) renderRecent() string {
	rows := m.recentRows()
	if len(rows) == 0 {
		return ""
	}
	w := m.leftWidth
	var lines []string
	for _, r := range rows {
		if r.header {
			lines = append(lines, " "+serversHeadStyle.Render(r.e.Title))
			continue
		}
		if r.more {
			lines = append(lines, " "+recentOpenStyle.Render(r.e.Title))
			continue
		}
		right := recentOpenW
		if r.e.Archived {
			right += recentDropW
		}
		when := " · " + ago(r.e.At) // the title gives way, never the time
		text := " " + ansi.Truncate(r.e.Title, max(4, w-right-1-ansi.StringWidth(when)), "…") + when
		pad := max(0, w-right-ansi.StringWidth(text))
		line := serversDimStyle.Render(text) + strings.Repeat(" ", pad)
		if r.e.Archived {
			line += serversDimStyle.Render(" ✕")
		}
		lines = append(lines, line+recentOpenStyle.Render(" ↺ reopen"))
	}
	return strings.Join(lines, "\n")
}

// recentTop is the screen row of the "Recently closed" heading.
func (m *home) recentTop() int { return m.dockTop() - m.recentHeight() }

// handleRecentMouse reopens the session whose row was clicked.
func (m *home) handleRecentMouse(msg tea.MouseMsg) (tea.Cmd, bool) {
	if m.state != stateDefault || msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft ||
		msg.X >= m.leftWidth {
		return nil, false
	}
	row := msg.Y - m.recentTop()
	rows := m.recentRows()
	if row < 0 || row >= len(rows) {
		return nil, false
	}
	r := rows[row]
	if r.header {
		return nil, true
	}
	if r.more {
		m.archivedAll = !m.archivedAll
		m.layoutLeft()
		return nil, true
	}
	if msg.X >= m.leftWidth-recentOpenW {
		return m.reopenClosed(r.e), true
	}
	if r.e.Archived && msg.X >= m.leftWidth-recentOpenW-recentDropW {
		m.dropArchived(r.e)
		return m.handleError(fmt.Errorf("removed %s from Archived · claude --resume still finds it", r.e.Title)), true
	}
	return nil, true // only "↺ reopen" and ✕ act; a stray click on the row doesn't
}

// reopenHold is how long a reopened session can't be reopened again: long
// enough for its tile to show up and leave the Recently closed list.
const reopenHold = 10 * time.Second

// reopenClosed resumes a closed session's conversation in a new tile.
// One click often arrives as two mouse events; the second reopened the same
// conversation in a second tile. A session ID reopened a moment ago is
// skipped.
func (m *home) reopenClosed(e closedEntry) tea.Cmd {
	if at, ok := m.reopened[e.SessionID]; ok && time.Since(at) < reopenHold {
		return nil
	}
	if m.reopened == nil {
		m.reopened = map[string]time.Time{}
	}
	m.reopened[e.SessionID] = time.Now()
	program := m.program
	logEvent("reopening %s (%s)", e.Name, e.SessionID)
	return func() tea.Msg {
		name, wasOpen, err := session.ResumeSession(e.Project, program, e.SessionID, e.Issue)
		if err != nil {
			return err
		}
		if wasOpen {
			logEvent("%s is already open as %s: selected that tile", e.Name, name)
		}
		list, _, _ := session.ListExternalSessions()
		return sessionStartedMsg{name: name, sessions: list}
	}
}

// ago says how long ago t was, briefly.
func ago(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
	return fmt.Sprintf("%dd ago", int(d.Hours()/24))
}
