package whatsapp

// Your corrections on the phone (user, 2026-12-27: "if AI replies wrong I
// delete that message and send the message from my side; you should capture
// what I changed"). WhatsApp tells every linked device when you delete or edit
// a message. When it was one cs wrote, its draft keeps what the AI said; what
// you typed after it is found by the weekly review (weekreview.go), which
// turns the pair into a playbook rule. The deleted answer is also taken out of
// the saved answers at once, so it is not given again before then.

import (
	"strings"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types/events"
)

const deletedText = "[deleted for everyone]"

// replaceWithin: what you type this long after deleting a reply replaces it.
const replaceWithin = 30 * time.Minute

type ownChange int

const (
	deletedForAll ownChange = iota
	deletedForMe
	edited
)

// onOwnChange handles your own delete or edit; true when evt was one.
func (r *Runner) onOwnChange(cli *whatsmeow.Client, evt *events.Message) bool {
	p := evt.Message.GetProtocolMessage()
	if p == nil || !evt.Info.IsFromMe {
		return false
	}
	id, key := p.GetKey().GetID(), chatKey(cli, evt.Info).String()
	switch p.GetType() {
	case waE2E.ProtocolMessage_REVOKE:
		r.corrected(key, id, "", deletedForAll, evt.Info.Timestamp)
	case waE2E.ProtocolMessage_MESSAGE_EDIT:
		if text, _ := messageText(p.GetEditedMessage()); strings.TrimSpace(text) != "" {
			r.corrected(key, id, text, edited, evt.Info.Timestamp)
		}
	default:
		return false
	}
	return true
}

// corrected records that you deleted or edited message id in chat key.
func (r *Runner) corrected(key, id, text string, what ownChange, at time.Time) {
	if id == "" {
		return
	}
	var d Draft
	for _, x := range ReadDrafts() {
		if x.SentID == id {
			d = x
		}
	}
	if d.Key != "" {
		key = d.Key
	}
	var rec Record
	asked := ""
	for _, m := range ReadMessages(key) {
		if m.ID == id {
			rec = m
			break
		}
		if !m.FromMe {
			asked = m.Text
		}
	}
	if rec.ID != "" && !rec.FromMe {
		return // a group admin removed someone else's message
	}
	if d.ID == "" && rec.ByCS && rec.Tile == "" && rec.Text != deletedText {
		d = ownMessageDraft(key, asked, rec) // a campaign message has no draft
	}
	// The chat history the AI reads must match what the client sees.
	if rec.ID != "" {
		switch what {
		case deletedForAll:
			updateRecord(key, id, deletedText)
		case edited:
			updateRecord(key, id, text)
		}
	}
	if d.ID == "" || d.State == "undone" {
		return // typed by you or a session, or already deleted from cs
	}
	_ = UpdateDraft(d.ID, func(x *Draft) {
		x.Fixed = at
		switch what {
		case deletedForAll:
			x.State, x.Note = "undone", "you deleted it on WhatsApp"
		case deletedForMe:
			x.State, x.Note = "undone", "you deleted it only on your side: the client still sees it"
		case edited:
			if x.Wrote == "" {
				x.Wrote = x.Reply
			}
			x.Reply, x.Note = text, "you edited it on WhatsApp"
		}
	})
	CacheForget(d.Project, d.Message, d.Reply)
	did := "deleted"
	if what == edited {
		did = "edited"
	}
	feed("   %s → you %s cs's reply: kept for Monday's review", d.Chat, did)
	appendContactLog(key, "you "+did+" cs's reply: "+clip(oneLine(d.Reply), 120))
}

// ownMessageDraft makes a draft row for a message cs sent without one, so the
// weekly review sees the correction. Empty when the chat has no project.
func ownMessageDraft(key, asked string, rec Record) Draft {
	d := Draft{ID: "own-" + rec.ID, JID: key, Key: key, Chat: savedName(key), Message: asked, Reply: rec.Text,
		At: rec.At, State: "auto", Kind: "CAMPAIGN", SentID: rec.ID, By: "campaign"}
	for _, l := range readCamp().Leads {
		if l.Key == key {
			d.Project, d.Chat = l.Project, l.Name
		}
	}
	if d.Project == "" {
		for _, l := range ReadLinks() {
			if l.JID == key {
				d.Project, d.Chat, d.By = l.Project, l.Name, "cs"
			}
		}
	}
	if d.Project == "" {
		return Draft{}
	}
	if d.Message == "" {
		d.Message = "(cs wrote first)"
	}
	addDraft(d)
	return d
}

// yourReplacement is what you typed yourself after the reply d, up to
// replaceWithin after you deleted it ("" = nothing).
func yourReplacement(d Draft, recs []Record) string {
	until := d.Fixed
	if until.IsZero() {
		until = d.At
	}
	until = until.Add(replaceWithin)
	var out []string
	for _, m := range recs {
		if m.FromMe && !m.ByCS && m.At.After(d.At) && !m.At.After(until) && m.Text != deletedText && len(out) < 3 {
			out = append(out, m.Text)
		}
	}
	return strings.Join(out, " / ")
}

// deletedReply: you deleted this reply, so nothing may follow it up.
func deletedReply(id string) bool {
	for _, d := range ReadDrafts() {
		if d.ID == id {
			return d.State == "undone"
		}
	}
	return false
}
