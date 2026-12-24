package app

import (
	"claude-squad/session"
	"claude-squad/session/whatsapp"
	"claude-squad/ui"
	"fmt"
	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
	"os/exec"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// Ctrl+] is the cs command key, like tmux's Ctrl+B: press it, then one key.
// It works in every terminal with no settings (unlike Option shortcuts,
// which need "Use Option as Meta key", or Ctrl+Shift+5, which Terminal.app
// never sends), and Claude doesn't use it.
const leaderKey = "ctrl+]"

// leaderSpace is Ctrl+Space (sent as NUL, "ctrl+@"): the easier command key,
// the one shown on screen. Ctrl+] still works.
const leaderSpace = "ctrl+@"

func isLeaderKey(k string) bool { return k == leaderKey || k == leaderSpace }

// commandKeys are the Ctrl+] commands, in the order shown in the key bar.
var commandKeys = []ui.Key{
	{"C", "new Claude"}, {"T", "terminal"}, {"E", "new terminal"}, {"A", "add project"}, {"N", "issues"},
	{"S", "source control"}, {"P", "push"}, {"Y", "copy"}, {"W", "close session"}, {"Z", "archive"}, {"U", "off PR + skip"}, {"X", "close tab"}, {"R", "order / hide tabs"},
	{"G", "stop auto"}, {"B", "WhatsApp"},
	{"!", "needs you"}, {"?", "help"}, {"Q", "quit"},
}

// commandKeysNow is commandKeys with G saying what it does now (stop or
// start the auto pickup of the project on screen).
func (m *home) commandKeysNow() []ui.Key {
	keys := append([]ui.Key(nil), commandKeys...)
	for i, k := range keys {
		if k[0] == "G" {
			keys[i] = ui.Key{"G", m.autoKeyLabel()}
		}
		if k[0] == "B" {
			if n := whatsapp.PendingDrafts(); n > 0 {
				keys[i] = ui.Key{"B", fmt.Sprintf("WhatsApp (%d drafts)", n)}
			}
		}
	}
	return keys
}

// handleLeader runs the command after Ctrl+].
func (m *home) handleLeader(msg tea.KeyMsg) tea.Cmd {
	m.leader = false
	key := msg.String()
	logEvent("command key: %s", key)
	switch key {
	case "a", "A", "+":
		return chooseProjectCmd
	case "x", "X":
		return m.closeActiveProject()
	case "r", "R":
		return m.openTabPicker(false)
	case "g", "G":
		return m.clickAutoButton()
	case "!":
		return m.jumpToNeedsYou()
	case "?", "/":
		_, cmd := m.showHelpScreen(helpTypeGeneral{}, nil)
		return cmd
	case "p", "P":
		return m.pushProject()
	case "c", "C":
		return m.newClaudeSession()
	case "t", "T":
		return m.openTerminal()
	case "e", "E":
		return m.newTerminal()
	case "w", "W":
		return m.closeSession()
	case "z", "Z":
		return m.archiveSession()
	case "u", "U":
		return m.unlinkIssue()
	case "y", "Y":
		return m.copySelected()
	case "o", "O":
		return m.openSentFiles()
	case "m", "M":
		return m.toggleMouse()
	case "s", "S":
		return m.openSourceControl()
	case "n", "N":
		return m.openIssuePicker()
	case "left", "h":
		return m.moveProject(true)
	case "right", "l":
		return m.moveProject(false)
	case "up", "k":
		return m.moveSession(true)
	case "down", "j":
		return m.moveSession(false)
	case "i", "I":
		m.sourceControl.SetFocused(false)
		m.tabbedWindow.ClearFileDiff()
		return m.autoFocus()
	case "b", "B":
		return m.openWhatsApp()
	case "q", "Q":
		_, cmd := m.handleQuit()
		return cmd
	case leaderKey:
		// Ctrl+] twice sends a real Ctrl+] to the session.
		if m.sessionFocus != "" {
			select {
			case keyQueue <- queuedKey{target: m.sessionFocus, msg: msg, at: timeNow()}:
			default:
			}
		}
		return nil
	}
	return nil // esc or anything else: cancel
}

// copySelected copies the selected tile's whole text, including what is
// scrolled out of view, to the clipboard. Terminal selection can't reach it:
// it only covers the screen, and across every tile on those rows.
func (m *home) copySelected() tea.Cmd {
	e := m.list.GetSelectedExternal()
	if e == nil {
		return m.handleError(fmt.Errorf("select a tile to copy"))
	}
	return func() tea.Msg {
		text, err := e.FullText()
		if err != nil {
			return err
		}
		cmd := exec.Command("pbcopy")
		cmd.Stdin = strings.NewReader(text)
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("could not copy: %w", err)
		}
		logEvent("copied %d lines from %s", strings.Count(text, "\n")+1, e.Name)
		return fmt.Errorf("copied %d lines to the clipboard (⌘V to paste)", strings.Count(text, "\n")+1)
	}
}

