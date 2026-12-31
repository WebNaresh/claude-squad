package session

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// #4237 (2026-12-30): its session had written to two WhatsApp chats. A reply
// in the first reopened the closed conversation; a reply in the second, two
// hours later, reopened it again in another tile. An open conversation is
// reused, both right after a resume and once `claude agents` lists it.
func TestResumeReusesOpenConversation(t *testing.T) {
	real, err := exec.LookPath("tmux")
	if err != nil {
		t.Skip("no tmux")
	}
	bin, sock := t.TempDir(), fmt.Sprintf("cstest-resume-%d", os.Getpid())
	wrapper := fmt.Sprintf("#!/bin/sh\nexec %s -L %s -f /dev/null \"$@\"\n", real, sock)
	if err := os.WriteFile(filepath.Join(bin, "tmux"), []byte(wrapper), 0o755); err != nil {
		t.Fatal(err)
	}
	fake := filepath.Join(bin, "fakeclaude")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nsleep 60\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Setenv("TMUX", "")
	defer exec.Command(real, "-L", sock, "kill-server").Run()

	agentsMu.Lock()
	oldCache, oldAt := agentsCache, agentsFetched
	agentsCache, agentsFetched = nil, time.Now().Add(time.Hour) // never runs the real claude
	agentsMu.Unlock()
	defer func() {
		agentsMu.Lock()
		agentsCache, agentsFetched = oldCache, oldAt
		agentsMu.Unlock()
		resumed = map[string]resumedTile{}
	}()

	resume := func(id string, open bool) string {
		t.Helper()
		name, wasOpen, err := ResumeSession(t.TempDir(), fake, id, 0)
		if err != nil {
			t.Fatal(err)
		}
		if wasOpen != open {
			t.Errorf("%s: wasOpen=%v, want %v", id, wasOpen, open)
		}
		return name
	}
	first := resume("sess-1", false)
	if again := resume("sess-1", true); again != first {
		t.Errorf("a moment later: opened %s beside %s", again, first)
	}

	// Two hours later only `claude agents` knows it.
	resumed = map[string]resumedTile{}
	out, err := exec.Command("tmux", "display-message", "-p", "-t", "="+first+":", "#{pane_pid}").Output()
	if err != nil {
		t.Fatal(err)
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	agentsMu.Lock()
	agentsCache = []agentInfo{{SessionID: "sess-1", Pid: pid, Kind: "interactive"}}
	agentsMu.Unlock()
	if again := resume("sess-1", true); again != first {
		t.Errorf("listed by claude: opened %s beside %s", again, first)
	}
	if other := resume("sess-2", false); other == first {
		t.Error("another conversation got the same tile")
	}

	// Closed for real: it opens again.
	_ = exec.Command("tmux", "kill-session", "-t", "="+first).Run()
	name := resume("sess-1", false)
	if err := exec.Command("tmux", "has-session", "-t", "="+name).Run(); err != nil {
		t.Errorf("closed conversation not reopened: %s is not running", name)
	}
}
