package whatsapp

// Real @mentions in groups. Typing "@Siddhi" is only text to WhatsApp; a
// mention is "@<id>" in the text plus the member's id in the message's
// mention list, which WhatsApp shows as the highlighted name and notifies.
// A session writes "@Siddhi" or "@Siddhi Bhosale"; cs swaps in the id when
// exactly one group member matches, and leaves the text alone otherwise.

import (
	"context"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
)

// member is a group member with every name cs knows for them.
type member struct {
	jid   types.JID // the id WhatsApp addresses them by in this group
	names []string
	ids   []string // user part of every id they have: group id, phone, lid
}

// has reports whether user id u (digits) is one of the member's ids.
func (m member) has(u string) bool {
	for _, id := range m.ids {
		if id == u {
			return true
		}
	}
	return false
}

// groupMembers lists a group's members with their names from names.json
// (saved contacts, push names) under any of their ids.
func groupMembers(ctx context.Context, cli *whatsmeow.Client, group types.JID) []member {
	info, err := cli.GetGroupInfo(ctx, group)
	if err != nil || info == nil {
		return nil
	}
	known := ReadNames()
	var out []member
	for _, p := range info.Participants {
		m := member{jid: p.JID}
		pn, lid := p.PhoneNumber, p.LID
		if p.JID.Server == types.DefaultUserServer && pn.IsEmpty() {
			pn = p.JID
		}
		if p.JID.Server == types.HiddenUserServer && lid.IsEmpty() {
			lid = p.JID
		}
		// A group that hides numbers gives only the lid: look the phone up,
		// so "@+91 90280 76388" and names saved under the number still match.
		if cli.Store != nil && cli.Store.LIDs != nil {
			if pn.IsEmpty() && !lid.IsEmpty() {
				if j, err := cli.Store.LIDs.GetPNForLID(ctx, lid); err == nil {
					pn = j
				}
			}
			if lid.IsEmpty() && !pn.IsEmpty() {
				if j, err := cli.Store.LIDs.GetLIDForPN(ctx, pn); err == nil {
					lid = j
				}
			}
		}
		seen := map[string]bool{}
		for _, j := range []types.JID{p.JID, pn, lid} {
			if j.User != "" && !m.has(j.User) {
				m.ids = append(m.ids, j.User)
			}
			if n := strings.TrimSpace(known[j.User]); n != "" && !seen[n] {
				seen[n] = true
				m.names = append(m.names, n)
			}
		}
		if d := strings.TrimSpace(p.DisplayName); d != "" && !seen[d] {
			m.names = append(m.names, d)
		}
		out = append(out, m)
	}
	return out
}