// everydayKeys are the Ctrl+] commands shown in the key bar; the rest are
// in help (Ctrl+] ?) and appear in the bar once Ctrl+] is pressed.
var everydayKeys = []ui.Key{
	{"C", "new Claude"}, {"T", "terminal"}, {"E", "new terminal"}, {"N", "issues"}, {"S", "source control"},
	{"Z", "archive"}, {"←→", "project"}, {"?", "all keys"},
}

// keyBar is the one-line shortcut bar at the bottom of the screen.
func (m *home) keyBar(width int) string {
	width = max(width, 60)
	var state, lead string
	var now, keys []ui.Key
	switch {
	case m.leader:
		state = "⌃Space pressed, now press"
		keys = m.commandKeysNow()
	case m.serversFocused:
		state = "Servers"
		keys = []ui.Key{{"↑↓", "server"}, {"x/enter", "stop"}, {"esc", "back to terminal"}, {"⇧↑", "source control"}}
	case m.sourceControl.Focused():
		state = "Source Control"
		keys = []ui.Key{{"↑↓", "file"}, {"space", "stage / unstage"}, {"a", "stage all"}, {"u", "unstage all"}, {"d", "discard"}, {"c", "commit"}, {"esc", "back"}}
	case m.sessionFocus != "":
		name := m.sessionFocus
		if e := m.list.GetSelectedExternal(); e != nil {
			name = e.Title()
		}
		state = "⌨ " + runewidth.Truncate(name, 40, "…")
		if !m.appConfig.MouseOff {
			// Terminal drag-select is off while cs has the mouse; say how.
			now = []ui.Key{{"drag", "select + copy"}}
		}
		lead = "⌃Space then"
		keys = everydayKeys
	default:
		if e := m.list.GetSelectedExternal(); e != nil && e.Kind == session.KindTerminal {
			state = "👁 View only"
			now = []ui.Key{{"enter", "move it here to type"}}
			lead = "⌃Space then"
			keys = everydayKeys
		} else {
			state = "Not typing"
			lead = "⌃Space then"
			keys = append([]ui.Key{{"I", "type into the selected tile"}}, everydayKeys...)
		}
	}
	if !m.leader && !m.appConfig.MouseOff && m.mouseSilent() {
		now = []ui.Key{{"⌘R", "clicks do nothing? turn on Terminal's mouse reporting"}}
	}
	return ui.KeyBar(state, now, lead, keys, width)
}

// openSentFiles opens every file the selected Claude session sent on one
// page in the browser, at the newest batch. Terminal.app can't show images.
func (m *home) openSentFiles() tea.Cmd {
	e := m.list.GetSelectedExternal()
	if e == nil {
		return m.handleError(fmt.Errorf("select a Claude tile to open its images"))
	}
	return openGallery(e, "")
}

var (
	leaderBoxStyle = lipgloss.NewStyle().Border(lipgloss.ThickBorder()).
			BorderForeground(lipgloss.Color("#0078d4")).Padding(0, 2)
	leaderTitleStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#ffffff")).
				Background(lipgloss.Color("#0078d4")).Padding(0, 1)
	leaderKeyStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#4fc1ff"))
	leaderDescStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#cccccc"))
	leaderDimStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("#888888"))
)

// leaderMenu is the box shown in the middle of the screen while command mode
// is on (after ⌃Space), so it's obvious the next key is a command.
func (m *home) leaderMenu() string {
	rows := []string{leaderTitleStyle.Render("⌃Space · command mode"), ""}
	keys := append([]ui.Key{{"←→", "project"}, {"↑↓", "session"}, {"I", "back to typing"}}, m.commandKeysNow()...)
	half := (len(keys) + 1) / 2
	item := func(k ui.Key) string {
		return leaderKeyStyle.Render(fmt.Sprintf("%-3s", k[0])) + " " + leaderDescStyle.Render(fmt.Sprintf("%-16s", k[1]))
	}
	for i := 0; i < half; i++ {
		line := item(keys[i])
		if i+half < len(keys) {
			line += "   " + item(keys[i+half])
		}
		rows = append(rows, line)
	}
	rows = append(rows, "", leaderDimStyle.Render("press a key · esc cancels"))
	return leaderBoxStyle.Render(strings.Join(rows, "\n"))
}

// mouseSilent reports that the terminal has sent no mouse event since cs
// started a while ago: Terminal's View › Allow Mouse Reporting (⌘R) is off,
// so clicks select text in Terminal instead of reaching cs. It went off once
// for hours unnoticed; tiles and images looked broken.
func (m *home) mouseSilent() bool {
	return m.lastMouse.IsZero() && time.Since(m.startedAt) > 2*time.Minute
}
