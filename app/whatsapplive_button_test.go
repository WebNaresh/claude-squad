package app

import (
	"os"
	"strings"
	"testing"

	"claude-squad/session/whatsapp"
	"claude-squad/ui"

	"github.com/charmbracelet/x/ansi"
)

// The live tile's title carries a stop / resume button; a click on it (and
// only on it) pauses or resumes every automatic WhatsApp message.
func TestLiveTileButton(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(whatsapp.Dir(), 0o700)
	_ = whatsapp.SetAutoMode("on")
	draw := func() (*home, string) {
		btn, goC := liveButton()
		tiles := []ui.GridTile{{Title: "WhatsApp live", Status: "view only", Content: "feed", Button: btn, ButtonGo: goC}}
		m := &home{gridTiles: tiles, paneWidth: 100, contentHeight: 10, screenWidth: 130, errBox: ui.NewErrBox()}
		grid := strings.Split(ui.RenderGrid(tiles, 0, 100, 10, 0), "\n")
		lines := []string{"tabs", ""}
		for _, g := range grid {
			lines = append(lines, strings.Repeat(" ", 30)+g)
		}
		m.lastView = strings.Join(lines, "\n")
		return m, ansi.Strip(lines[2])
	}
	m, top := draw()
	i := strings.Index(top, liveStopLabel)
	if i < 0 {
		t.Fatalf("no stop button in the title: %q", top)
	}
	x := ansi.StringWidth(top[:i]) + 2
	h, ok := m.hitGrid(x, 2)
	if !ok || !m.liveButtonHit(h, x, 2) {
		t.Fatalf("click on the button missed: %+v %v", h, ok)
	}
	if m.liveButtonHit(h, 35, 2) {
		t.Fatal("click on the title text counted as the button")
	}
	if hc, _ := m.hitGrid(x, 3); m.liveButtonHit(hc, x, 3) {
		t.Fatal("click in the content counted as the button")
	}
	m.toggleLiveButton()
	if whatsapp.Paused().IsZero() || whatsapp.AutoMode() != "off" {
		t.Fatal("not paused")
	}
	_, top = draw()
	if !strings.Contains(top, liveResumeLabel) {
		t.Fatalf("no resume button after pausing: %q", top)
	}
	m.toggleLiveButton()
	if !whatsapp.Paused().IsZero() || whatsapp.AutoMode() != "on" {
		t.Fatal("not resumed")
	}
}
