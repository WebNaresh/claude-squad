package app

import (
	"claude-squad/session"
	"claude-squad/ui"
	"fmt"
	"os/exec"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// Project terminals are csterm_<folder> tmux shells. One is docked under
// Source Control (dock.go); one running Claude shows in the grid as a tile.

func (m *home) listHas(name string) bool {
	for _, e := range m.list.ExternalSessions() {
		if e.Name == name {
			return true
		}
	}
	return false
}

// closeSession closes the selected tile after asking: a terminal's shell
// ends, a Claude session stops (its conversation stays resumable with
// claude --resume). Sessions running in another terminal window can only be
// closed there.
func (m *home) closeSession() tea.Cmd {
	e := m.list.GetSelectedExternal()
	if e == nil {
		return m.handleError(fmt.Errorf("select a session tile to close it"))
	}
	question, closeIt, archivable, err := m.closeParts(e)
	if err != nil {
		return m.handleError(err)
	}
	if archivable {
		question += "\n\nArchive keeps it under \"Archived\" (left) until you reopen it; Recently closed shows only the last 3. Next time: ⌃Space Z archives at once."
	}
	cmd := m.confirmAction(question, closeIt(false))
	m.confirmationOverlay.ConfirmLabel = "Close"
	if archivable {
		m.confirmAlt("z", "Archive", closeIt(true)) // z, like ⌃Space Z
		m.confirmationOverlay.SetWidth(64)
	}
	return cmd
}

// archiveSession (⌃Space Z) closes the selected Claude tile without asking
// and keeps it under "Archived" in the left column until it is reopened.
// Nothing is lost (the conversation is resumed by ↺ reopen), so no question.
func (m *home) archiveSession() tea.Cmd {
	e := m.list.GetSelectedExternal()
	if e == nil {
		return m.handleError(fmt.Errorf("select a Claude tile to archive it"))
	}
	return m.archive(e)
}

// archive closes e into the Archived list. A Claude mid-reply would be cut
// off there, so that one case asks first.
func (m *home) archive(e *session.ExternalSession) tea.Cmd {
	_, closeIt, archivable, err := m.closeParts(e)
	if err != nil {
		return m.handleError(err)
	}
	if !archivable {
		return m.handleError(fmt.Errorf("only a Claude chat can be archived; ⌃Space W closes a terminal"))
	}
	if e.Status == "busy" {
		cmd := m.confirmAction(fmt.Sprintf("%s is in the middle of a reply. Archiving stops it there; ↺ reopen resumes the chat later. Archive anyway?", e.Title()), closeIt(true))
		m.confirmationOverlay.ConfirmLabel = "Archive"
		return cmd
	}
	return closeIt(true)
}

// closeParts is what closing e takes: the question to ask, the close itself
// (archived or not), and whether it can be archived (a Claude chat).
func (m *home) closeParts(e *session.ExternalSession) (string, func(archived bool) tea.Cmd, bool, error) {
	name := e.Title()
	var stop func() error
	var question string
	switch {
	case e.Kind == session.KindTerminal:
		return "", nil, false, fmt.Errorf("%s runs in its own terminal window; close it there", name)
	case strings.HasPrefix(e.Name, session.TermPrefix):
		question = "Close this terminal? Anything running in it stops."
		stop = func() error { return exec.Command("tmux", "kill-session", "-t", "="+e.Name).Run() }
	case e.Kind == session.KindBackground:
		question = fmt.Sprintf("Close %s? Claude stops; the conversation can be resumed later.", name)
		id, live := e.Name, e.Live
		stop = func() error {
			// Hide it first, or the next refresh re-attaches and so resumes it.
			session.MarkClosed(id)
			if out, err := exec.Command(session.RealClaude(), "stop", id).CombinedOutput(); err != nil {
				return fmt.Errorf("%s", strings.TrimSpace(string(out)))
			}
			if live != "" {
				_ = exec.Command("tmux", "kill-session", "-t", "="+live).Run()
			}
			return nil
		}
	default:
		question = fmt.Sprintf("Close %s? Claude stops; the conversation can be resumed later.", name)
		stop = func() error { return session.KillSession(e.Name) }
	}
	if where := m.tilePosition(); where != "" {
		if strings.Contains(question, name+"?") {
			question = strings.Replace(question, name+"?", name+" ("+where+")?", 1)
		} else {
			question = strings.Replace(question, "?", " ("+where+")?", 1)
		}
	}
	project := m.projectOf(e.Path)
	finished := e.Status != "" || session.IssueNumberOf(e.Name) > 0
	closeIt := func(archived bool) tea.Cmd {
		return func() tea.Msg {
			if err := stop(); err != nil {
				return fmt.Errorf("could not close %s: %w", name, err)
			}
			if archived {
				logEvent("session closed: %s (archived)", e.Name)
			} else {
				logEvent("session closed: %s", e.Name)
			}
			// Drop the tile now; reloading the session list first (claude agents)
			// kept the dead tile on screen for a second or more.
			return externalClosedMsg{name: e.Name, sessionID: e.SessionID, pid: e.Pid, project: project, finished: finished, title: name, archived: archived}
		}
	}
	// Archive: closed the same way, but kept in its own list that never
	// fills up, to come back to later (recentclosed.go).
	archivable := !strings.HasPrefix(e.Name, session.TermPrefix) && e.SessionID != ""
	return question, closeIt, archivable, nil
}

// externalClosedMsg names a tile that was just closed, with its Claude
// session id and process: after its tmux session is killed, Claude takes a
// few seconds to exit, and meanwhile `claude agents` lists it again under
// another name ("pid-123", own terminal), which brought the tile back.
type externalClosedMsg struct {
	name      string
	sessionID string
	pid       int
	// project and finished: a Claude session (not a plain terminal) closed,
	// counted as done today in the progress strip (progress.go).
	project  string
	finished bool
	title    string // shown in "Recently closed" (recentclosed.go)
	archived bool   // closed with "a": goes to the Archived list
}

// countsDone: the close adds to "finished today". An archived chat is put
// aside to come back to, not finished, so it doesn't.
func (c externalClosedMsg) countsDone() bool {
	return c.finished && !c.archived && c.project != ""
}

// justClosedFor is how long a closed session is kept out of the list, so a
// status refresh that started before the close, or Claude still exiting,
// can't bring its tile back.
const justClosedFor = 20 * time.Second

// hideClosed keeps a just-closed tile out of the list for justClosedFor.
// Another tile with the same conversation stays: hiding by session ID too
// closed both tiles on screen.
func (m *home) hideClosed(msg externalClosedMsg) {
	if m.justClosed == nil {
		m.justClosed = map[string]time.Time{}
	}
	delete(m.reopened, msg.sessionID) // closed again: it may be reopened at once
	sid := msg.sessionID
	for _, e := range m.list.ExternalSessions() {
		if sid != "" && e.Name != msg.name && e.SessionID == sid {
			// Only the closed Claude, still exiting, listed on its own
			// ("pid-123", view only) is hidden.
			m.justClosed[ghostKey(sid)] = time.Now()
			sid = ""
		}
	}
	for _, k := range closedKeys(msg.name, sid, msg.pid) {
		m.justClosed[k] = time.Now()
	}
	m.setExternalSessions(m.list.ExternalSessions())
}

// ghostKey hides a closed Claude still exiting, by session ID, while another
// tile has the same conversation.
func ghostKey(sessionID string) string { return "ghost:" + sessionID }

// closedKeys are the keys a closed session is hidden by.
func closedKeys(name, sessionID string, pid int) []string {
	keys := []string{name}
	if sessionID != "" {
		keys = append(keys, "sid:"+sessionID)
	}
	if pid > 0 {
		keys = append(keys, fmt.Sprintf("pid:%d", pid))
	}
	return keys
}

// newClaudeSession starts a new Claude session in the active project's
// folder (no worktree, no branch); it shows up as a tile and gets focus.
func (m *home) newClaudeSession() tea.Cmd {
	if !m.activeProjectExists() {
		return m.handleError(fmt.Errorf("this project's folder no longer exists; close the tab with ⌃Space X"))
	}
	project := m.projectTabs.Active()
	program := m.program
	logEvent("new Claude session in %s", project)
	return func() tea.Msg {
		name, err := session.StartSession(project, program)
		if err != nil {
			return err
		}
		list, _, _ := session.ListExternalSessions()
		return sessionStartedMsg{name: name, sessions: list}
	}
}

// newTerminal opens another shell in the active project's folder as a grid
// tile, for when the dock is busy (a dev server running in it).
func (m *home) newTerminal() tea.Cmd {
	if !m.activeProjectExists() {
		return m.handleError(fmt.Errorf("this project's folder no longer exists; close the tab with ⌃Space X"))
	}
	project := m.projectTabs.Active()
	w, h := ui.GridTileSize(len(m.gridRows())+1, m.paneWidth, m.contentHeight)
	logEvent("new terminal in %s", project)
	return func() tea.Msg {
		name, err := session.NewProjectShell(project, max(w, 20), max(h, 5))
		if err != nil {
			return err
		}
		list, _, _ := session.ListExternalSessions()
		return sessionStartedMsg{name: name, sessions: list}
	}
}

// keyboardCheckMsg reports Claude panes whose keyboard was restored.
type keyboardCheckMsg struct{ repaired []string }

// keyboardCheck looks every 5s for Claude panes that fell back to line mode
// (Enter does nothing, "^[" echoed) and fixes them (session/keyboard.go).
func keyboardCheck() tea.Cmd {
	return func() tea.Msg {
		time.Sleep(5 * time.Second)
		return keyboardCheckMsg{repaired: session.RepairClaudeKeyboards()}
	}
}

// termIdle reports whether a terminal tmux session sits at its shell prompt
// (nothing typed in it is running), so closing it loses nothing.
func termIdle(name string) bool {
	out, err := exec.Command("tmux", "display-message", "-p", "-t", "="+name+":", "#{pane_current_command}").Output()
	if err != nil {
		return false
	}
	switch strings.TrimSpace(string(out)) {
	case "zsh", "bash", "sh", "fish", "-zsh", "-bash":
		return true
	}
	return false
}
