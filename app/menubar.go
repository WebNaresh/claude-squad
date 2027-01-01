package app

import (
	"claude-squad/config"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// The Mac menu bar item (menubar/main.swift): shows which sessions wait on the
// user while cs is behind other windows. cs writes the ❓ list it already
// shows on its tabs to needs-you.json; the item only reads that file. A click
// there writes the session's row key to menubar-jump, and cs opens that tile.

const (
	menuBarAgentLabel = "dev.claudesquad.menubar"
	// menuJumpFor drops a click cs couldn't act on in time (a dialog was open),
	// so it never moves the selection long after the click.
	menuJumpFor = 10 * time.Second
)

type waitingRow struct {
	Key     string `json:"key"` // rowKey
	Name    string `json:"name"`
	Project string `json:"project"`
	Since   int64  `json:"since"` // unix seconds
}

type waitingList struct {
	Pid     int          `json:"pid"` // the cs that wrote it; not running = list is old
	Waiting []waitingRow `json:"waiting"`
	// Selected is the tile on screen: no popup for a question you're looking at.
	Selected string `json:"selected"`
}

func menuBarFile(name string) string {
	dir, err := config.GetConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, name)
}

// waitingRows lists the sessions waiting on the user, as the tabs count them.
// Rows already in before keep their start time.
func (m *home) waitingRows(before []waitingRow, now time.Time) []waitingRow {
	since := map[string]int64{}
	for _, r := range before {
		since[r.Key] = r.Since
	}
	rows := []waitingRow{}
	add := func(key, name, path string) {
		project := m.projectOf(path)
		if project == "" {
			return // no tab: cs couldn't open it
		}
		at, ok := since[key]
		if !ok {
			at = now.Unix()
		}
		name = strings.TrimSpace(strings.TrimLeft(name, "🟢🔴🟡🔵 "))
		rows = append(rows, waitingRow{key, name, filepath.Base(project), at})
	}
	for _, inst := range m.list.GetInstances() {
		if inst.NeedsYou {
			add(rowKey(inst, nil), inst.Title, inst.Path)
		}
	}
	for _, e := range m.list.ExternalSessions() {
		if e.NeedsYou() {
			add(rowKey(nil, e), e.Title(), e.Path)
		}
	}
	return rows
}

// syncMenuBar runs after each status refresh: it saves the waiting list when
// it changed and acts on a click in the menu bar.
func (m *home) syncMenuBar() tea.Cmd {
	if inTest {
		return nil
	}
	file := menuBarFile("needs-you.json")
	if m.menuBarSaved == "" {
		// First refresh: keep the start times of the cs before this one.
		if data, err := os.ReadFile(file); err == nil {
			var old waitingList
			if json.Unmarshal(data, &old) == nil {
				m.menuBarRows = old.Waiting
			}
		}
	}
	m.menuBarRows = m.waitingRows(m.menuBarRows, time.Now())
	data, err := json.Marshal(waitingList{os.Getpid(), m.menuBarRows, m.selectedRowKey()})
	if err == nil && string(data) != m.menuBarSaved {
		// Renamed into place, so the menu bar never reads half a file.
		if os.WriteFile(file+".tmp", data, 0o600) == nil && os.Rename(file+".tmp", file) == nil {
			m.menuBarSaved = string(data)
		}
	}
	if m.state != stateDefault {
		return nil // a dialog is open: the click waits up to menuJumpFor
	}
	key := takeMenuJump(menuBarFile("menubar-jump"), time.Now())
	if key == "" {
		return nil
	}
	return m.jumpToRow(key)
}

