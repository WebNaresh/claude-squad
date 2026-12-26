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
	"strings"
	"sync"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

const (
	typingFresh  = 10 * time.Second // a "composing" notice counts this long (WhatsApp repeats it while they type)
	typingMaxHld = 20 * time.Second // never hold a reply longer than this (user: seconds, not minutes)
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
	on := e.State == types.ChatPresenceComposing
	was := typingNow(key)
	setTyping(key, on, time.Now())
	if on && !was && followedChat(key) {
		feed("… %s is typing", chatName(key, nil))
	}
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

// followedChat: a chat cs answers or a session follows (typing lines for
// other chats would only be noise in the live feed).
func followedChat(key string) bool {
	if watched(key) {
		return true
	}
	for _, l := range ReadLinks() {
		if l.JID == key {
			return true
		}
	}
	return false
}

// ---- what the customer sees while cs works (user, 2026-12-14: blue ticks
// when cs is going to answer, and "typing…" while Sonnet reads) ----

type seenInfo struct {
	chat, sender types.JID
	ids          []types.MessageID
}

var seen = struct {
	sync.Mutex
	m map[string]seenInfo
}{m: map[string]seenInfo{}}

// noteSeen remembers which messages to mark read when cs takes the chat up.
func noteSeen(key, chat, sender string, ids ...string) {
	c, err1 := types.ParseJID(chat)
	s, err2 := types.ParseJID(sender)
	if err1 != nil || err2 != nil {
		return
	}
	seen.Lock()
	defer seen.Unlock()
	x := seen.m[key]
	x.chat, x.sender = c, s
	for _, id := range ids {
		x.ids = append(x.ids, types.MessageID(id))
	}
	seen.m[key] = x
}

// answering: cs will send this chat's reply itself (so the customer may see
// blue ticks and "typing…"); a drafts-only chat stays unread for the user.
func answering(key string) bool {
	if AutoMode() != "on" || contactMode(key) == "draft" || contactMode(key) == "off" {
		return false
	}
	for _, l := range ReadLinks() {
		if l.JID == key {
			return l.Mode == "auto" && inScope(key, l.Project)
		}
	}
	// Every group: a message that tags you is answered (user, 2026-12-14:
	// "all groups, if they tag me and I'm busy, it should auto reply"),
	// unless you unlinked that group.
	return strings.HasSuffix(key, "@g.us") && !neverLink(key) && len(AutoScope()) == 0
}

func neverLink(key string) bool {
	for _, n := range readAuto().Never {
		if n == key {
			return true
		}
	}
	return false
}

// presence marks the chat's messages read and shows "typing…" until the
// returned stop is called (refreshed: WhatsApp drops it after ~25 s).
func (r *Runner) presence(key, to string) (stop func()) {
	seen.Lock()
	info := seen.m[key]
	delete(seen.m, key)
	seen.Unlock()
	r.mu.Lock()
	cli := r.client
	r.mu.Unlock()
	jid, err := types.ParseJID(to)
	if cli == nil || err != nil || !answering(key) {
		return func() {}
	}
	if len(info.ids) > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		if err := cli.MarkRead(ctx, info.ids, time.Now(), info.chat, info.sender); err != nil {
			r.Log("whatsapp: mark read: %v", err)
		}
		cancel()
	}
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(8 * time.Second)
		defer t.Stop()
		for {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = cli.SendChatPresence(ctx, jid, types.ChatPresenceComposing, "")
			cancel()
			select {
			case <-done:
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				_ = cli.SendChatPresence(ctx, jid, types.ChatPresencePaused, "")
				cancel()
				return
			case <-t.C:
			}
		}
	}()
	var once sync.Once
	return func() { once.Do(func() { close(done) }) }
}
