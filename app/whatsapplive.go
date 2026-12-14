package app

import (
	"claude-squad/config"
	"claude-squad/session"
	"claude-squad/session/whatsapp"
	"claude-squad/ui"
	"os"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"
)

// The WhatsApp live tile (user, 2026-12-14: "by default it should show one
// session running, so I can understand what is happening"): while
// auto-reply is dry or on, cs keeps a terminal tile running
// `cs whatsapp live` in cs's own project tab (CS_SOURCE_DIR), else the
// active one. Closing it is fine: it comes back on the next start or when
// auto-reply is switched on again.

// whatsAppLiveDir picks the project folder the tile lives in.
func (m *home) whatsAppLiveDir() string {
	src := os.Getenv("CS_SOURCE_DIR")
	for _, p := range config.LoadConfig().OpenProjects {
		if src != "" && filepath.Clean(p) == filepath.Clean(src) {
			return p
		}
	}
	return m.projectTabs.Active()
}

// ensureWhatsAppLive opens the live tile if auto-reply is on and it isn't.
func (m *home) ensureWhatsAppLive() tea.Cmd {
	if whatsapp.AutoMode() == "off" {
		return nil
	}
	dir := m.whatsAppLiveDir()
	if dir == "" {
		return nil
	}
	w, h := ui.GridTileSize(len(m.gridRows())+1, m.paneWidth, m.contentHeight)
	return func() tea.Msg {
		_, started, err := session.EnsureWhatsAppLive(dir, max(w, 40), max(h, 8))
		if err != nil {
			logEvent("whatsapp live tile: %v", err)
			return nil
		}
		if !started {
			return nil
		}
		logEvent("whatsapp live tile opened in %s", filepath.Base(dir))
		list, _, _ := session.ListExternalSessions()
		return liveTileMsg{sessions: list}
	}
}

// liveTileMsg shows the new live tile without selecting it: it opens on its
// own and must not take the keyboard from the tile you are typing in.
type liveTileMsg struct{ sessions []*session.ExternalSession }
