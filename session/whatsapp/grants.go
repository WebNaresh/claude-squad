package whatsapp

// Auto-send: the user lets ONE Claude tile message ONE chat without asking
// Send / Edit / Don't send each time (user, 2026-12-13 23:56: "AI needs to
// send a lot of messages to the tester; I don't want to interfere, but I want
// to control it, for that session only"). Granted only when the user's own
// message in that tile asks for it (whatsapp skill), for grantMax at most;
// deleting still asks. `cs whatsapp allow --off` ends it.

import (
	"os"
	"path/filepath"
	"sort"
	"time"
)

const grantMax = 12 * time.Hour

// Grant: tile may message chat without asking until Until.
type Grant struct {
	Tile  string    `json:"tile"`
	Chat  string    `json:"chat"`
	Name  string    `json:"name"`
	Until time.Time `json:"until"`
	By    string    `json:"by,omitempty"` // Claude session id that recorded it
}

func grantsPath() string { return filepath.Join(Dir(), "grants.json") }

// Grants returns the live grants.
func Grants() []Grant {
	var all, live []Grant
	_ = readJSON(grantsPath(), &all)
	for _, g := range all {
		if time.Now().Before(g.Until) && tileAlive(g.Tile) {
			live = append(live, g)
		}
	}
	sort.Slice(live, func(i, j int) bool { return live[i].Until.Before(live[j].Until) })
	return live
}

// Allowed: tile may message chat without asking right now.
func Allowed(tile, chat string) (Grant, bool) {
	for _, g := range Grants() {
		if g.Tile == tile && g.Chat == chat {
			return g, true
		}
	}
	return Grant{}, false
}

// Allow records a grant for hours (capped at grantMax).
func Allow(tile, chat, name string, d time.Duration) Grant {
	if d <= 0 || d > grantMax {
		d = grantMax
	}
	g := Grant{Tile: tile, Chat: chat, Name: name, Until: time.Now().Add(d), By: os.Getenv("CLAUDE_CODE_SESSION_ID")}
	watchMu.Lock()
	defer watchMu.Unlock()
	keep := []Grant{g}
	for _, x := range Grants() {
		if !(x.Tile == tile && x.Chat == chat) {
			keep = append(keep, x)
		}
	}
	_ = writeJSON(grantsPath(), keep)
	return g
}

// Disallow ends grants: tile and chat both set = that one; only tile = all of
// that tile's; only chat = every tile's on that chat. Returns how many.
func Disallow(tile, chat string) int {
	watchMu.Lock()
	defer watchMu.Unlock()
	var keep []Grant
	n := 0
	for _, g := range Grants() {
		if (tile == "" || g.Tile == tile) && (chat == "" || g.Chat == chat) && (tile != "" || chat != "") {
			n++
			continue
		}
		keep = append(keep, g)
	}
	_ = writeJSON(grantsPath(), keep)
	return n
}
