package whatsapp

// Every message and reaction cs sends is logged with the Claude session that
// sent it (user, 2026-12-13: "save to whom we are sending and which session,
// so next time a reply comes, it checks what happened in that session").
// `cs whatsapp history <chat>` shows it; when a reply comes in a chat no
// tile follows any more, the runner hands it to the tile that last wrote
// there, if that tile is still open (adoptFromLog).

import (
	"bufio"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// SentEntry is one line of sent.jsonl.
type SentEntry struct {
	At      time.Time `json:"at"`
	Chat    string    `json:"chat"`
	Name    string    `json:"name"`
	Kind    string    `json:"kind"` // message | reply | reaction
	Text    string    `json:"text"` // first 200 characters, or the emoji
	Tile    string    `json:"tile,omitempty"`
	Session string    `json:"session,omitempty"` // Claude session id
	Dir     string    `json:"dir,omitempty"`
}

func sentLogPath() string { return filepath.Join(Dir(), "sent.jsonl") }

func logSent(e SentEntry) {
	if r := []rune(e.Text); len(r) > 200 {
		e.Text = string(r[:200]) + "…"
	}
	// Who sent it goes first: at the end a long message pushed it past the
	// window's edge (user, 2026-12-18 08:44: "i want to know who given reply").
	by := "cs"
	if e.Tile != "" {
		by = e.Tile
	}
	if e.Kind == "reaction" {
		feed("→ [%s] %s: reacted %s", by, e.Name, e.Text)
	} else {
		feed("→ [%s] %s: %s", by, e.Name, e.Text)
	}
	f, err := os.OpenFile(sentLogPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	b, _ := json.Marshal(e)
	_, _ = f.Write(append(b, '\n'))
}

// SentLog returns the entries for chat ("" = all), oldest first.
func SentLog(chat string) []SentEntry {
	f, err := os.Open(sentLogPath())
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []SentEntry
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		var e SentEntry
		if json.Unmarshal(sc.Bytes(), &e) == nil && (chat == "" || e.Chat == chat) {
			out = append(out, e)
		}
	}
	return out
}

// adoptMaxAge: how old the last send may be for a new reply to go back to
// that tile on its own.
const adoptMaxAge = 7 * 24 * time.Hour

// tileSession: the Claude session id running in tile now, from
// ~/.claude/sessions/<pid>.json ("" = unknown).
var tileSession = func(tile string) string {
	home, _ := os.UserHomeDir()
	files, _ := filepath.Glob(filepath.Join(home, ".claude", "sessions", "*.json"))
	for _, f := range files {
		var d struct {
			PID       int    `json:"pid"`
			Tmux      string `json:"tmux"`
			SessionID string `json:"sessionId"`
		}
		b, err := os.ReadFile(f)
		if err != nil || json.Unmarshal(b, &d) != nil {
			continue
		}
		if strings.SplitN(d.Tmux, ":", 2)[0] != tile || d.PID <= 0 {
			continue
		}
		if p, err := os.FindProcess(d.PID); err != nil || p.Signal(syscall.Signal(0)) != nil {
			continue
		}
		return d.SessionID
	}
	return ""
}

func unwatchedPath() string { return filepath.Join(Dir(), "unwatched.json") }

// unwatchedAt: when the user last ran unwatch on chat.
func unwatchedAt(chat string) (time.Time, bool) {
	m := map[string]time.Time{}
	_ = readJSON(unwatchedPath(), &m)
	t, ok := m[chat]
	return t, ok
}

func markUnwatched(chat string) {
	m := map[string]time.Time{}
	_ = readJSON(unwatchedPath(), &m)
	m[chat] = time.Now()
	_ = writeJSON(unwatchedPath(), m)
}

// clearUnwatched: watch is unwatch's opposite, so it lifts the block.
func clearUnwatched(chat string) {
	m := map[string]time.Time{}
	if readJSON(unwatchedPath(), &m) != nil {
		return
	}
	if _, ok := m[chat]; ok {
		delete(m, chat)
		_ = writeJSON(unwatchedPath(), m)
	}
}

var tileAlive = func(tile string) bool {
	return exec.Command("tmux", "has-session", "-t", "="+tile).Run() == nil
}

// adoptFromLog: a message arrived in a chat no tile follows. If a tile wrote
// there in the last week, it follows the chat again (as if it had just
// sent): an open tile gets the alert, a closed one turns into a WhatsApp-
// window draft in its folder. Open tiles win. Returns the tile, or "".
func adoptFromLog(chat string) string {
	if watched(chat) {
		return ""
	}
	log := SentLog(chat)
	pick := -1
	for i := len(log) - 1; i >= 0; i-- {
		e := log[i]
		if time.Since(e.At) > adoptMaxAge {
			break
		}
		if e.Tile == "" {
			continue
		}
		if after, ok := unwatchedAt(chat); ok && !e.At.After(after) {
			// The user stopped this chat going to tiles: only a newer send
			// may bring it back.
			break
		}
		if tileAlive(e.Tile) {
			// Tile names are reused: an open tile with that name may now
			// run another conversation, which never wrote here (user,
			// 2026-12-18: a personal chat kept landing in cc_claude-squad
			// because an earlier cc_claude-squad had reacted there).
			if s := tileSession(e.Tile); e.Session != "" && s != "" && s != e.Session {
				continue
			}
			pick = i
			break
		}
		if pick < 0 && e.Dir != "" {
			// Closed: delivery to it fails and becomes a WhatsApp-window
			// draft written in its project folder (deliverReplies).
			pick = i
		}
	}
	if pick < 0 {
		return ""
	}
	e := log[pick]
	updateWatches(func(w map[string]Watch) {
		w[wkey(chat, e.Tile)] = Watch{Chat: chat, Tile: e.Tile, Dir: e.Dir, Name: e.Name,
			Sent: time.Now(), Seen: newestIncoming(chat)}
	})
	return e.Tile
}

// sessionLine is how history names the session: tile and Claude session id.
func (e SentEntry) SessionLine() string {
	var parts []string
	if e.Tile != "" {
		parts = append(parts, "tile "+e.Tile)
	}
	if e.Session != "" {
		parts = append(parts, "session "+e.Session)
	}
	if e.Dir != "" {
		parts = append(parts, filepath.Base(e.Dir))
	}
	if len(parts) == 0 {
		return "sent by hand (cs window)"
	}
	return strings.Join(parts, " · ")
}
