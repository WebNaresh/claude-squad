// Package whatsapp links cs to the user's WhatsApp as a linked device (like
// WhatsApp Web, scanned once from the phone) and sends messages for Claude
// sessions, so a message no longer needs Chrome, a contact search and typing.
//
// One process owns the connection: the background issue runner (`cs
// --issues-daemon`), which keeps running when the TUI is closed. The TUI and
// the `cs whatsapp` command talk to it through files in Dir():
//
//	store.db      the linked-device keys (never leaves this Mac)
//	status.json   off | pairing (with the QR text) | linked | error
//	pair.request  present = show a QR and link (written by the TUI)
//	chats.json    contacts and groups, for name lookup
//	outbox/       one JSON file per message to send, and its result
//
// Nothing here goes into activity.log beyond counts: message text and chat
// names stay in Dir(). Dir() is under ~/.claude-squad, never ~/claude-config
// (synced to the team).
package whatsapp

import (
	"claude-squad/config"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
	_ "modernc.org/sqlite" // pure Go SQLite: no C compiler needed
)

// Dir is where the link, status and queue live.
func Dir() string {
	d, err := config.GetConfigDir()
	if err != nil {
		d = filepath.Join(os.Getenv("HOME"), ".claude-squad")
	}
	return filepath.Join(d, "whatsapp")
}

// Status is what the TUI and the CLI read.
type Status struct {
	State   string    `json:"state"` // off | pairing | linked | error
	Phone   string    `json:"phone,omitempty"`
	QR      string    `json:"qr,omitempty"`
	Error   string    `json:"error,omitempty"`
	Updated time.Time `json:"updated"`
}

// Chat is one contact or group, for sending by name.
type Chat struct {
	JID   string `json:"jid"`
	Name  string `json:"name"`
	Group bool   `json:"group,omitempty"`
	// Saved: Name is the user's address-book name, not a push or business
	// name the sender chose (auto-reply links only on saved names).
	Saved bool `json:"saved,omitempty"`
}

// Outgoing is one message waiting in the outbox.
type Outgoing struct {
	To   string `json:"to"`
	Text string `json:"text"`
	// Tile and Dir: the Claude session that sent it, so replies go back
	// there (watch.go). Empty for sends from the cs window.
	Tile    string `json:"tile,omitempty"`
	Dir     string `json:"dir,omitempty"`
	Session string `json:"session,omitempty"` // Claude session id, for the sent log
	// Action: "" (a message), "edit" or "delete" (of TargetID), "file" (File,
	// with Text as caption). actions.go.
	Action   string `json:"action,omitempty"`
	TargetID string `json:"target_id,omitempty"`
	File     string `json:"file,omitempty"`
	// React: an emoji reaction to message ReactID (sent by ReactSender)
	// instead of a text message.
	React       string `json:"react,omitempty"`
	ReactID     string `json:"react_id,omitempty"`
	ReactSender string `json:"react_sender,omitempty"`
	ReactName   string `json:"react_name,omitempty"` // sender's name, when the id wasn't stored
	// Reply*: quote this message (WhatsApp's Reply), so the answer sits under
	// the exact message it answers.
	ReplyID     string `json:"reply_id,omitempty"`
	ReplySender string `json:"reply_sender,omitempty"`
	ReplyName   string `json:"reply_name,omitempty"`
	ReplyText   string `json:"reply_text,omitempty"`
}

// Result is written next to an Outgoing once the runner handled it.
type Result struct {
	OK      bool     `json:"ok"`
	Chat    string   `json:"chat,omitempty"`
	Error   string   `json:"error,omitempty"`
	Matches []string `json:"matches,omitempty"`
	// Mentioned: group members tagged with a real @mention.
	Mentioned []string `json:"mentioned,omitempty"`
	// ID: the sent message's id (to edit or delete it later).
	ID string `json:"id,omitempty"`
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// ReadStatus returns the runner's last status; State "off" when there is none.
func ReadStatus() Status {
	var s Status
	if err := readJSON(filepath.Join(Dir(), "status.json"), &s); err != nil || s.State == "" {
		return Status{State: "off"}
	}
	return s
}

func setStatus(s Status) {
	s.Updated = time.Now()
	_ = writeJSON(filepath.Join(Dir(), "status.json"), s)
}

// RequestPairing asks the runner to show a QR code (the TUI's ⌃Space B).
func RequestPairing() error {
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(Dir(), "pair.request"), []byte(time.Now().Format(time.RFC3339)), 0o600)
}

