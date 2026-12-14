package whatsapp

// "typing…" (user, 2026-12-14: "AI should understand he's typing, so he
// will send more"). WhatsApp sends typing notices only to a client marked
// online, so cs marks itself online while auto-reply is dry or on (contacts
// whose privacy settings allow it then see the number "online" while cs
// runs). A chat whose person is typing waits before cs answers, and
// `cs whatsapp read` tells a session the person is typing.

import (
	"context"
	"path/filepath"
	"sync"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

const (
	typingFresh  = 25 * time.Second // a "composing" notice counts this long
	typingMaxHld = 3 * time.Minute  // never hold a reply longer than this
)

var typing = struct {
	sync.Mutex
	at map[string]time.Time // chat → last "composing"
}{at: map[string]time.Time{}}

func typingPath() string { return filepath.Join(Dir(), "typing.json") }

// setTyping records a typing notice (and keeps typing.json for the CLI).
func setTyping(key string, on bool, now time.Time) {
	typing.Lock()
	defer typing.Unlock()
	if on {
		typing.at[key] = now
	} else {
		delete(typing.at, key)
	}
	for k, t := range typing.at {
		if now.Sub(t) > typingFresh {
			delete(typing.at, k)
		}
	}
	_ = writeJSON(typingPath(), typing.at)
}

// typingNow: the person in this chat is typing (read by the runner).
func typingNow(key string) bool {
	typing.Lock()
	defer typing.Unlock()
	t, ok := typing.at[key]
	return ok && time.Since(t) < typingFresh
}

// IsTyping: the same for another process (the CLI), from typing.json.
func IsTyping(key string) bool {
	var m map[string]time.Time
	if readJSON(typingPath(), &m) != nil {
		return false
	}
	t, ok := m[key]
	return ok && time.Since(t) < typingFresh
}

// onTyping handles a chat-state notice from a direct chat.
func (r *Runner) onTyping(cli *whatsmeow.Client, e *events.ChatPresence) {
	if e.IsGroup || e.IsFromMe {
		return
	}
	key := chatKey(cli, types.MessageInfo{MessageSource: e.MessageSource}).String()
	setTyping(key, e.State == types.ChatPresenceComposing, time.Now())
}

// markOnline asks WhatsApp for typing notices while auto-reply is dry or on.
func (r *Runner) markOnline(cli *whatsmeow.Client) {
	if AutoMode() == "off" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := cli.SendPresence(ctx, types.PresenceAvailable); err != nil {
		r.Log("whatsapp: can't mark online for typing notices: %v", err)
	}
}

// waitWhileTyping holds an answer while the person is still typing (at most
// typingMaxHld from since). Returns at once when nobody is typing.
var waitWhileTyping = func(key string, since time.Time) {
	for typingNow(key) && time.Since(since) < typingMaxHld {
		time.Sleep(2 * time.Second)
	}
}
