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

// bookMax: how long a booked grant waits for its follow-up tile to open.
const bookMax = 7 * 24 * time.Hour

// Grant: tile may message chat without asking until Until.
type Grant struct {
	Tile  string    `json:"tile"`
	Chat  string    `json:"chat"`
	Name  string    `json:"name"`
	Until time.Time `json:"until"`
	By    string    `json:"by,omitempty"` // Claude session id that recorded it
	// Booked: a grant for a tile that isn't open yet, the follow-up issue
	// that sends a promised message ("today sir, will message you once it is
	// live", #3923, 14 Dec). Its hours start when that tile opens; Until is
	// then the last day it may still open.
	Booked bool          `json:"booked,omitempty"`
	For    time.Duration `json:"for,omitempty"`
}

func grantsPath() string { return filepath.Join(Dir(), "grants.json") }

// Grants returns the live grants. A booked one whose tile has opened starts
// its hours now.
func Grants() []Grant {
	var live []Grant
	for _, g := range kept(true) {
		if !g.Booked && tileAlive(g.Tile) {
			live = append(live, g)
		}
	}
	sort.Slice(live, func(i, j int) bool { return live[i].Until.Before(live[j].Until) })
	return live
}

// Booked returns the grants still waiting for their tile.
func Booked() []Grant {
	var out []Grant
	for _, g := range kept(false) {
		if g.Booked {
			out = append(out, g)
		}
	}
	return out
}

// kept: stored grants that still count (an open grant's tile alive, a
// booking within its wait). activate starts bookings whose tile opened.
func kept(activate bool) []Grant {
	if activate { // read-change-write under the lock, so a grant written meanwhile isn't lost
		watchMu.Lock()
		defer watchMu.Unlock()
	}
	var all, out []Grant
	_ = readJSON(grantsPath(), &all)
	changed := false
	now := time.Now()
	for _, g := range all {
		if !now.Before(g.Until) {
			changed = true
			continue
		}
		if g.Booked && activate && tileAlive(g.Tile) {
			g.Booked, g.Until, g.For = false, now.Add(g.For), 0
			changed = true
		}
		if !g.Booked && !tileAlive(g.Tile) {
			changed = true
			continue
		}
		out = append(out, g)
	}
	if changed && activate {
		_ = writeJSON(grantsPath(), out)
	}
	return out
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
	for _, x := range kept(false) {
		if !(x.Tile == tile && x.Chat == chat) {
			keep = append(keep, x)
		}
	}
	_ = writeJSON(grantsPath(), keep)
	return g
}

// Book records a grant for a tile that opens later (a follow-up issue's
// tile): d starts when it opens, and the booking lapses after bookMax.
func Book(tile, chat, name string, d time.Duration) Grant {
	if d <= 0 || d > grantMax {
		d = grantMax
	}
	g := Grant{Tile: tile, Chat: chat, Name: name, Until: time.Now().Add(bookMax), By: os.Getenv("CLAUDE_CODE_SESSION_ID"), Booked: true, For: d}
	watchMu.Lock()
	defer watchMu.Unlock()
	keep := []Grant{g}
	for _, x := range kept(false) {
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
	for _, g := range kept(false) {
		if (tile == "" || g.Tile == tile) && (chat == "" || g.Chat == chat) && (tile != "" || chat != "") {
			n++
			continue
		}
		keep = append(keep, g)
	}
	_ = writeJSON(grantsPath(), keep)
	return n
}
