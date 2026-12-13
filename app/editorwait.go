package app

// A tile froze on "Save and close the editor to continue…" twice on
// 2026-12-13 (practice-stack_4 in the morning, practice-stack and
// abhyaiska_i1336 at 13:35). Nobody pressed Ctrl+G: the terminal's answer to
// a background-colour query ("\e]11;rgb:213d/2743/33e7\a") reached Claude's
// prompt, and its closing BEL is Ctrl+G, Claude's "edit prompt in $EDITOR".
// VS Code then opened a prompt file holding only "11;rgb:…" and Claude waited
// for it to be closed. cs closes such waits itself: only when the file holds
// nothing but that colour reply, never a prompt someone is writing.

import (
	"claude-squad/session"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

// junkPrompt: the whole prompt file is a (partial) colour reply.
var junkPrompt = regexp.MustCompile(`^\s*(\d*;)?(r?gb|rgba):[0-9a-fA-F/]*\s*$`)

var promptFileRe = regexp.MustCompile(`/claude-prompt-[0-9a-f-]+\.md`)

// releaseJunkEditors ends editor waits opened by a stray colour reply. It
// returns how many it released.
func releaseJunkEditors() int {
	out, err := exec.Command("ps", "-axo", "pid=,etime=,command=").Output()
	if err != nil {
		return 0
	}
	n := 0
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || f[2] != "bash" || !strings.HasSuffix(f[3], "/code") || !strings.Contains(line, " -w ") {
			continue // only the `code -w` wrapper Claude waits on
		}
		path := ""
		for _, tok := range f[4:] {
			if promptFileRe.MatchString(tok) {
				path = strings.TrimSuffix(tok, ":1") // "-g file:1": open at line 1
			}
		}
		if path == "" {
			continue
		}
		b, err := os.ReadFile(path)
		if err != nil || !junkPrompt.Match(b) {
			continue
		}
		pid, err := strconv.Atoi(f[0])
		if err != nil {
			continue
		}
		// The wrapper and the VS Code CLI it started; Claude reads the
		// (junk) file and goes back to its prompt.
		_ = exec.Command("pkill", "-P", strconv.Itoa(pid)).Run()
		if p, err := os.FindProcess(pid); err == nil && p.Kill() == nil {
			n++
			logEvent("daemon: a tile was stuck on \"Save and close the editor\" opened by a stray terminal colour reply (%s); closed it", f[1])
		}
	}
	return n
}

// clearJunkPrompts empties the input box of tiles whose prompt holds only a
// colour reply: after the editor closes, Claude puts the file's text back in
// the prompt ("❯ gb:213d/2743/33e7", abhyaiska_i1336, 13:36). Nobody types
// that on purpose.
func clearJunkPrompts() {
	out, err := exec.Command("tmux", "list-sessions", "-F", "#{session_name}").Output()
	if err != nil {
		return
	}
	for _, name := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if !strings.HasPrefix(name, session.ExternalPrefix) {
			continue
		}
		lines := strings.Split(session.PaneScreen(name), "\n")
		for i := len(lines) - 1; i >= 0 && i >= len(lines)-8; i-- {
			l := strings.TrimSpace(lines[i])
			if !strings.HasPrefix(l, "❯ ") {
				continue
			}
			if junkPrompt.MatchString(strings.TrimPrefix(l, "❯ ")) && session.SendKeys(name, "C-u") == nil {
				logEvent("daemon: %s: cleared a stray terminal colour reply from the prompt", name)
			}
			break
		}
	}
}