// CancelPairing stops showing QR codes (the QR window was closed unscanned).
func CancelPairing() { _ = os.Remove(filepath.Join(Dir(), "pair.request")) }

// RequestUnlink asks the runner to log this Mac out of WhatsApp (the same as
// removing it under the phone's Linked devices).
func RequestUnlink() error {
	return os.WriteFile(filepath.Join(Dir(), "unlink.request"), nil, 0o600)
}

func pairingRequested() bool {
	_, err := os.Stat(filepath.Join(Dir(), "pair.request"))
	return err == nil
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// ReadChats returns the saved contacts and groups.
func ReadChats() []Chat {
	var c []Chat
	_ = readJSON(filepath.Join(Dir(), "chats.json"), &c)
	return c
}

// FindChats returns the chats whose name contains q (any case), exact
// matches first.
func FindChats(chats []Chat, q string) []Chat {
	q = strings.ToLower(strings.TrimSpace(q))
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, q)
	var exact, part []Chat
	for _, c := range chats {
		n := strings.ToLower(c.Name)
		user, _, _ := strings.Cut(c.JID, "@")
		switch {
		case n == q:
			exact = append(exact, c)
		case q != "" && strings.Contains(n, q):
			part = append(part, c)
		case len(digits) >= 5 && len(digits) == len(strings.TrimLeft(q, "+ ")) && strings.Contains(user, digits):
			part = append(part, c) // part of a phone number
		}
	}
	if len(exact) > 0 {
		return exact
	}
	return part
}

// resolve turns "to" into one chat: a phone number (digits, + and spaces),
// a JID, or a contact/group name that matches exactly one chat.
func resolve(chats []Chat, to string) (types.JID, string, []string, error) {
	to = strings.TrimSpace(to)
	if strings.Contains(to, "@") {
		j, err := types.ParseJID(to)
		name := to
		for _, c := range chats {
			if c.JID == to && c.Name != "" {
				name = c.Name // reply alerts pass the JID; grants show the name
				break
			}
		}
		return j, name, nil, err
	}
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		if r == '+' || r == ' ' || r == '-' {
			return -1
		}
		return 'x'
	}, to)
	if digits != "" && !strings.Contains(digits, "x") && len(digits) >= 10 {
		return types.NewJID(digits, types.DefaultUserServer), "+" + digits, nil, nil
	}
	found := FindChats(chats, to)
	if len(found) == 1 {
		j, err := types.ParseJID(found[0].JID)
		return j, found[0].Name, nil, err
	}
	var names []string
	for i, c := range found {
		if i == 8 {
			names = append(names, fmt.Sprintf("… %d more", len(found)-8))
			break
		}
		kind := "contact"
		if c.Group {
			kind = "group"
		}
		names = append(names, c.Name+" ("+kind+")")
	}
	if len(found) == 0 {
		return types.JID{}, "", nil, fmt.Errorf("no contact or group named %q", to)
	}
	return types.JID{}, "", names, fmt.Errorf("%q matches %d chats: give the full name", to, len(found))
}

// Queue puts a message in the outbox and waits up to wait for the runner to
// send it.
func Queue(to, text string, wait time.Duration) (Result, error) {
	if strings.TrimSpace(text) == "" {
		return Result{}, fmt.Errorf("empty message")
	}
	dir, _ := os.Getwd()
	return queue(Outgoing{To: to, Text: text, Tile: CurrentTile(), Dir: dir, Session: os.Getenv("CLAUDE_CODE_SESSION_ID")}, wait)
}

