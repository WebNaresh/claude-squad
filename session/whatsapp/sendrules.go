package whatsapp

import (
	"regexp"
	"strings"
)

// Customer rules for messages a Claude session sends with `cs whatsapp send`
// (user, 2026-12-16: "yes, block them"). Auto-replies and the campaign
// already follow them; a session once sent Anis "share your Zoho login".
// Only chats linked to a project as a customer are checked: teammates, the
// team group and personal chats are left alone.

// credAskRe: asks for their login, password, OTP or remote access, which
// means doing the work for them (we guide, they do it).
var credAskRe = regexp.MustCompile(`(?i)(\b(share|send|give|provide|bhej\w*|de do|dijiye|pathva\w*)\b.{0,15}\b(your|apna|apni|apne|aapka|aapki|aapke|tumcha|tumchi|tumhara|tumhari)\b.{0,25}\b(login|password|passcode|otp|credentials?|user ?id|pin)\b|` +
	`\b(login|password|passcode|otp|credentials?)\b( details?| id)?( ka| ki| ke)?\s{1,3}(bhej(o|iye|do| do| dijiye| dena)|share (karo|kijiye|kar do|kar dijiye|kara)|send (me|us|karo|kijiye|kar do)|bata(o|iye| dijiye| do)|de do|dijiye|pathva\w*)\b|` +
	`\b(anydesk|teamviewer|ultraviewer|remote access)\b)`)

// SendBlocked: why `cs whatsapp send` refuses text for the chat jid ("" = ok).
func SendBlocked(jid, text string) string {
	var link *Link
	for _, l := range ReadLinks() {
		if l.JID == jid {
			l := l
			link = &l
		}
	}
	if link == nil || link.Team || link.Mate || link.Project == "" {
		return ""
	}
	// A client group may book a demo or meeting (drafts.go groupCallRule,
	// user 2026-12-15): only one-to-one customer chats are refused calls.
	if !link.Group && !strings.HasSuffix(jid, "@g.us") && callPromise(text) {
		return "it offers a call or meeting. Guide them here instead: ask for the problem as text, a screenshot or a voice note, and send the steps. If a call is truly the last option, book it for the developer with `cs whatsapp calendar task` and tell the customer you'll check and update them, with no call promised"
	}
	if credAskRe.MatchString(text) {
		return "it asks for their login, password, OTP or remote access. We guide, we never do the work for them: send the steps they follow themselves"
	}
	if w := neverSaid(text, link.Project); w != "" {
		return "it " + w
	}
	return ""
}