// mentionText turns "@Name" into real mentions: the longest name or first
// name after an "@" that matches exactly one member becomes "@<id>". It
// returns the new text, the mentioned ids and their names.
//
// prefer settles a name two members share (a firm's two phones both saved
// as "Kolte And Associates", 21 Dec 2026): user ids in order of preference,
// the sender of the quoted message first, then the chat's latest senders.
// The first of them that is one of the tied members gets the tag. "@" plus
// a phone number ("@+91 90280 76388", "@919028076388") tags that member.
func mentionText(text string, members []member, prefer ...string) (string, []string, []string) {
	type cand struct {
		label string
		who   int
	}
	var cands []cand
	for i, m := range members {
		for _, id := range m.ids {
			if len(id) >= 10 && id[0] != '0' {
				cands = append(cands, cand{"+" + id, i}, cand{id, i})
				if strings.HasPrefix(id, "91") && len(id) == 12 {
					cands = append(cands,
						cand{"+91 " + id[2:7] + " " + id[7:], i},
						cand{"+91 " + id[2:], i},
						cand{id[2:], i})
				}
			}
		}
	}
	for i, m := range members {
		for _, n := range m.names {
			cands = append(cands, cand{n, i})
			if f := strings.Fields(n); len(f) > 1 {
				cands = append(cands, cand{f[0], i})
			}
		}
	}
	// Longest first, so "@Siddhi Bhosale" wins over "@Siddhi".
	sort.SliceStable(cands, func(a, b int) bool { return len(cands[a].label) > len(cands[b].label) })

	var b strings.Builder
	var mentioned, names []string
	added := map[string]bool{}
	rest := text
	for {
		at := strings.IndexByte(rest, '@')
		if at < 0 {
			b.WriteString(rest)
			break
		}
		b.WriteString(rest[:at])
		after := rest[at+1:]
		matched := false
		for _, c := range cands {
			if len(after) < len(c.label) || !strings.EqualFold(after[:len(c.label)], c.label) {
				continue
			}
			// whole word only: "@Sid" must not match "Siddhi"
			if len(after) > len(c.label) {
				if r := rune(after[len(c.label)]); unicode.IsLetter(r) || unicode.IsDigit(r) {
					continue
				}
			}
			// a label two members share (two "Rahul"s) is never guessed,
			// unless one of them is the person being answered (prefer)
			tied := map[int]bool{}
			for _, d := range cands {
				if strings.EqualFold(d.label, c.label) {
					tied[d.who] = true
				}
			}
			who := -1
			if len(tied) == 1 {
				who = c.who
			} else {
				for _, u := range prefer {
					for i := range tied {
						if members[i].has(u) {
							who = i
							break
						}
					}
					if who >= 0 {
						break
					}
				}
			}
			if who < 0 {
				continue
			}
			j := members[who].jid
			b.WriteString("@" + j.User)
			if !added[j.String()] {
				added[j.String()] = true
				mentioned = append(mentioned, j.String())
				label := "+" + j.User
				if len(members[who].names) > 0 {
					label = members[who].names[0]
				}
				names = append(names, label)
			}
			rest = after[len(c.label):]
			matched = true
			break
		}
		if !matched {
			b.WriteByte('@')
			rest = after
		}
	}
	return b.String(), mentioned, names
}

var inlinePoint = regexp.MustCompile(`(^|[\s.:])(\(?[a-e1-9]\)|[1-9]\.)\s`)

// InlineList: a long message whose 2+ points (a) b) / 1) 2) / 1. 2.) sit
// inside one paragraph instead of on their own lines.
func InlineList(text string) bool {
	for _, para := range strings.Split(text, "\n") {
		if len(para) > 160 && len(inlinePoint.FindAllString(para, -1)) >= 2 {
			return true
		}
	}
	return false
}

// MaxHumanLen: the longest message a person really types on WhatsApp. The
// developer's own longest work messages are ~350 characters.
const MaxHumanLen = 450

// TooLong: over MaxHumanLen characters (links don't count: they're pasted).
func TooLong(text string) bool {
	return len([]rune(urlRe.ReplaceAllString(text, ""))) > MaxHumanLen
}

var urlRe = regexp.MustCompile(`https?://\S+`)

// mentionPrefer: who a shared name most likely means, best first: the sender
// of the quoted message, then the chat's other senders, newest first.
func (r *Runner) mentionPrefer(ctx context.Context, cli *whatsmeow.Client, chat types.JID, m Outgoing) []string {
	var out []string
	add := func(j types.JID) {
		if j.IsEmpty() {
			return
		}
		out = append(out, j.User)
		if cli.Store == nil || cli.Store.LIDs == nil {
			return
		}
		if j.Server == types.HiddenUserServer {
			if pn, err := cli.Store.LIDs.GetPNForLID(ctx, j); err == nil && !pn.IsEmpty() {
				out = append(out, pn.User)
			}
		} else if lid, err := cli.Store.LIDs.GetLIDForPN(ctx, j); err == nil && !lid.IsEmpty() {
			out = append(out, lid.User)
		}
	}
	if m.ReplyID != "" {
		add(r.senderOf(ctx, cli, chat, m.ReplySender, m.ReplyName))
	}
	recs := ReadMessages(chat.ToNonAD().String())
	for i := len(recs) - 1; i >= 0 && i >= len(recs)-50; i-- {
		if recs[i].FromMe || recs[i].Sender == "" {
			continue
		}
		if j, err := types.ParseJID(recs[i].Sender); err == nil {
			add(j)
		}
	}
	return out
}