// QueueReaction reacts to one message (id, sent by sender) in chat to.
func QueueReaction(to, id, sender, name, emoji string, wait time.Duration) (Result, error) {
	if emoji == "none" {
		emoji = "" // WhatsApp removes the reaction
	} else if !ReactionAllowed(emoji) {
		return Result{}, fmt.Errorf("reaction %q not allowed: use one of %s (never ❤️: people misread it)", emoji, strings.Join(allowedReactions, " "))
	}
	dir, _ := os.Getwd()
	return queue(Outgoing{To: to, React: emoji, ReactID: id, ReactSender: sender, ReactName: name,
		Tile: CurrentTile(), Dir: dir, Session: os.Getenv("CLAUDE_CODE_SESSION_ID")}, wait)
}

// allowedReactions: what the user is fine sending (2026-12-13): a thumb, folded
// hands, celebration, clap, done. Never a heart or a face: customers misread them.
var allowedReactions = []string{"👍", "🙏", "🎉", "👏", "✅"}

func ReactionAllowed(e string) bool {
	for _, a := range allowedReactions {
		if e == a {
			return true
		}
	}
	return false
}

func queue(o Outgoing, wait time.Duration) (Result, error) {
	if st := ReadStatus(); st.State != "linked" {
		return Result{}, fmt.Errorf("WhatsApp is not linked to cs (%s): press Ctrl+Space then B in cs and scan the QR", st.State)
	}
	out := filepath.Join(Dir(), "outbox")
	if err := os.MkdirAll(out, 0o700); err != nil {
		return Result{}, err
	}
	id := fmt.Sprintf("%d", time.Now().UnixNano())
	if err := writeJSON(filepath.Join(out, id+".json"), o); err != nil {
		return Result{}, err
	}
	done := filepath.Join(out, id+".result")
	for end := time.Now().Add(wait); time.Now().Before(end); time.Sleep(300 * time.Millisecond) {
		var r Result
		if err := readJSON(done, &r); err == nil {
			_ = os.Remove(done)
			return r, nil
		}
	}
	// Not handled in time: take it back so it can't go out later unseen.
	if os.Remove(filepath.Join(out, id+".json")) == nil {
		return Result{}, fmt.Errorf("the background runner didn't pick the message up in %s; nothing was sent", wait)
	}
	return Result{}, fmt.Errorf("sending is taking long; check `cs whatsapp status` before sending again")
}

// Runner owns the WhatsApp connection inside the issue runner.
type Runner struct {
	Log    func(format string, args ...any)
	Claude string // the claude binary that writes drafts
	// Projects: the folders a chat may be linked to by its saved name
	// (autoreply.go); nil turns name-linking off.
	Projects func() []string
	// Alert shows the developer a notification (nil: none).
	Alert func(text string)

	connectedAt time.Time // messages older than this are history, never answered

	mu         sync.Mutex
	container  *sqlstore.Container
	client     *whatsmeow.Client
	pairing    bool
	chatsAt    time.Time
	chatsStale atomic.Bool // a group was joined or changed: reload the chat list now
	leadsAt    time.Time
	campAt     time.Time // last campaign look (campaign.go)
	pitchAt    time.Time // last weekly pitch-review look (pitchlearn.go)
	reviewAt   time.Time // last weekly reply-review look (weekreview.go)
	limitAt    time.Time // last look for drafts that failed on a Claude limit (limitretry.go)
	limitRetry limitRetry
	resumed    bool // resumeWaiting ran for this connection
}

// Run keeps WhatsApp linked and sends what's queued until stop closes.
func (r *Runner) Run(stop <-chan struct{}) {
	if err := os.MkdirAll(filepath.Join(Dir(), "outbox"), 0o700); err != nil {
		r.Log("whatsapp: %v", err)
		return
	}
	defer r.close()
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		r.step()
		select {
		case <-stop:
			return
		case <-t.C:
		}
	}
}

func (r *Runner) close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.client != nil {
		r.client.Disconnect()
	}
	if r.container != nil {
		_ = r.container.Close()
	}
}

func (r *Runner) step() {
	ctx := context.Background()
	r.mu.Lock()
	if r.container == nil {
		c, err := sqlstore.New(ctx, "sqlite", "file:"+filepath.Join(Dir(), "store.db")+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)", nil)
		if err != nil {
			r.mu.Unlock()
			setStatus(Status{State: "error", Error: err.Error()})
			return
		}
		r.container = c
	}
	cli, pairing := r.client, r.pairing
	r.mu.Unlock()

	if cli == nil {
		dev, err := r.container.GetFirstDevice(ctx)
		if err != nil {
			setStatus(Status{State: "error", Error: err.Error()})
			return
		}
		// a new link asks the phone for a year of history, not the recent
		// default: old enquiries ("I want to know more…") reach the campaign
		store.DeviceProps.RequireFullSync = proto.Bool(true)
		store.DeviceProps.HistorySyncConfig.FullSyncDaysLimit = proto.Uint32(365)
		cli = whatsmeow.NewClient(dev, nil)
		cli.AddEventHandler(r.onEvent)
		if dev.ID == nil {
			if !pairingRequested() {
				if ReadStatus().State != "off" {
					setStatus(Status{State: "off"})
				}
				return
			}
			r.startPairing(cli)
			return
		}
		r.connectedAt = time.Now()
		r.resumed = false
		if err := cli.Connect(); err != nil {
			setStatus(Status{State: "error", Error: err.Error()})
			return
		}
		r.mu.Lock()
		r.client = cli
		r.mu.Unlock()
		setStatus(Status{State: "linked", Phone: "+" + dev.ID.User})
		r.Log("whatsapp: linked device connected")
		return
	}
	if pairing {
		if !pairingRequested() { // QR window closed unscanned
			cli.Disconnect()
			r.mu.Lock()
			r.client, r.pairing = nil, false
			r.mu.Unlock()
			setStatus(Status{State: "off"})
		}
		return
	}
	if f := filepath.Join(Dir(), "unlink.request"); fileExists(f) {
		_ = os.Remove(f)
		lctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		err := cli.Logout(lctx) // also deletes the device keys from store.db
		cancel()
		r.mu.Lock()
		r.client = nil
		r.mu.Unlock()
		cli.Disconnect()
		_ = os.Remove(filepath.Join(Dir(), "chats.json"))
		st := Status{State: "off"}
		if err != nil {
			st.Error = "unlink: " + err.Error() + " (remove cs under the phone's Linked devices)"
		}
		setStatus(st)
		r.Log("whatsapp: unlinked from cs")
		return
	}
	if cli.IsLoggedIn() {
		if time.Since(r.chatsAt) > 10*time.Minute || r.chatsStale.Swap(false) {
			r.saveChats(ctx, cli)
			go r.markOnline(cli) // typing notices (typing.go)
		}
		r.sendQueued(ctx, cli)
		if !r.resumed && time.Since(r.connectedAt) > 8*time.Second {
			r.resumed = true // after history lands: answer what waited over a restart
			go r.resumeWaiting()
		}
		if fileExists(answerRequest()) {
			go r.answerWaiting()
		}
		if r.leadScanDue() {
			r.leadsAt = time.Now()
			go r.scanLeads()
		}
		if time.Since(r.limitAt) > time.Minute {
			r.limitAt = time.Now()
			go r.retryLimitFailed(time.Now())
			go r.pauseNudges(time.Now())    // "?" after a pause mid-chat (pausenudge.go)
			go r.remindWaiting(time.Now())  // a held reply you haven't answered (holdonce.go)
			go r.morningAnswers(time.Now()) // night messages, answered from 10:00
			go r.whenLiveTick(time.Now())   // "message them once it is live" (whenlive.go)
		}
		if time.Since(r.pitchAt) > time.Hour || fileExists(pitchRequest()) {
			r.pitchAt = time.Now()
			go r.pitchLearnTick() // weekly pitch review (pitchlearn.go)
		}
		if time.Since(r.reviewAt) > time.Hour || fileExists(reviewRequest()) {
			r.reviewAt = time.Now()
			go r.reviewTick(time.Now()) // Monday: replies that went wrong become an issue (weekreview.go)
		}
		if r.campaignDue() {
			r.campAt = time.Now()
			campTeam = func() map[string]bool { return teamUsers(cli) } // members by phone too
			go r.campaignTick(func(phone string) (bool, error) {
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				defer cancel()
				res, err := cli.IsOnWhatsApp(ctx, []string{"+" + phone})
				if err != nil || len(res) == 0 {
					return false, fmt.Errorf("unknown")
				}
				return res[0].IsIn, nil
			})
		}
	}
}

