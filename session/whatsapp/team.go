package whatsapp

// Client groups are answered without a tag (user, 2026-12-14: "see why it
// doesn't reply to this group ... sometimes our teammate might be busy, we
// have to reply"). A client (Kaushal Vora) asked two questions in "Joshi
// Shukla and Associates X PracticeStack"; Prajakta only said "Yes Sir", and
// cs stayed quiet because nobody tagged the developer.
//
// Now, in a group linked to a project by hand (not one cs linked itself on a
// tag, and not a team group), a message from someone outside the team is
// answered too, after groupGrace: a teammate gets the first chance, and
// Sonnet sees their messages (marked "team") and answers NONE when one of
// them already answered. Who is on the team: the members of the groups
// linked with Team (the developer's own team groups), read from WhatsApp
// and kept 10 minutes; senders stored in those groups' messages as fallback.

import (
	"context"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
)

// groupGrace: how long a client's group message waits for a teammate.
var groupGrace = 2 * time.Minute

var teamCache struct {
	sync.Mutex
	users map[string]bool
	proj  map[string]string // member → the project of their (first) team group
	at    time.Time
}

// teamUsers: the user part (phone or LID number) of every team member.
func teamUsers(cli *whatsmeow.Client) map[string]bool {
	teamCache.Lock()
	defer teamCache.Unlock()
	if teamCache.users != nil && (cli == nil || time.Since(teamCache.at) < 10*time.Minute) {
		return teamCache.users
	}
	users, proj := map[string]bool{}, map[string]string{}
	add := func(u, project string) {
		users[u] = true
		if _, ok := proj[u]; !ok && project != "" {
			proj[u] = project
		}
	}
	for _, l := range ReadLinks() {
		if !l.Team {
			continue
		}
		for _, m := range ReadMessages(l.JID) { // fallback, and works offline
			if !m.FromMe && m.Sender != "" {
				add(strings.Split(m.Sender, "@")[0], l.Project)
			}
		}
		if cli == nil {
			continue
		}
		g, err := types.ParseJID(l.JID)
		if err != nil {
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		info, err := cli.GetGroupInfo(ctx, g)
		cancel()
		if err != nil || info == nil {
			continue
		}
		for _, p := range info.Participants {
			for _, j := range []types.JID{p.JID, p.PhoneNumber, p.LID} {
				if j.User != "" {
					add(j.User, l.Project)
				}
			}
		}
	}
	teamCache.users, teamCache.proj, teamCache.at = users, proj, time.Now()
	if cli == nil {
		teamCache.at = time.Time{} // stored senders only: read the members at the next chance
	}
	return users
}

// isTeammate: the sender is on the developer's team.
func isTeammate(cli *whatsmeow.Client, ids ...types.JID) bool {
	users := teamUsers(cli)
	for _, j := range ids {
		if j.User != "" && users[j.User] {
			return true
		}
	}
	return false
}

// teamSender: for chat history lines, whether a stored sender is a teammate.
func teamSender(sender string) bool {
	if sender == "" {
		return false
	}
	return teamUsers(nil)[strings.Split(sender, "@")[0]]
}

// clientGroup: a group the developer linked to a project by hand, that is
// not one of the team's own groups. Its clients are answered without a tag.
func clientGroup(key string) (Link, bool) {
	for _, l := range ReadLinks() {
		if l.JID == key {
			return l, !l.Team && !l.Auto && l.Mode != "off" && l.Mode != ""
		}
	}
	return Link{}, false
}

// teammateProject: the project of the team group a teammate is in ("" if
// they are not on the team).
func teammateProject(cli *whatsmeow.Client, ids ...types.JID) string {
	teamUsers(cli)
	teamCache.Lock()
	defer teamCache.Unlock()
	for _, j := range ids {
		if p := teamCache.proj[j.User]; j.User != "" && p != "" {
			return p
		}
	}
	return ""
}

// teammateLink links a teammate's one-to-one chat on their first message,
// to their team group's project, on auto (user, 2026-12-15: Siddhi asked "is
// this good enough to post on linkedin" and got nothing: teammates' own
// chats were never linked). A chat you unlinked yourself stays unlinked.
func (r *Runner) teammateLink(cli *whatsmeow.Client, info types.MessageInfo, key string) (Link, bool) {
	if info.IsGroup {
		return Link{}, false
	}
	for _, n := range readAuto().Never {
		if n == key || n == info.Chat.String() {
			return Link{}, false
		}
	}
	p := teammateProject(cli, info.Sender, info.SenderAlt, info.Chat)
	if p == "" {
		return Link{}, false
	}
	name := chatName(key, nil)
	if name == "" || name == key {
		name = info.PushName
	}
	l := Link{JID: key, Name: name, Project: p, Mode: "auto", Auto: true, Mate: true}
	if err := SetLink(l); err != nil {
		return Link{}, false
	}
	feed("   %s → linked to %s (a teammate)", name, filepath.Base(p))
	return l, true
}
