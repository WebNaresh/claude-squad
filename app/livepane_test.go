package app

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/stretchr/testify/require"
)

func TestTmuxKey(t *testing.T) {
	for name, want := range map[string]string{
		"alt+backspace": "M-BSpace", // Option+Backspace: delete word
		"ctrl+w":        "C-w",
		"ctrl+u":        "C-u",
		"backspace":     "BSpace",
		"alt+d":         "M-d",
		"alt+enter":     "M-Enter",
		"shift+tab":     "BTab",
		"alt+up":        "M-Up",
	} {
		got, ok := tmuxKey(name)
		require.True(t, ok, name)
		require.Equal(t, want, got, name)
	}
	_, ok := tmuxKey("alt+f13")
	require.False(t, ok)
}

func TestCtrlGNotSentToTile(t *testing.T) {
	// ctrl+g would open Claude's prompt in VS Code and lock the tile.
	// A missing target makes tmux fail, so a nil error means it was dropped.
	if err := sendKey("cs-no-such-session-ctrlg", tea.KeyMsg{Type: tea.KeyCtrlG}); err != nil {
		t.Errorf("ctrl+g reached tmux: %v", err)
	}
}

func TestClaudeProcess(t *testing.T) {
	for cmd, want := range map[string]bool{"2.1.346": true, "claude": true, "node": true, "zsh": false, "bash": false, "vim": false, "-zsh": false} {
		if got := claudeProcess.MatchString(cmd); got != want {
			t.Errorf("%q: got %v want %v", cmd, got, want)
		}
	}
}
