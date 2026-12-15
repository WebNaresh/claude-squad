package app

// The WhatsApp window's linked chats (user, 2026-12-14: "what is this, where
// is the UI/UX"): 80 chats were one flat "name → project · mode · kind" list
// that pushed the drafts off the screen. Now, while the drafts list has the
// focus, linked chats are one line per project (how many, of which kind);
// Tab opens them as a list grouped by project, client groups and team groups
// first, in aligned columns, scrolled to fit the window, and / searches.

import (
	"claude-squad/session/whatsapp"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/mattn/go-runewidth"
)

// waName: a chat's name; an unsaved number shows as "+91 74794 93985", not
// as its WhatsApp id.
func waName(l whatsapp.Link) string {
	n := l.Name
	if i := strings.Index(n, "@"); i > 0 && !strings.Contains(n, " ") {
		d := n[:i]
		if len(d) == 12 && strings.HasPrefix(d, "91") {
			return "+91 " + d[2:7] + " " + d[7:]
		}
		return "+" + d
	}
	return n
}

// waKind is how a linked chat is answered, in plain words.
func waKind(l whatsapp.Link) string {
	switch {
	case l.Group && l.Team:
		return "team group"
	case l.Group && !l.Auto:
		return "client group"
	case l.Group:
		return "group"
	case l.Mate:
		return "teammate"
	}
	return "contact"
}

func waKindRank(l whatsapp.Link) int {
	return map[string]int{"client group": 0, "contact": 1, "group": 2, "teammate": 3, "team group": 4}[waKind(l)]
}

// waLinks: the linked chats in the order the window shows them (by project,
// then client groups, contacts, other groups, team groups, then name),
// only those matching the search.
func waLinks(filter string) []whatsapp.Link {
	f := strings.ToLower(strings.TrimSpace(filter))
	var out []whatsapp.Link
	for _, l := range whatsapp.ReadLinks() {
		if f == "" || strings.Contains(strings.ToLower(l.Name+" "+waName(l)+" "+filepath.Base(l.Project)+" "+waKind(l)), f) {
			out = append(out, l)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if pa, pb := filepath.Base(a.Project), filepath.Base(b.Project); pa != pb {
			return pa < pb
		}
		if ra, rb := waKindRank(a), waKindRank(b); ra != rb {
			return ra < rb
		}
		return strings.ToLower(waName(a)) < strings.ToLower(waName(b))
	})
	return out
}

// waLinkSummary: one line per project, e.g.
// "practice-stack   30 chats · 15 client groups · 2 team groups".
func waLinkSummary(links []whatsapp.Link) []string {
	type count struct {
		n     int
		kinds map[string]int
	}
	by := map[string]*count{}
	var projects []string
	for _, l := range links {
		p := filepath.Base(l.Project)
		if by[p] == nil {
			by[p] = &count{kinds: map[string]int{}}
			projects = append(projects, p)
		}
		by[p].n++
		by[p].kinds[waKind(l)]++
	}
	sort.Strings(projects)
	var rows []string
	for _, p := range projects {
		c := by[p]
		var parts []string
		for _, k := range []string{"client group", "contact", "group", "teammate", "team group"} {
			if n := c.kinds[k]; n > 0 {
				name := k + "s"
				if n == 1 {
					name = k
				}
				parts = append(parts, fmt.Sprintf("%d %s", n, name))
			}
		}
		rows = append(rows, "  "+runewidth.FillRight(runewidth.Truncate(p, 16, "…"), 16)+" "+
			waDim.Render(runewidth.Truncate(strings.Join(parts, " · "), waWidth-19, "…")))
	}
	return rows
}

// renderWALinks draws the linked chats section.
func (m *home) renderWALinks(p *waPanel, head func(string, bool) string) []string {
	all := whatsapp.ReadLinks()
	links := waLinks(p.filter)
	title := fmt.Sprintf("Linked chats (%d)", len(all))
	if p.filter != "" || p.filtering {
		title = fmt.Sprintf("Linked chats · search %q · %d of %d", p.filter, len(links), len(all))
	}
	rows := []string{head(title, p.focusChats)}
	if len(all) == 0 {
		return append(rows, waDim.Render("  None yet: press a to link a group or contact to a project."),
			waDim.Render("  Other chats (friends, family) are never answered."))
	}
	if !p.focusChats {
		rows = append(rows, waLinkSummary(all)...)
		return append(rows, waDim.Render("  Tab to see, search or change them"))
	}
	if p.filtering {
		rows = append(rows, "  / "+p.filter+"█")
	}
	if len(links) == 0 {
		return append(rows, waDim.Render("  No linked chat matches. Esc clears the search."))
	}
	// Fit the window: the rest of the panel takes about 14 rows.
	room := m.screenHeight - 16
	if room < 8 {
		room = 8
	}
	sel := min(p.chat, len(links)-1)
	first := 0
	if sel >= room-2 {
		first = sel - (room - 3)
	}
	nameW := waWidth - 4 - 8 - 14 // name · mode · kind
	lastProject := ""
	shown, last := 0, first-1
	if first > 0 {
		rows = append(rows, waDim.Render(fmt.Sprintf("  ↑ %d more", first)))
	}
	for i := first; i < len(links) && shown < room; i++ {
		l := links[i]
		if proj := filepath.Base(l.Project); proj != lastProject {
			lastProject = proj
			n := 0
			for _, x := range links {
				if filepath.Base(x.Project) == proj {
					n++
				}
			}
			rows = append(rows, waHead.Render(fmt.Sprintf("  %s (%d)", proj, n)))
			shown++
		}
		mode := map[string]string{"auto": "auto", "draft": "drafts", "off": "off"}[l.Mode]
		name := runewidth.FillRight(runewidth.Truncate(waName(l), nameW, "…"), nameW)
		cols := "  " + runewidth.FillRight(mode, 6) + "  " + waKind(l)
		if i == sel {
			rows = append(rows, "  "+waSel.Render(" "+name+cols+" "))
		} else {
			rows = append(rows, "   "+name+waDim.Render(cols))
		}
		shown++
		last = i
	}
	if rest := len(links) - 1 - last; rest > 0 {
		rows = append(rows, waDim.Render(fmt.Sprintf("  ↓ %d more", rest)))
	}
	return rows
}
