package whatsapp

// What Claude sees about a chat before it replies or writes a follow-up
// (user, 2026-12-14: "it should have all context of the last message sent:
// why we sent it, the session that sent it, and what that session did").
// Each message cs sent is marked with the tile that sent it, and for the
// last few sessions that wrote in the chat Claude gets what the session was
// asked, what it said just before sending, and its latest report, read from
// the session's own Claude transcript (sent.jsonl keeps its session id).

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// claudeProjectsDir holds Claude Code's transcripts (<dir>/<session>.jsonl).
var claudeProjectsDir = func() string {
	h, _ := os.UserHomeDir()
	return filepath.Join(h, ".claude", "projects")
}

// chatHistory returns the chat's last n messages as lines for Claude, and a
// block on the sessions that sent the cs messages among them ("" if none).
func chatHistory(key string, n int) (convo, sessions string) {
	recs := ReadMessages(key)
	if len(recs) > n {
		recs = recs[len(recs)-n:]
	}
	log := SentLog(key)
	var lines []string
	var order []SentEntry // sessions, newest first, distinct
	seen := map[string]bool{}
	for i := len(recs) - 1; i >= 0; i-- {
		m := recs[i]
		who := "them"
		if strings.HasSuffix(key, "@g.us") && m.From != "" {
			who = m.From // in a group: who wrote it, and whether a teammate did
			if teamSender(m.Sender) {
				who += ", team"
			}
		}
		if m.FromMe {
			who = "developer"
			if m.ByCS || m.Tile != "" { // typed by hand: plain "developer"
				who = "developer, sent by cs"
				if e, ok := sentBy(log, m); ok {
					who = fmt.Sprintf("developer, sent by session %s (%s)", e.Tile, filepath.Base(e.Dir))
					if e.Session != "" && !seen[e.Session] && len(order) < 3 {
						seen[e.Session] = true
						order = append(order, e)
					}
				} else if m.Tile != "" {
					who = "developer, sent by session " + m.Tile
				}
			}
		}
		lines = append([]string{fmt.Sprintf("[%s %s] %s", m.At.Format("02 Jan 15:04"), who, clip(m.Text, 300))}, lines...)
	}
	var b strings.Builder
	for _, e := range order {
		if d := sessionDigest(e); d != "" {
			b.WriteString(d)
			b.WriteString("\n")
		}
	}
	return strings.Join(lines, "\n"), strings.TrimSpace(b.String())
}

// sentBy finds the sent.jsonl entry for a message cs sent: same tile when
// known, closest time within 2 minutes.
func sentBy(log []SentEntry, m Record) (SentEntry, bool) {
	var best SentEntry
	gap := 2 * time.Minute
	for _, e := range log {
		if e.Kind == "reaction" || (m.Tile != "" && e.Tile != m.Tile) {
			continue
		}
		d := e.At.Sub(m.At)
		if d < 0 {
			d = -d
		}
		if d <= gap {
			best, gap = e, d
		}
	}
	return best, best.Tile != "" || best.Session != ""
}

// sessionDigest is what one session was doing when it wrote in the chat.
func sessionDigest(e SentEntry) string {
	matches, _ := filepath.Glob(filepath.Join(claudeProjectsDir(), "*", e.Session+".jsonl"))
	if len(matches) == 0 {
		return ""
	}
	f, err := os.Open(matches[0])
	if err != nil {
		return ""
	}
	defer f.Close()
	var task, said, latest string
	var asks []string
	cut := e.At.Add(time.Minute)
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1024*1024), 32*1024*1024)
	for sc.Scan() {
		var line struct {
			Type      string    `json:"type"`
			Timestamp time.Time `json:"timestamp"`
			Message   struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(sc.Bytes(), &line) != nil || (line.Type != "user" && line.Type != "assistant") {
			continue
		}
		text := contentText(line.Message.Content)
		if text == "" {
			continue
		}
		before := line.Timestamp.Before(cut)
		switch line.Type {
		case "user":
			if task == "" {
				task = text
			}
			if before {
				asks = append(asks, text)
			}
		case "assistant":
			if before {
				said = text
			}
			latest = text
		}
	}
	if len(asks) > 2 {
		asks = asks[len(asks)-2:]
	}
	for i := range asks {
		asks[i] = clip(oneLine(asks[i]), 300)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Session %s (%s) wrote in this chat at %s:\n", e.Tile, filepath.Base(e.Dir), e.At.Format("02 Jan 15:04"))
	fmt.Fprintf(&b, "- its task: %s\n", clip(oneLine(task), 300))
	if len(asks) > 0 {
		fmt.Fprintf(&b, "- what it was asked last before sending: %s\n", strings.Join(asks, " | "))
	}
	if said != "" {
		fmt.Fprintf(&b, "- what it said just before sending (why it wrote): %s\n", clip(oneLine(said), 600))
	}
	if latest != "" && latest != said {
		fmt.Fprintf(&b, "- its latest report: %s\n", clip(oneLine(latest), 600))
	}
	return b.String()
}

// contentText is the typed text of a transcript message: a plain string or
// its text parts; tool calls, tool results and image paths are left out.
func contentText(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return strings.TrimSpace(s)
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) != nil {
		return ""
	}
	var out []string
	for _, p := range parts {
		if p.Type == "text" && !strings.HasPrefix(p.Text, "[Image: source:") {
			out = append(out, p.Text)
		}
	}
	return strings.TrimSpace(strings.Join(out, " "))
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }
