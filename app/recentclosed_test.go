package app

import (
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"claude-squad/session"
	"claude-squad/ui"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func TestRecentlyClosed(t *testing.T) {
	m, project := autoHome(t, 0, 0, 0)
	m.leftWidth, m.contentHeight, m.sourceControl = 60, 40, ui.NewSourceControl()
	other := "/somewhere/else"
	for i, title := range []string{"oldest", "third", "second", "newest"} {
		m.noteClosed(closedEntry{Project: project, Name: "cc_p_i" + title, Title: title, SessionID: "sid-" + title, At: time.Now().Add(time.Duration(i) * time.Minute)})
	}
	m.noteClosed(closedEntry{Project: other, Title: "elsewhere", SessionID: "sid-x", At: time.Now()})
	// "second" is open again in a tile: not listed.
	m.list.SetExternal([]*session.ExternalSession{{Kind: session.KindTmux, Name: "cc_p_isecond", Path: project, SessionID: "sid-second", Status: "busy"}})

	got := ansi.Strip(m.renderRecent())
	want := []string{"Recently closed", "newest", "third", "oldest"}
	last := -1
	for _, w := range want {
		i := strings.Index(got, w)
		if i < 0 || i < last {
			t.Fatalf("list %q: %q missing or out of order", got, w)
		}
		last = i
	}
	if strings.Contains(got, "second") || strings.Contains(got, "elsewhere") {
		t.Errorf("list %q shows a reopened session or another project's", got)
	}
	if m.recentHeight() != 4 {
		t.Errorf("height %d, want 4", m.recentHeight())
	}
	// Only "↺ reopen" reopens; a stray click on the row's text doesn't.
	row := m.recentTop() + 1
	if cmd, _ := m.handleRecentMouse(tea.MouseMsg{X: 10, Y: row, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft}); cmd != nil {
		t.Error("a click on the row's text reopened the session")
	}
	if cmd, ok := m.handleRecentMouse(tea.MouseMsg{X: m.leftWidth - 3, Y: row, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft}); !ok || cmd == nil {
		t.Error("click on ↺ reopen did nothing")
	}
}

// One click arriving as two mouse events reopened the conversation in two
// tiles; closing one of them then hid both (they share a session ID).
func TestReopenOnceAndCloseOne(t *testing.T) {
	m, project := autoHome(t, 0, 0, 0)
	e := closedEntry{Project: project, Name: "cc_p", Title: "t", SessionID: "sid-1", At: time.Now()}
	if m.reopenClosed(e) == nil {
		t.Fatal("first reopen did nothing")
	}
	if m.reopenClosed(e) != nil {
		t.Error("second click reopened it again")
	}

	a := &session.ExternalSession{Kind: session.KindTmux, Name: "cc_p", Path: project, SessionID: "sid-1"}
	b := &session.ExternalSession{Kind: session.KindTmux, Name: "cc_p_2", Path: project, SessionID: "sid-1"}
	m.setExternalSessions([]*session.ExternalSession{a, b})
	m.hideClosed(externalClosedMsg{name: "cc_p", sessionID: "sid-1"})
	// The next refresh still lists both, plus the closed Claude exiting.
	ghost := &session.ExternalSession{Kind: session.KindTerminal, Name: "pid-123", Path: project, SessionID: "sid-1", Pid: 123}
	m.setExternalSessions([]*session.ExternalSession{a, b, ghost})
	got := m.list.ExternalSessions()
	if len(got) != 1 || got[0].Name != "cc_p_2" {
		t.Errorf("after closing cc_p, tiles = %v, want only cc_p_2", names(got))
	}
	// Closed again: reopening it right away works.
	if m.reopenClosed(e) == nil {
		t.Error("reopen right after closing it did nothing")
	}
}

func names(l []*session.ExternalSession) []string {
	var out []string
	for _, e := range l {
		out = append(out, e.Name)
	}
	return out
}

// Archived sessions sit in their own list, never fall off however many
// sessions close after them, and ✕ takes one off the list.
func TestArchivedKeptApart(t *testing.T) {
	m, project := autoHome(t, 0, 0, 0)
	m.leftWidth, m.contentHeight, m.sourceControl = 60, 40, ui.NewSourceControl()
	m.noteClosed(closedEntry{Project: project, Name: "cc_p", Title: "whatsapp-image", SessionID: "sid-arch", At: time.Now(), Archived: true})
	for i := 0; i < recentKept+5; i++ {
		m.noteClosed(closedEntry{Project: project, Name: "cc_p_i", Title: "closed", SessionID: "sid-" + strings.Repeat("x", i+1), At: time.Now()})
	}
	got := ansi.Strip(m.renderRecent())
	if !strings.Contains(got, "Archived (1)") || !strings.Contains(got, "whatsapp-image") {
		t.Fatalf("archived session missing after %d closes: %q", recentKept+5, got)
	}
	if strings.Index(got, "Recently closed") > strings.Index(got, "Archived") {
		t.Errorf("Archived should come after Recently closed: %q", got)
	}
	if n := len(m.recent); n != recentKept+1 {
		t.Errorf("kept %d entries, want %d closed + 1 archived", n, recentKept)
	}
	// Recently closed shows 3 + heading, Archived heading + 1 row.
	if h := m.recentHeight(); h != 6 {
		t.Errorf("height %d, want 6", h)
	}
	row := m.recentTop() + 5
	if cmd, ok := m.handleRecentMouse(tea.MouseMsg{X: m.leftWidth - recentOpenW - 1, Y: row, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft}); !ok || cmd == nil {
		t.Fatal("click on ✕ did nothing")
	}
	if got := ansi.Strip(m.renderRecent()); strings.Contains(got, "Archived") {
		t.Errorf("✕ left it on the list: %q", got)
	}

	// Reopened, then closed normally: it moves back to Recently closed.
	m.noteClosed(closedEntry{Project: project, Name: "cc_p", Title: "again", SessionID: "sid-again", At: time.Now(), Archived: true})
	m.noteClosed(closedEntry{Project: project, Name: "cc_p", Title: "again", SessionID: "sid-again", At: time.Now()})
	if len(m.projectArchived()) != 0 {
		t.Error("closing a reopened archived session normally kept it archived")
	}
}

// Many archived sessions: the newest 5 show, the rest behind "N more",
// which opens and closes the list.
func TestArchivedMore(t *testing.T) {
	m, project := autoHome(t, 0, 0, 0)
	m.leftWidth, m.contentHeight, m.sourceControl = 60, 40, ui.NewSourceControl()
	for i := 0; i < 8; i++ {
		m.noteClosed(closedEntry{Project: project, Name: "cc_p", Title: "a", SessionID: "sid-" + strings.Repeat("a", i+1), At: time.Now(), Archived: true})
	}
	if h := m.recentHeight(); h != 1+archivedShown+1 {
		t.Fatalf("height %d", h)
	}
	if got := ansi.Strip(m.renderRecent()); !strings.Contains(got, "3 more") {
		t.Fatalf("%q", got)
	}
	more := m.recentTop() + 1 + archivedShown
	m.handleRecentMouse(tea.MouseMsg{X: 3, Y: more, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	if h := m.recentHeight(); h != 1+8+1 || !strings.Contains(ansi.Strip(m.renderRecent()), "show fewer") {
		t.Errorf("opened: height %d", h)
	}
}

// ⌃Space Z: a Claude chat can be archived at once; a terminal can't.
func TestArchiveOnlyClaudeChats(t *testing.T) {
	m, project := autoHome(t, 0, 0, 0)
	chat := &session.ExternalSession{Kind: session.KindTmux, Name: "cc_p", Path: project, SessionID: "sid-1"}
	term := &session.ExternalSession{Kind: session.KindTmux, Name: session.TermPrefix + "p", Path: project}
	if _, closeIt, ok, err := m.closeParts(chat); err != nil || !ok || closeIt == nil {
		t.Errorf("chat: archivable=%v err=%v", ok, err)
	}
	if _, _, ok, _ := m.closeParts(term); ok {
		t.Error("a terminal was offered Archive")
	}
	keys := ""
	for _, k := range everydayKeys {
		keys += k[0] + " "
	}
	if !strings.Contains(keys, "Z ") {
		t.Errorf("Z archive missing from the key bar: %s", keys)
	}
}

// ⌃Space Z archives an idle chat at once, but asks before cutting off one
// that is mid-reply.
func TestArchiveAsksWhenBusy(t *testing.T) {
	m, project := autoHome(t, 0, 0, 0)
	idle := &session.ExternalSession{Kind: session.KindTmux, Name: "cc_p", Path: project, SessionID: "sid-1", Status: "idle"}
	if m.archive(idle); m.state == stateConfirm {
		t.Error("asked before archiving an idle chat")
	}
	busy := &session.ExternalSession{Kind: session.KindTmux, Name: "cc_q", Path: project, SessionID: "sid-2", Status: "busy"}
	if m.archive(busy); m.state != stateConfirm || m.confirmationOverlay.ConfirmLabel != "Archive" {
		t.Errorf("busy chat archived without asking: state %v", m.state)
	}
}

// An archived chat is put aside, not finished: "finished today" doesn't count it.
func TestArchivedNotCountedDone(t *testing.T) {
	closed := externalClosedMsg{name: "cc_b", project: "p", finished: true}
	archived := closed
	archived.archived = true
	if !closed.countsDone() || archived.countsDone() {
		t.Errorf("closed counts %v, archived counts %v", closed.countsDone(), archived.countsDone())
	}
}

// ⌃Space W on a Claude chat, then z, archives it through the real key path
// (the "a" this dialog first had never reached cs, so the key is z, the same
// as ⌃Space Z). Runs on its own tmux server, never the user's.
func TestCloseDialogZArchives(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("no tmux")
	}
	t.Setenv("TMUX", "")
	sock, err := os.MkdirTemp("/tmp", "cs-z") // short: tmux sockets have a path limit
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(sock)
	t.Setenv("TMUX_TMPDIR", sock)
	m, project := autoHome(t, 0, 0, 0)
	defer exec.Command("tmux", "kill-server").Run()
	for _, key := range []string{"z", "Z"} {
		name := "cc_ztest_" + strings.ToLower(key)
		if out, err := exec.Command("tmux", "new-session", "-d", "-s", name).CombinedOutput(); err != nil {
			t.Fatalf("tmux: %v %s", err, out)
		}
		m.list.SetExternal([]*session.ExternalSession{{Kind: session.KindTmux, Name: name, Path: project, SessionID: "sid-" + key, Status: "idle"}})
		m.list.SetProject(project)
		m.state = stateDefault
		m.handleKeyPress(tea.KeyMsg{Type: tea.KeyCtrlAt})
		m.handleKeyPress(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("w")})
		if m.state != stateConfirm {
			t.Fatalf("⌃Space W did not ask (state %v)", m.state)
		}
		if r := ansi.Strip(m.confirmationOverlay.Render()); !strings.Contains(r, "Archive z") {
			t.Errorf("dialog has no Archive z button: %q", r)
		}
		_, cmd := m.handleKeyPress(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)})
		if m.state != stateDefault || cmd == nil {
			t.Fatalf("%s left the dialog open (state %v)", key, m.state)
		}
		msg, ok := cmd().(externalClosedMsg)
		if !ok || !msg.archived || msg.name != name {
			t.Fatalf("%s gave %#v", key, msg)
		}
		if exec.Command("tmux", "has-session", "-t", "="+name).Run() == nil {
			t.Errorf("%s: tmux session still running", key)
		}
	}
}