func (r *Runner) startPairing(cli *whatsmeow.Client) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	qr, err := cli.GetQRChannel(ctx)
	if err != nil {
		cancel()
		setStatus(Status{State: "error", Error: err.Error()})
		return
	}
	if err := cli.Connect(); err != nil {
		cancel()
		setStatus(Status{State: "error", Error: err.Error()})
		return
	}
	r.mu.Lock()
	r.client, r.pairing = cli, true
	r.mu.Unlock()
	r.Log("whatsapp: showing QR to link")
	go func() {
		defer cancel()
		for item := range qr {
			switch {
			case item.Event == "code":
				setStatus(Status{State: "pairing", QR: item.Code})
			case item == whatsmeow.QRChannelSuccess:
				r.connectedAt = time.Now()
				CancelPairing()
				r.mu.Lock()
				r.pairing = false
				r.mu.Unlock()
				phone := ""
				if cli.Store.ID != nil {
					phone = "+" + cli.Store.ID.User
				}
				setStatus(Status{State: "linked", Phone: phone})
				r.Log("whatsapp: linked")
				return
			default:
				CancelPairing()
				cli.Disconnect()
				r.mu.Lock()
				r.client, r.pairing = nil, false
				r.mu.Unlock()
				msg := item.Event
				if item.Error != nil {
					msg = item.Error.Error()
				}
				setStatus(Status{State: "off", Error: "QR not scanned (" + msg + "): open it again to get a new one"})
				r.Log("whatsapp: linking stopped: %s", item.Event)
				return
			}
		}
	}()
}

func (r *Runner) onEvent(evt any) {
	switch e := evt.(type) {
	case *events.Message:
		r.mu.Lock()
		cli, pairing := r.client, r.pairing
		r.mu.Unlock()
		if cli != nil && !pairing {
			if r.onOwnChange(cli, e) {
				return // you deleted or edited a message (corrections.go)
			}
			if !e.Info.IsFromMe && !e.Info.Timestamp.Before(r.connectedAt) {
				// A reply in a chat no tile follows: back to the tile that
				// last wrote there, if it's still open (sentlog.go).
				if t := adoptFromLog(chatKey(cli, e.Info).String()); t != "" {
					r.Log("whatsapp: a reply came in a chat tile %s wrote to earlier; it follows it again", t)
				}
			}
			if key, ok := r.recordMessage(cli, e); ok {
				r.onReply(cli, e, key.String())
				if e.Info.IsFromMe && !e.Info.Timestamp.Before(r.connectedAt) && !sentByCS(key.String(), e.Info.ID) {
					if n := dropDraftsAnsweredByUser(key.String(), cli); n > 0 {
						r.Log("whatsapp: you replied yourself, dropped %d draft(s) in the WhatsApp window", n)
					}
				}
			}
			r.onMessage(cli, e)
		}
	case *events.DeleteForMe:
		r.mu.Lock()
		cli := r.client
		r.mu.Unlock()
		if cli != nil && e.IsFromMe && !e.FromFullSync {
			r.corrected(sentKey(cli, e.ChatJID), e.MessageID, "", deletedForMe, e.Timestamp)
		}
	case *events.JoinedGroup, *events.GroupInfo:
		r.chatsStale.Store(true) // a new or renamed group shows up for sends at once
	case *events.ChatPresence:
		r.mu.Lock()
		cli := r.client
		r.mu.Unlock()
		if cli != nil {
			r.onTyping(cli, e)
		}
	case *events.HistorySync:
		r.mu.Lock()
		cli := r.client
		r.mu.Unlock()
		if cli != nil {
			r.onHistory(cli, e)
		}
	case *events.LoggedOut:
		// Removed from the phone's Linked devices.
		r.mu.Lock()
		if r.client != nil {
			r.client.Disconnect()
		}
		r.client = nil
		r.mu.Unlock()
		setStatus(Status{State: "off", Error: "unlinked from the phone"})
		r.Log("whatsapp: unlinked from the phone")
	}
}

