package whatsapp

// Recent messages, kept on this Mac so a session can read a reply
// (`cs whatsapp read <chat>`) without WhatsApp Web. WhatsApp sends recent
// history once at linking (HistorySync) and each new message after; cs
// keeps the last keepPerChat text messages of each chat in
// Dir()/messages/<chat>.json. Nothing here goes to a log or the shared setup.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

// Record is one stored message.
type Record struct {
	ID     string    `json:"id"`
	At     time.Time `json:"at"`
	From   string    `json:"from"`
	FromMe bool      `json:"from_me,omitempty"`
	Text   string    `json:"text"`
	// ByCS: sent through `cs whatsapp send`, not typed by the user on the
	// phone or WhatsApp Web (watch.go tells the two apart).
	ByCS bool `json:"by_cs,omitempty"`
	// Sender: who sent it (JID), needed to react to it in a group.
	Sender string `json:"sender,omitempty"`
	// Tile: for a message sent through cs, the Claude tile that sent it.
	Tile string `json:"tile,omitempty"`
	// For: for an incoming message, the tile it was routed to (watch.go).
	For string `json:"for,omitempty"`
	// ToTile: it quotes a message a tile sent, so it is meant for that tile
	// even when the user wrote in the chat since (watch.go).
	ToTile bool `json:"to_tile,omitempty"`
	// RawText: a voice note's whisper text before clean-up; Audio: its file
	// while kept (3 days). `read --raw` shows them.
	RawText string `json:"raw_text,omitempty"`
	Audio   string `json:"audio,omitempty"`
}

const keepPerChat = 200

var msgMu sync.Mutex

func messagesFile(chat string) string {
	return filepath.Join(Dir(), "messages", strings.NewReplacer("/", "_", ":", "_").Replace(chat)+".json")
}

// ReadMessages returns a chat's stored messages, oldest first.
func ReadMessages(chat string) []Record {
	var r []Record
	_ = readJSON(messagesFile(chat), &r)
	return r
}

func storeMessages(chat string, recs ...Record) {
	if len(recs) == 0 {
		return
	}
	msgMu.Lock()
	defer msgMu.Unlock()
	_ = os.MkdirAll(filepath.Join(Dir(), "messages"), 0o700)
	all := ReadMessages(chat)
	seen := map[string]bool{}
	for _, r := range all {
		seen[r.ID] = true
	}
	for _, r := range recs {
		if r.ID == "" || !seen[r.ID] {
			all = append(all, r)
			seen[r.ID] = true
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].At.Before(all[j].At) })
	if len(all) > keepPerChat {
		all = all[len(all)-keepPerChat:]
	}
	_ = writeJSON(messagesFile(chat), all)
}

// chatKey is the chat a message is stored under: groups by their id, direct
// chats by the phone number when WhatsApp gives one (it may address them by
// a private "lid" id instead), so a number finds them.
func chatKey(cli *whatsmeow.Client, info types.MessageInfo) types.JID {
	c := info.Chat.ToNonAD()
	if info.IsGroup || c.Server != types.HiddenUserServer {
		return c
	}
	if !info.IsFromMe && info.SenderAlt.Server == types.DefaultUserServer {
		return info.SenderAlt.ToNonAD()
	}
	if info.IsFromMe && info.RecipientAlt.Server == types.DefaultUserServer {
		return info.RecipientAlt.ToNonAD()
	}
	if cli != nil && cli.Store != nil && cli.Store.LIDs != nil {
		if pn, err := cli.Store.LIDs.GetPNForLID(context.Background(), c); err == nil && !pn.IsEmpty() {
			return pn.ToNonAD()
		}
	}
	return c
}

// sentKey is the chat a message we sent is stored under: a private "lid"
// chat by its phone number when WhatsApp knows it, the same key chatKey
// gives their messages. Before, cs's replies to a lid chat were stored apart
// from what the person wrote, so the repeat check and the campaign never saw
// them and one line went out twice (Abhishek Jagtap, 15 Dec 2026).
func sentKey(cli *whatsmeow.Client, jid types.JID) string {
	c := jid.ToNonAD()
	if c.Server == types.HiddenUserServer && cli != nil && cli.Store != nil && cli.Store.LIDs != nil {
		if pn, err := cli.Store.LIDs.GetPNForLID(context.Background(), c); err == nil && !pn.IsEmpty() {
			return pn.ToNonAD().String()
		}
	}
	return c.String()
}