// /exit inside a Claude tile ends its tmux session without ⌃Space W; it
// still goes under Recently closed. A terminal, a session cs closed itself,
// or one still running (missed by one listing) does not.
func TestExitedTileGoesToRecentlyClosed(t *testing.T) {
	m, project := autoHome(t, 0, 0, 0)
	m.leftWidth, m.contentHeight, m.sourceControl = 60, 40, ui.NewSourceControl()
	alive := map[string]bool{"cc_still": true}
	old := tmuxHasSession
	tmuxHasSession = func(name string) bool { return alive[name] }
	defer func() { tmuxHasSession = old }()
	chat := func(name, sid string) *session.ExternalSession {
		return &session.ExternalSession{Kind: session.KindTmux, Name: name, Path: project, SessionID: sid, Status: "idle"}
	}
	before := []*session.ExternalSession{
		chat("cc_exited", "sid-exit"), chat("cc_still", "sid-still"), chat("cc_byw", "sid-w"),
		{Kind: session.KindTmux, Name: session.TermPrefix + "p", Path: project},
	}
	bg := func(id string) *session.ExternalSession {
		return &session.ExternalSession{Kind: session.KindBackground, Name: id, Path: project, SessionID: "sid-" + id}
	}
	before = append(before, bg("bgexit"), bg("bgdropped"))
	session.MarkClosed("bgexit") // what /exit in a background tile does
	m.justClosed = map[string]time.Time{"cc_byw": time.Now()}
	m.logSessionChanges(before)
	m.logSessionChanges(nil)
	got := map[string]bool{}
	for _, e := range m.recent {
		got[e.SessionID] = true
		if e.Project != project || e.Archived {
			t.Errorf("entry %+v", e)
		}
	}
	if len(got) != 2 || !got["sid-exit"] || !got["sid-bgexit"] {
		t.Fatalf("recent = %+v", m.recent)
	}
	if rows := m.projectRecent(); len(rows) != 2 {
		t.Errorf("Recently closed shows %d rows", len(rows))
	}
}