func (r *Runner) saveChats(ctx context.Context, cli *whatsmeow.Client) {
	r.chatsAt = time.Now()
	var chats []Chat
	if contacts, err := cli.Store.Contacts.GetAllContacts(ctx); err == nil {
		saveContactNames(ctx, cli, contacts)
		for jid, c := range contacts {
			name, saved := c.FullName, c.FullName != ""
			if name == "" {
				name = c.BusinessName
			}
			if name == "" {
				name = c.PushName
			}
			if name == "" || jid.Server != types.DefaultUserServer {
				continue
			}
			chats = append(chats, Chat{JID: jid.String(), Name: name, Saved: saved})
		}
	}
	if groups, err := cli.GetJoinedGroups(ctx); err == nil {
		for _, g := range groups {
			chats = append(chats, Chat{JID: g.JID.String(), Name: g.Name, Group: true})
		}
	}
	if len(chats) == 0 {
		return
	}
	have := map[string]bool{}
	for _, c := range chats {
		have[c.JID] = true
	}
	for _, c := range ReadChats() { // names learnt from messages (onHistory)
		if !have[c.JID] {
			chats = append(chats, c)
		}
	}
	sort.Slice(chats, func(i, j int) bool { return chats[i].Name < chats[j].Name })
	_ = writeJSON(filepath.Join(Dir(), "chats.json"), chats)
}

// sentAt spaces out sends: one message per 3s at most, so a stuck loop in
// some session can't flood a chat (WhatsApp bans numbers that burst).
var sentAt time.Time

