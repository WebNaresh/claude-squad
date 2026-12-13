package whatsapp

// names.go keeps a sender name for every WhatsApp user id cs has seen, both
// the phone number and the private "lid" id WhatsApp uses in groups, so
// `cs whatsapp read` shows "Siddhi Bhosale" instead of "+135540645081092".

import (
	"context"
	"path/filepath"
	"regexp"
	"strings"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
)

func namesFile() string { return filepath.Join(Dir(), "names.json") }

// ReadNames maps a user id (digits only) to a display name.
func ReadNames() map[string]string {
	m := map[string]string{}
	_ = readJSON(namesFile(), &m)
	return m
}

// addNames merges new names in; a saved contact name wins over a push name.
func addNames(add map[string]string, override bool) {
	if len(add) == 0 {
		return
	}
	msgMu.Lock()
	defer msgMu.Unlock()
	m := ReadNames()
	changed := false
	for id, name := range add {
		name = strings.TrimSpace(name)
		if id == "" || name == "" {
			continue
		}
		if old, ok := m[id]; ok && (old == name || !override) {
			continue
		}
		m[id] = name
		changed = true
	}
	if changed {
		_ = writeJSON(namesFile(), m)
	}
}

// saveContactNames stores each contact's name under its phone number and
// its lid, so group messages (sent by lid) show the contact's name.
func saveContactNames(ctx context.Context, cli *whatsmeow.Client, contacts map[types.JID]types.ContactInfo) {
	names := map[string]string{}
	var pns []types.JID
	byPN := map[string]string{}
	for jid, c := range contacts {
		name := contactName(c)
		if name == "" {
			continue
		}
		names[jid.User] = name
		if jid.Server == types.DefaultUserServer {
			pns = append(pns, jid)
			byPN[jid.User] = name
		}
	}
	if cli != nil && cli.Store != nil && cli.Store.LIDs != nil && len(pns) > 0 {
		if lids, err := cli.Store.LIDs.GetManyLIDsForPNs(ctx, pns); err == nil {
			for pn, lid := range lids {
				if n := byPN[pn.User]; n != "" && !lid.IsEmpty() {
					names[lid.User] = n
				}
			}
		}
	}
	addNames(names, true)
}

func contactName(c types.ContactInfo) string {
	for _, n := range []string{c.FullName, c.FirstName, c.BusinessName, c.PushName} {
		if strings.TrimSpace(n) != "" {
			return n
		}
	}
	return ""
}

// DisplayFrom turns a stored sender ("+<id>") into a name when cs knows one.
func DisplayFrom(from string, names map[string]string) string {
	if !strings.HasPrefix(from, "+") {
		return from
	}
	if n := names[strings.TrimPrefix(from, "+")]; n != "" {
		return n
	}
	return from
}

var mentionRe = regexp.MustCompile(`@(\d{6,})`)

// DisplayMentions shows "@<id>" in a message (how WhatsApp stores a
// mention) as "@Name" when the id is known.
func DisplayMentions(text string, names map[string]string) string {
	return mentionRe.ReplaceAllStringFunc(text, func(m string) string {
		if n := names[m[1:]]; n != "" {
			return "@" + n
		}
		return m
	})
}