// A tile's Claude that exits by itself (#3703 after /login, 2026-12-08): its
// tmux session goes first while `claude agents` still lists the exiting
// process as "pid-N" for one refresh, then that goes too. The chat must land
// in Recently closed once, and an archived chat must stay archived.
func TestClaudeExitedViaGhostGoesToRecentlyClosed(t *testing.T) {
	m, project := autoHome(t, 0, 0, 0)
	m.leftWidth, m.contentHeight, m.sourceControl = 60, 40, ui.NewSourceControl()
	old := tmuxHasSession
	tmuxHasSession = func(string) bool { return false }
	defer func() { tmuxHasSession = old }()
	tile := &session.ExternalSession{Kind: session.KindTmux, Name: "cc_p_i3703", Path: project, SessionID: "sid-3703"}
	ghost := &session.ExternalSession{Kind: session.KindTerminal, Name: "pid-91886", Path: project, SessionID: "sid-3703", Pid: 91886}
	arch := &session.ExternalSession{Kind: session.KindTerminal, Name: "pid-5", Path: project, SessionID: "sid-arch", Pid: 5}
	m.recent = []closedEntry{{Project: project, Name: "cc_a", SessionID: "sid-arch", Archived: true}}
	m.logSessionChanges([]*session.ExternalSession{tile, arch})
	m.logSessionChanges([]*session.ExternalSession{ghost})
	for _, e := range m.recent {
		if e.SessionID == "sid-3703" {
			t.Fatal("recorded while its Claude was still listed")
		}
	}
	m.logSessionChanges(nil)
	n := 0
	for _, e := range m.recent {
		if e.SessionID == "sid-3703" {
			n++
			if e.Archived {
				t.Error("3703 archived")
			}
		}
		if e.SessionID == "sid-arch" && !e.Archived {
			t.Error("archived chat moved to Recently closed")
		}
	}
	if n != 1 {
		t.Fatalf("3703 entries = %d, recent = %+v", n, m.recent)
	}
}