func (r *Runner) sendQueued(ctx context.Context, cli *whatsmeow.Client) {
	out := filepath.Join(Dir(), "outbox")
	files, _ := filepath.Glob(filepath.Join(out, "*.json"))
	sort.Strings(files)
	held := map[string]bool{} // chats in a typing pause (series.go)
	for _, f := range files {
		if time.Since(sentAt) < 3*time.Second {
			return
		}
		var m Outgoing
		if err := readJSON(f, &m); err != nil {
			continue
		}
		if j, _, _, err := resolve(ReadChats(), m.To); err == nil &&
			mustWait(held, sentKey(cli, j), m, strings.TrimSuffix(filepath.Base(f), ".json"), time.Now()) {
			continue // other chats go on
		}
		// Taken off the queue first: a crash mid-send never sends it twice.
		if os.Remove(f) != nil {
			continue // the sender took it back (timed out)
		}
		res := strings.TrimSuffix(f, ".json") + ".result"
		jid, name, matches, err := resolve(ReadChats(), m.To)
		if err != nil && len(matches) == 0 && time.Since(r.chatsAt) > 30*time.Second {
			// A group made or joined since the last reload: reload once and look again.
			r.saveChats(ctx, cli)
			jid, name, matches, err = resolve(ReadChats(), m.To)
		}
		if err != nil {
			_ = writeJSON(res, Result{Error: err.Error(), Matches: matches})
			continue
		}
		sctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		if m.Action != "" {
			if m.Action == "file" {
				cancel()
				sctx, cancel = context.WithTimeout(ctx, 2*time.Minute) // uploads take longer
			}
			line, id, err := r.sendAction(sctx, cli, jid, m)
			cancel()
			sentAt = time.Now()
			if err != nil {
				_ = writeJSON(res, Result{Error: err.Error(), Chat: name})
				r.Log("whatsapp: %s failed", m.Action)
				continue
			}
			key := sentKey(cli, jid)
			if m.Action == "file" {
				chatSentAt[key] = sentAt
				r.markChatRead(ctx, cli, jid) // sending a file answers the chat too
			}
			if id != "" {
				storeMessages(key, Record{ID: id, At: time.Now(), From: "me", FromMe: true, Text: line, ByCS: true, Tile: m.Tile})
				watchSent(m.Tile, m.Dir, key, name, nil)
			}
			logSent(SentEntry{At: time.Now(), Chat: key, Name: name, Kind: m.Action, Text: m.Text + map[bool]string{true: " " + filepath.Base(m.File), false: ""}[m.File != ""], Tile: m.Tile, Session: m.Session, Dir: m.Dir})
			_ = writeJSON(res, Result{OK: true, Chat: name})
			r.Log("whatsapp: %s done", m.Action)
			continue
		}
		if m.ReactID != "" {
			sender := r.senderOf(sctx, cli, jid, m.ReactSender, m.ReactName)
			if sender.IsEmpty() {
				cancel()
				_ = writeJSON(res, Result{Error: "don't know who sent that message; react on the phone", Chat: name})
				continue
			}
			_, err := cli.SendMessage(sctx, jid, cli.BuildReaction(jid, sender, m.ReactID, m.React))
			cancel()
			sentAt = time.Now()
			if err != nil {
				_ = writeJSON(res, Result{Error: err.Error(), Chat: name})
				r.Log("whatsapp: reaction failed")
				continue
			}
			r.markChatRead(ctx, cli, jid)
			_ = writeJSON(res, Result{OK: true, Chat: name})
			r.Log("whatsapp: reacted %s", m.React)
			logSent(SentEntry{At: time.Now(), Chat: jid.ToNonAD().String(), Name: name, Kind: "reaction", Text: m.React, Tile: m.Tile, Session: m.Session, Dir: m.Dir})
			continue
		}
		msg := &waE2E.Message{Conversation: proto.String(m.Text)}
		var tagged, taggedIDs []string
		if jid.Server == types.GroupServer && strings.Contains(m.Text, "@") {
			if text, ids, names := mentionText(m.Text, groupMembers(sctx, cli, jid), r.mentionPrefer(sctx, cli, jid, m)...); len(ids) > 0 {
				msg = &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{
					Text:        proto.String(text),
					ContextInfo: &waE2E.ContextInfo{MentionedJID: ids},
				}}
				tagged = names
				for _, id := range ids {
					if j, err := types.ParseJID(id); err == nil {
						taggedIDs = append(taggedIDs, j.User)
					}
				}
			}
		}
		if m.ReplyID != "" {
			sender := r.senderOf(sctx, cli, jid, m.ReplySender, m.ReplyName)
			ext := msg.GetExtendedTextMessage()
			if ext == nil {
				ext = &waE2E.ExtendedTextMessage{Text: proto.String(m.Text)}
			}
			if ext.ContextInfo == nil {
				ext.ContextInfo = &waE2E.ContextInfo{}
			}
			ext.ContextInfo.StanzaID = proto.String(m.ReplyID)
			ext.ContextInfo.QuotedMessage = &waE2E.Message{Conversation: proto.String(m.ReplyText)}
			if !sender.IsEmpty() {
				ext.ContextInfo.Participant = proto.String(sender.String())
			}
			msg = &waE2E.Message{ExtendedTextMessage: ext}
		}
		resp, err := cli.SendMessage(sctx, jid, msg)
		cancel()
		sentAt = time.Now()
		if err != nil {
			_ = writeJSON(res, Result{Error: err.Error(), Chat: name})
			r.Log("whatsapp: send failed")
			continue
		}
		chatSentAt[sentKey(cli, jid)] = sentAt
		r.markChatRead(ctx, cli, jid) // before storing ours: "unread" = after our last message
		storeMessages(sentKey(cli, jid), Record{ID: resp.ID, At: time.Now(), From: "me", FromMe: true, Text: m.Text, ByCS: true, Tile: m.Tile})
		watchSent(m.Tile, m.Dir, jid.ToNonAD().String(), name, taggedIDs)
		kind := "message"
		if m.ReplyID != "" {
			kind = "reply"
		}
		logSent(SentEntry{At: time.Now(), Chat: jid.ToNonAD().String(), Name: name, Kind: kind, Text: m.Text, Tile: m.Tile, Session: m.Session, Dir: m.Dir})
		if m.Tile != "" {
			// a Claude session answered the chat: a waiting draft for it is
			// stale (Mosam ji, 2026-12-15 21:18: the reopened tile replied,
			// cs's own WORK draft still waited in the WhatsApp window)
			if n := dropDraftsAnsweredByUser(sentKey(cli, jid), cli); n > 0 {
				feed("   %s → %d waiting draft(s) dropped: session %s answered", name, n, m.Tile)
			}
		}
		_ = writeJSON(res, Result{OK: true, Chat: name, Mentioned: tagged, ID: resp.ID})
		r.Log("whatsapp: sent a message (%d chars)", len([]rune(m.Text)))
	}
}