// recordMessage stores a live or history message: text as is, anything
// else as a "[photo] caption" line; a recent voice note is transcribed.
func (r *Runner) recordMessage(cli *whatsmeow.Client, evt *events.Message) (types.JID, bool) {
	text, _ := messageText(evt.Message)
	var audio *waE2E.AudioMessage
	if strings.TrimSpace(text) == "" {
		text, audio = mediaText(evt.Message)
	}
	if strings.TrimSpace(text) == "" {
		return types.JID{}, false
	}
	key := chatKey(cli, evt.Info)
	from := evt.Info.PushName
	if evt.Info.IsFromMe {
		from = "me"
	} else if from == "" {
		from = "+" + evt.Info.Sender.User
	} else {
		addNames(map[string]string{evt.Info.Sender.User: from}, false)
	}
	if audio != nil && cli != nil && time.Since(evt.Info.Timestamp) < transcribeMaxAge && !hasTranscript(key.String(), evt.Info.ID) {
		storeMessages(key.String(), Record{ID: evt.Info.ID, At: evt.Info.Timestamp, From: from, FromMe: evt.Info.IsFromMe, Text: text + " (transcribing…)"})
		r.transcribeLater(cli, key.String(), evt.Info.ID, text, audio)
		return key, true
	}
	storeMessages(key.String(), Record{ID: evt.Info.ID, At: evt.Info.Timestamp, From: from, FromMe: evt.Info.IsFromMe, Text: text, Sender: evt.Info.Sender.ToNonAD().String()})
	// Only chats a session follows: other chats' photos stay on the phone.
	if img := evt.Message.GetImageMessage(); img != nil && cli != nil && time.Since(evt.Info.Timestamp) < photoMaxAge && watched(key.String()) {
		r.savePhotoLater(cli, key.String(), evt.Info.ID, text, img)
	}
	return key, true
}

// onHistory stores the history WhatsApp sends at linking, and remembers the
// names of direct chats that aren't saved contacts.
func (r *Runner) onHistory(cli *whatsmeow.Client, evt *events.HistorySync) {
	n := 0
	var newest time.Time
	names := map[string]string{}
	push := map[string]string{}
	for _, p := range evt.Data.GetPushnames() {
		if j, err := types.ParseJID(p.GetID()); err == nil {
			push[j.User] = p.GetPushname()
		}
	}
	addNames(push, false)
	for _, conv := range evt.Data.GetConversations() {
		jid, err := types.ParseJID(conv.GetID())
		if err != nil {
			continue
		}
		for _, hm := range conv.GetMessages() {
			m, err := cli.ParseWebMessage(jid, hm.GetMessage())
			if err != nil {
				continue
			}
			if key, ok := r.recordMessage(cli, m); ok {
				n++
				if m.Info.Timestamp.After(newest) {
					newest = m.Info.Timestamp
				}
				if !m.Info.IsGroup && !m.Info.IsFromMe && m.Info.PushName != "" {
					names[key.String()] = m.Info.PushName
				}
			}
		}
		if name := conv.GetName(); name != "" {
			if key := jid.ToNonAD(); key.Server == types.GroupServer {
				names[key.String()] = name
			}
		}
	}
	addChatNames(names)
	if n > 0 {
		r.Log("whatsapp: stored %d messages from history (%s, newest %s, chunk %d)", n, evt.Data.GetSyncType(), newest.Local().Format("02 Jan 15:04"), evt.Data.GetChunkOrder())
	}
}

// addChatNames adds chats that aren't in the contact list (a person who
// wrote first, a group not fetched yet) so a name finds them.
func addChatNames(names map[string]string) {
	if len(names) == 0 {
		return
	}
	msgMu.Lock()
	defer msgMu.Unlock()
	chats := ReadChats()
	have := map[string]bool{}
	for _, c := range chats {
		have[c.JID] = true
	}
	for jid, name := range names {
		if !have[jid] {
			chats = append(chats, Chat{JID: jid, Name: name, Group: strings.HasSuffix(jid, "@"+types.GroupServer)})
		}
	}
	sort.Slice(chats, func(i, j int) bool { return chats[i].Name < chats[j].Name })
	_ = writeJSON(filepath.Join(Dir(), "chats.json"), chats)
}

// ResolveChat finds one chat by name, number or id, for reading.
func ResolveChat(q string) (jid, name string, err error) {
	j, n, matches, err := resolve(ReadChats(), q)
	if err != nil {
		if len(matches) > 0 {
			err = fmt.Errorf("%v: %s", err, strings.Join(matches, ", "))
		}
		return "", "", err
	}
	return j.ToNonAD().String(), n, nil
}
