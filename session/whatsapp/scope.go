package whatsapp

// Which projects' customers cs may message on its own (user, 2026-12-26:
// "auto reply should only reply to the Abhyasika owner only … not any
// person like Prajakta"). Everyone else gets drafts, never a message, a 👍,
// blue ticks or a campaign follow-up.

import (
	"path/filepath"
	"strings"
	"time"

	"go.mau.fi/whatsmeow/types"
)

// AutoScope lists the project folder names on auto; empty = every project.
func AutoScope() []string { return readAuto().Only }

// SetAutoScope limits auto-reply and the campaign to these projects ("all"
// lifts the limit).
func SetAutoScope(names []string) error {
	var only []string
	if !(len(names) == 1 && strings.EqualFold(names[0], "all")) {
		for _, n := range names {
			p, err := teachProject(n)
			if err != nil {
				return err
			}
			only = append(only, filepath.Base(p))
		}
	}
	return changeAuto(func(s *autoState) { s.Only = only })
}

// ScopeLabel is how the window and CLI name the scope.
func ScopeLabel() string {
	if o := AutoScope(); len(o) > 0 {
		return strings.Join(o, ", ") + " customers"
	}
	return "every project"
}

// inScope: cs may message this chat on its own. With a limit set, your own
// team (their chats and groups) is out too: it is for customers.
func inScope(key, project string) bool {
	only := AutoScope()
	if len(only) == 0 {
		return true
	}
	if teamUsers(nil)[strings.Split(key, "@")[0]] {
		return false
	}
	for _, l := range ReadLinks() {
		if l.JID == key && l.Team {
			return false
		}
	}
	for _, o := range only {
		if strings.EqualFold(o, filepath.Base(project)) {
			return true
		}
	}
	return false
}

// playbookHelp is the project's `help:` phrases: what a customer's own app
// writes for them ("I need help with My Abhyasika"). Answered like an enquiry,
// but never a campaign lead: they already use the product.
func playbookHelp(project string) []string {
	var out []string
	for _, p := range playbookList(project, "help") {
		if len(p) >= 8 {
			out = append(out, p)
		}
	}
	return out
}

// enquiryLink links a number nobody saved when its message has one of a
// project's playbook "enquiry:" or "help:" phrases, so it is answered (user, 2026-12-26:
// "if someone asks about Abhyasika, then we will directly reply"). Before,
// only linked chats and saved names were.
func (r *Runner) enquiryLink(info types.MessageInfo, key, text string) (Link, bool) {
	if info.IsGroup || r.Projects == nil || AutoMode() == "off" || neverLink(key) || neverLink(info.Chat.String()) {
		return Link{}, false
	}
	for _, l := range ReadLinks() {
		if l.JID == key || l.JID == info.Chat.String() {
			return Link{}, false // you switched this chat off
		}
	}
	project := ""
	for _, p := range r.Projects() {
		phrases := append(playbookEnquiry(p), playbookHelp(p)...)
		if enquiryAt([]Record{{Text: text, At: time.Now()}}, phrases).IsZero() {
			continue
		}
		if project != "" {
			return Link{}, false // two projects: not a guess to make
		}
		project = p
	}
	if project == "" || !inScope(key, project) {
		return Link{}, false
	}
	name := savedName(key, info.Chat.ToNonAD().String())
	if name == "" {
		name = info.PushName
	}
	if name == "" {
		name = "+" + strings.Split(key, "@")[0]
	}
	l := Link{JID: key, Name: name, Project: project, Mode: "auto", Auto: true}
	if SetLink(l) != nil {
		return Link{}, false
	}
	ensureContactNotes(key, name, project)
	feed("   %s asked about %s: linked, cs answers", name, filepath.Base(project))
	return l, true
}