// senderOf: the JID of who sent a stored message: its saved id, or in a group
// (messages stored before senders were kept) the member with that name; in a
// direct chat the other person.
func (r *Runner) senderOf(ctx context.Context, cli *whatsmeow.Client, chat types.JID, saved, name string) types.JID {
	if j, err := types.ParseJID(saved); saved != "" && err == nil {
		return j
	}
	if chat.Server != types.GroupServer {
		return chat
	}
	for _, mem := range groupMembers(ctx, cli, chat) {
		for _, n := range mem.names {
			if strings.EqualFold(n, name) {
				return mem.jid
			}
		}
	}
	return types.JID{}
}

// QueueReply sends text quoting one stored message (WhatsApp's Reply).
func QueueReply(to, text string, quote Record, wait time.Duration) (Result, error) {
	if strings.TrimSpace(text) == "" {
		return Result{}, fmt.Errorf("empty message")
	}
	dir, _ := os.Getwd()
	return queue(Outgoing{To: to, Text: text, Tile: CurrentTile(), Dir: dir, Session: os.Getenv("CLAUDE_CODE_SESSION_ID"),
		ReplyID: quote.ID, ReplySender: quote.Sender, ReplyName: quote.From, ReplyText: quoteText(quote.Text)}, wait)
}

var localNote = regexp.MustCompile(` \((file: [^)]*|transcribing…|not transcribed[^)]*)\)`)

// quoteText is a stored line as it may go back to WhatsApp inside a quote:
// cs's own notes (a saved photo's local path, "(transcribing…)") stay here.
func quoteText(s string) string { return strings.TrimSpace(localNote.ReplaceAllString(s, "")) }

// unreadIDs: the chat's incoming messages since our last one (at most 30),
// by sender, the way the phone marks a chat read when you answer in it.
func unreadIDs(recs []Record) map[string][]types.MessageID {
	start := 0
	for i := len(recs) - 1; i >= 0; i-- {
		if recs[i].FromMe {
			start = i + 1
			break
		}
	}
	if len(recs)-start > 30 {
		start = len(recs) - 30
	}
	out := map[string][]types.MessageID{}
	for _, m := range recs[start:] {
		if !m.FromMe && m.ID != "" {
			out[m.Sender] = append(out[m.Sender], types.MessageID(m.ID))
		}
	}
	return out
}

// markChatRead: after cs answers or reacts in a chat, its messages show read
// (blue ticks) and the chat's unread badge clears, like answering from the
// phone (user, 2026-12-15: a 👍 on Prajakta's note left "1 unread").
func (r *Runner) markChatRead(ctx context.Context, cli *whatsmeow.Client, jid types.JID) {
	key := sentKey(cli, jid) // a lid chat's messages are stored under the phone key
	for sender, ids := range unreadIDs(ReadMessages(key)) {
		s := jid
		if jid.Server == types.GroupServer {
			p, err := types.ParseJID(sender)
			if err != nil || sender == "" {
				continue
			}
			s = p
		}
		c, cancel := context.WithTimeout(ctx, 10*time.Second)
		if err := cli.MarkRead(c, ids, time.Now(), jid, s); err != nil {
			r.Log("whatsapp: mark read: %v", err)
		}
		cancel()
	}
}
