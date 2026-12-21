package app

import (
	"claude-squad/config"
	"claude-squad/session"
	"claude-squad/session/whatsapp"
	"claude-squad/ui"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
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
	if whatsapp.AutoMode() == "off" && whatsapp.Paused().IsZero() {
		return nil // paused counts as on: the tile holds the resume button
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

// The live tile's title button (user, 2026-12-15: "give a kill switch like
// a button, like we have start and stop, and resume as well"): red
// "■ stop auto" pauses every automatic message, green "▶ resume auto" puts
// back what was on. Same switch as `cs whatsapp pause` and p/r in the feed.
const (
	whatsAppLiveLabel = "WhatsApp live"
	liveStopLabel     = "■ stop auto"
	liveResumeLabel   = "▶ resume auto"
)

func liveButton() (text string, goColor bool) {
	if !whatsapp.Paused().IsZero() {
		return liveResumeLabel, true
	}
	return liveStopLabel, false
}

// liveButtonHit: a press at screen column x on title row y of the live tile
// lands on its button. Found by the button's text in the drawn row, so it
// stays right however the title is cut.
func (m *home) liveButtonHit(hit gridHit, x, y int) bool {
	if y != hit.y0 {
		return false
	}
	screen := strings.Split(m.lastView, "\n")
	if y >= len(screen) {
		return false
	}
	row := ansi.Strip(ansi.Cut(screen[y], hit.x0, hit.x0+hit.w0))
	for _, label := range []string{liveStopLabel, liveResumeLabel} {
		if i := strings.Index(row, label); i >= 0 {
			start := hit.x0 + ansi.StringWidth(row[:i]) - 1 // the tag's padding cell
			return x >= start && x <= start+ansi.StringWidth(label)+1
		}
	}
	return false
}

// toggleLiveButton pauses or resumes every automatic WhatsApp message.
func (m *home) toggleLiveButton() tea.Cmd {
	paused := !whatsapp.Paused().IsZero()
	var err error
	if paused {
		err = whatsapp.ResumeAll()
	} else {
		err = whatsapp.PauseAll()
	}
	if err != nil {
		return m.handleError(err)
	}
	for k, c := range m.tileCache { // the other button at once, not on the next capture
		if c.tile.Button != "" {
			c.tile.Button, c.tile.ButtonGo = liveButton()
			c.at = time.Time{}
			m.tileCache[k] = c
		}
	}
	if paused {
		logEvent("whatsapp: resumed from the live tile button")
		return m.handleError(fmt.Errorf("▶ WhatsApp automatic messages back on (auto-replies and campaign as they were)"))
	}
	logEvent("whatsapp: paused from the live tile button")
	return m.handleError(fmt.Errorf("■ WhatsApp paused: no auto-replies, no campaign, no Sonnet drafts (saves Claude usage) · ▶ resume auto to restart"))
}