// takeMenuJump reads and removes a click left by the menu bar item; "" when
// there is none or it is too old.
func takeMenuJump(file string, now time.Time) string {
	st, err := os.Stat(file)
	if err != nil {
		return ""
	}
	data, _ := os.ReadFile(file)
	_ = os.Remove(file)
	if now.Sub(st.ModTime()) > menuJumpFor {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// jumpToRow opens one session's tile by row key, switching tab if needed.
func (m *home) jumpToRow(key string) tea.Cmd {
	path := ""
	for _, inst := range m.list.GetInstances() {
		if rowKey(inst, nil) == key {
			path = inst.Path
		}
	}
	for _, e := range m.list.ExternalSessions() {
		if rowKey(nil, e) == key {
			path = e.Path
		}
	}
	project := m.projectOf(path)
	logEvent("menu bar click: %s in %s", key, filepath.Base(project))
	if project == "" {
		return tea.Batch(raiseTerminal, m.handleError(fmt.Errorf("that session is closed")))
	}
	var cmd tea.Cmd
	if project != m.projectTabs.Active() {
		cmd = m.switchProject(m.projectTabs.Select(indexOf(m.projectTabs.Projects(), project)))
	}
	m.selectRowKey(key)
	m.lastPick = time.Now() // picked by hand: no auto-jump away from it
	return tea.Batch(cmd, m.autoFocus(), raiseTerminal)
}

// raiseTerminal brings the Terminal window and tab cs runs in to the front:
// the menu bar item can only activate Terminal as a whole, which may show
// another of its windows.
func raiseTerminal() tea.Msg {
	if os.Getenv("TERM_PROGRAM") != "Apple_Terminal" {
		return nil
	}
	cmd := exec.Command("tty")
	cmd.Stdin = os.Stdin
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	script := fmt.Sprintf(`tell application "Terminal"
	repeat with w in windows
		repeat with t in tabs of w
			if tty of t is %q then
				set miniaturized of w to false
				set selected of t to true
				set index of w to 1
				activate
				return
			end if
		end repeat
	end repeat
end tell`, strings.TrimSpace(string(out)))
	if out, err := exec.Command("osascript", "-e", script).CombinedOutput(); err != nil {
		logEvent("menu bar click: window not raised: %s", firstLineOf(string(out)))
	}
	return nil
}

// InstallMenuBar builds the menu bar item and starts it now and at every login.
func InstallMenuBar() error {
	src := os.Getenv("CS_SOURCE_DIR")
	if src == "" {
		return fmt.Errorf("run it as `cs --install-menubar` (the launcher sets CS_SOURCE_DIR)")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	bin := filepath.Join(home, ".local", "bin", "cs-menubar")
	if out, err := exec.Command("swiftc", "-O", filepath.Join(src, "menubar", "main.swift"), "-o", bin).CombinedOutput(); err != nil {
		return fmt.Errorf("swiftc: %v\n%s", err, out)
	}
	plist := filepath.Join(home, "Library", "LaunchAgents", menuBarAgentLabel+".plist")
	// KeepAlive only after a crash, so Quit in its menu works until next login.
	body := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>%s</string>
	<key>ProgramArguments</key><array><string>%s</string></array>
	<key>RunAtLoad</key><true/>
	<key>KeepAlive</key><dict><key>SuccessfulExit</key><false/></dict>
	<key>ThrottleInterval</key><integer>30</integer>
	<key>ProcessType</key><string>Interactive</string>
</dict>
</plist>
`, menuBarAgentLabel, xmlEscape(bin))
	if err := os.MkdirAll(filepath.Dir(plist), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(plist, []byte(body), 0o644); err != nil {
		return err
	}
	if err := reloadAgent(menuBarAgentLabel, plist); err != nil {
		return err
	}
	fmt.Println("Menu bar item installed. It runs now and at every login. Remove it: cs --uninstall-menubar")
	return nil
}

// UninstallMenuBar stops the menu bar item and removes what InstallMenuBar made.
func UninstallMenuBar() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	_ = exec.Command("launchctl", "bootout", "gui/"+strconv.Itoa(os.Getuid())+"/"+menuBarAgentLabel).Run()
	for _, f := range []string{
		filepath.Join(home, "Library", "LaunchAgents", menuBarAgentLabel+".plist"),
		filepath.Join(home, ".local", "bin", "cs-menubar"),
	} {
		if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	fmt.Println("Menu bar item removed. Put it back: cs --install-menubar")
	return nil
}

// reloadAgent (re)loads a LaunchAgent. bootout returns before launchd has
// removed the job; a bootstrap then hangs or fails, so wait (up to 15s).
func reloadAgent(label, plist string) error {
	domain := "gui/" + strconv.Itoa(os.Getuid())
	_ = exec.Command("launchctl", "bootout", domain+"/"+label).Run()
	for i := 0; i < 30 && exec.Command("launchctl", "print", domain+"/"+label).Run() == nil; i++ {
		time.Sleep(500 * time.Millisecond)
	}
	if out, err := exec.Command("launchctl", "bootstrap", domain, plist).CombinedOutput(); err != nil {
		return fmt.Errorf("launchctl bootstrap: %s", strings.TrimSpace(string(out)))
	}
	return nil
}
