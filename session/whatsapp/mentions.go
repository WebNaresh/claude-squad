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
		seen := map[string]bool{}
		for _, j := range []types.JID{p.JID, p.PhoneNumber, p.LID} {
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
func mentionText(text string, members []member) (string, []string, []string) {
	type cand struct {
		label string
		who   int
	}
	var cands []cand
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
			// a label two members share (two "Rahul"s) is never guessed
			who := -1
			for _, d := range cands {
				if strings.EqualFold(d.label, c.label) {
					if who >= 0 && d.who != who {
						who = -2
						break
					}
					who = d.who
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
				names = append(names, members[who].names[0])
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
