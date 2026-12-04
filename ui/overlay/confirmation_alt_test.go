package overlay

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// The third answer shows as a button, runs on its key, and is ignored when
// it isn't set.
func TestConfirmationAltAnswer(t *testing.T) {
	c := NewConfirmationOverlay("Close it?")
	c.ConfirmLabel = "Close"
	if c.HandleKeyPress(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a")}) {
		t.Fatal("a closed a dialog with no third answer")
	}
	alt := false
	c.AltKey, c.AltLabel, c.OnAlt = "a", "Archive", func() { alt = true }
	c.SetWidth(64)
	if r := ansi.Strip(c.Render()); !strings.Contains(r, "Archive a") || !strings.Contains(r, "a: Archive") {
		t.Errorf("render %q", r)
	}
	if !c.HandleKeyPress(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a")}) || !alt {
		t.Error("a did not archive")
	}
	alt = false
	c.AltKey = "z"
	if !c.HandleKeyPress(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("Z")}) || !alt {
		t.Error("Shift+Z did not archive")
	}
}
