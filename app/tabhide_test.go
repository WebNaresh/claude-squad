package app

import (
	"claude-squad/config"
	"claude-squad/session"
	"claude-squad/ui"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func TestReadQuietTabs(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_SQUAD_HOME", filepath.Join(home, "cs"))
	now := time.Now()
	used := func(project string, at time.Time) {
		dir := filepath.Join(home, ".claude", "projects", regexp.MustCompile(`[^a-zA-Z0-9]`).ReplaceAllString(project, "-"))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		f := filepath.Join(dir, "s.jsonl")
		if err := os.WriteFile(f, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(f, at, at); err != nil {
			t.Fatal(err)
		}
	}
	used("/c/recent_one", now.Add(-6*24*time.Hour))
	used("/c/old", now.Add(-8*24*time.Hour))

	got := readQuietTabs([]string{"/c/issue", "/c/recent_one", "/c/old", "/c/never", "/c/just-added"},
		map[string][]session.Issue{"/c/issue": {{Number: 1}}},
		map[string]time.Time{"/c/just-added": now.Add(-time.Hour)}, now).quiet
	want := map[string]bool{"/c/issue": false, "/c/recent_one": false, "/c/old": true, "/c/never": true, "/c/just-added": false}
	for p, w := range want {
		if got[p] != w {
			t.Errorf("%s quiet = %v, want %v", p, got[p], w)
		}
	}
}

func TestHasOpenIssueIgnoresSkipped(t *testing.T) {
	issues := []session.Issue{{Number: 7}}
	if hasOpenIssue(issues, map[int]bool{7: true}) {
		t.Fatal("skipped issue kept the tab")
	}
	if !hasOpenIssue(issues, nil) {
		t.Fatal("open issue didn't keep the tab")
	}
}

func TestTabPickerFirstRowMatchesRender(t *testing.T) {
	p := &tabPicker{projects: []string{"/a", "/b", "/c"}, names: []string{"a-proj", "b-proj", "c-proj"},
		status: []string{"", "hidden by you", ""}, off: []bool{false, true, false}}
	lines := strings.Split(p.render(), "\n")
	if len(lines) != tabPickerChrome+3 || !strings.Contains(lines[tabPickerFirstRow], "1  a-proj") ||
		!strings.Contains(lines[tabPickerFirstRow+1], "–  b-proj") || !strings.Contains(lines[tabPickerFirstRow+2], "2  c-proj") {
		t.Fatalf("rows not at tabPickerFirstRow:\n%s", p.render())
	}
	// A short window scrolls with the cursor.
	p.rows, p.at = 2, 2
	if from, to := p.window(); from != 1 || to != 3 {
		t.Fatalf("window = %d-%d, want 1-3", from, to)
	}
	if lines := strings.Split(p.render(), "\n"); !strings.Contains(lines[tabPickerFirstRow], "b-proj") {
		t.Fatalf("first drawn row isn't b-proj:\n%s", p.render())
	}
}

func TestMoveProjectTab(t *testing.T) {
	tabs := []string{"/ps", "/ps copy", "/abh", "/glitch", "/tmp-runner"}
	origin := func(p string) string { return strings.TrimSuffix(p, " copy") }
	saved := func(p string) bool { return p != "/tmp-runner" }
	for _, c := range []struct {
		project string
		dir     int
		want    string
	}{
		{"/glitch", -1, "/ps,/ps copy,/glitch,/abh,/tmp-runner"},
		{"/abh", -1, "/abh,/ps,/ps copy,/glitch,/tmp-runner"},    // past both copies
		{"/ps copy", 1, "/abh,/ps,/ps copy,/glitch,/tmp-runner"}, // the pair moves, original first
		{"/ps", -1, ""},
		{"/glitch", 1, ""}, // temporary tabs stay last
		{"/tmp-runner", -1, ""},
	} {
		if got := strings.Join(moveProjectTab(tabs, c.project, c.dir, origin, saved), ","); got != c.want {
			t.Errorf("%s %+d = %s, want %s", c.project, c.dir, got, c.want)
		}
	}
}

// The whole list driven by keys: move, hide the tab you're on, the last tab
// stays, hide/show, and a window resize while the list is open.
func TestTabPickerKeys(t *testing.T) {
	wd, _ := os.Getwd()
	t.Cleanup(func() { _ = os.Chdir(wd) }) // switching tabs chdirs
	m, a := autoHome(t, 0, 0, 0)
	m.sourceControl, m.scLoading, m.scCache = ui.NewSourceControl(), map[string]time.Time{}, map[string]scStatusMsg{}
	m.fitted, m.menu, m.tabbedWindow = map[string]string{}, ui.NewMenu(), ui.NewTabbedWindow(ui.NewPreviewPane(), ui.NewDiffPane(), ui.NewTerminalPane())
	b := t.TempDir()
	m.appConfig.OpenProjects = []string{a, b}
	m.refreshTabs(a)
	press := func(ks ...tea.KeyMsg) {
		for _, k := range ks {
			m.handleTabPickerKey(k)
		}
	}
	h, esc := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("h")}, tea.KeyMsg{Type: tea.KeyEsc}
	right := tea.KeyMsg{Type: tea.KeyRight}
	saved := func() *config.Config { return config.LoadConfig() }

	m.openTabPicker(false)
	press(right, right) // the second is past the end: nothing
	if got := saved().OpenProjects; len(got) != 2 || got[0] != b || got[1] != a {
		t.Fatalf("order after → = %v, want b, a", got)
	}
	press(h, esc) // hide the tab you're on: closing the list leaves it
	if m.projectTabs.Active() != b || len(m.projectTabs.HiddenProjects()) != 1 {
		t.Fatalf("active %q, hidden %v", m.projectTabs.Active(), m.projectTabs.HiddenProjects())
	}
	m.sessionRoots = nil // switching read the real sessions on this Mac
	m.refreshTabs(b)
	m.openTabPicker(false)
	press(h) // the last tab on the row
	if got := saved().HiddenProjects; len(got) != 1 || got[0] != a {
		t.Fatalf("hidden = %v, want only a", got)
	}
	press(esc)
	m.openTabPicker(true) // from the chip: the cursor is on the hidden one
	press(h)
	if got := saved().HiddenProjects; len(got) != 0 {
		t.Fatalf("still hidden after H: %v", got)
	}
	m.screenHeight = 30
	m.sizeTabPicker()
	if m.tabPicker.rows != 30-tabPickerChrome {
		t.Fatalf("rows = %d after a resize", m.tabPicker.rows)
	}
}
