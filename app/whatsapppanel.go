package app

import (
	"claude-squad/session/whatsapp"
	"claude-squad/ui"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
	qrcode "github.com/skip2/go-qrcode"
)

// Ctrl+Space B: cs's WhatsApp window. Not linked: a QR to scan (like
// WhatsApp Web). Linked: the reply drafts Claude wrote for project chats
// (Enter sends, e edits, d drops) and the chats linked to a project (a adds,
// x removes). The issue runner holds the connection and writes the drafts
// (session/whatsapp); this window reads its files.

type waTickMsg struct{}

func waTick() tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return waTickMsg{} })
}

// waPanel is the window's own state.
type waPanel struct {
	focusChats bool // Tab: drafts list or linked chats
	draft      int
	chat       int
	edit       *textarea.Model // e: editing the selected draft
	editID     string
	add        *waAdd // a: linking a chat
	note       string
}

// waAdd links a chat: type to find it, then pick the project.
type waAdd struct {
	input   textinput.Model
	matches []whatsapp.Chat
	sel     int
	chat    *whatsapp.Chat
	proj    int
}

// openWhatsApp shows the window and, when not linked, asks the runner for a QR.
func (m *home) openWhatsApp() tea.Cmd {
	if whatsapp.ReadStatus().State != "linked" {
		if err := whatsapp.RequestPairing(); err != nil {
			return m.handleError(err)
		}
		logEvent("whatsapp: QR window opened")
	}
	m.wa = &waPanel{}
	m.state = stateWhatsApp
	return waTick()
}

// readyDrafts is what the drafts list shows: ready to send first (newest
// first), then the ones Claude is still writing.
func readyDrafts() []whatsapp.Draft {
	var ready, writing []whatsapp.Draft
	for _, d := range whatsapp.ReadDrafts() {
		switch d.State {
		case "ready":
			ready = append(ready, d)
		case "writing":
			writing = append(writing, d)
		}
	}
	return append(ready, writing...)
}

func (m *home) closeWhatsApp() {
	if whatsapp.ReadStatus().State != "linked" {
		whatsapp.CancelPairing()
	}
	m.wa = nil
	m.state = stateDefault
}

func (m *home) handleWhatsAppKey(msg tea.KeyMsg) tea.Cmd {
	p := m.wa
	if p == nil {
		p = &waPanel{}
		m.wa = p
	}
	k := msg.String()
	if whatsapp.ReadStatus().State != "linked" {
		if k == "esc" || k == "enter" || k == "q" || k == "ctrl+q" {
			m.closeWhatsApp()
		}
		return nil
	}
	if p.edit != nil {
		return m.waEditKey(msg)
	}
	if p.add != nil {
		return m.waAddKey(msg)
	}
	drafts, links := readyDrafts(), whatsapp.ReadLinks()
	p.note = ""
	switch k {
	case "esc", "q", "ctrl+q":
		m.closeWhatsApp()
	case "tab":
		p.focusChats = !p.focusChats
	case "up", "k":
		if p.focusChats {
			p.chat = max(0, p.chat-1)
		} else {
			p.draft = max(0, p.draft-1)
		}
	case "down", "j":
		if p.focusChats {
			p.chat = min(max(0, len(links)-1), p.chat+1)
		} else {
			p.draft = min(max(0, len(drafts)-1), p.draft+1)
		}
	case "enter":
		if d, ok := waPick(drafts, p.draft); ok && !p.focusChats && d.State == "ready" {
			return m.waSend(d.ID, d.Reply)
		}
	case "e", "E":
		if d, ok := waPick(drafts, p.draft); ok && !p.focusChats && d.State == "ready" {
			ta := textarea.New()
			ta.SetValue(d.Reply)
			ta.SetWidth(60)
			ta.SetHeight(8)
			ta.ShowLineNumbers = false
			ta.Focus()
			p.edit, p.editID = &ta, d.ID
		}
	case "d", "D":
		if d, ok := waPick(drafts, p.draft); ok && !p.focusChats {
			_ = whatsapp.UpdateDraft(d.ID, func(x *whatsapp.Draft) { x.State = "dropped" })
			p.note = "Dropped. Nothing was sent."
		}
	case "a", "A":
		in := textinput.New()
		in.Placeholder = "type part of a group or contact name"
		in.Focus()
		p.add = &waAdd{input: in}
	case "x", "X":
		if p.focusChats && p.chat < len(links) {
			l := links[p.chat]
			l.Project = ""
			_ = whatsapp.SetLink(l)
			p.note = "Unlinked " + l.Name + ": its messages get no drafts."
		}
	case "u", "U":
		if err := whatsapp.RequestUnlink(); err != nil {
			return m.handleError(err)
		}
		m.closeWhatsApp()
		return m.handleError(fmt.Errorf("unlinking WhatsApp: Ctrl+Space B links it again"))
	}
	return nil
}

func waPick(d []whatsapp.Draft, i int) (whatsapp.Draft, bool) {
	if i < 0 || i >= len(d) {
		return whatsapp.Draft{}, false
	}
	return d[i], true
}

// waSend sends a draft in the background (the runner answers within seconds).
func (m *home) waSend(id, text string) tea.Cmd {
	m.wa.note = "Sending…"
	return func() tea.Msg {
		if err := whatsapp.SendDraft(id, text); err != nil {
			return waNoteMsg{"Not sent: " + err.Error()}
		}
		return waNoteMsg{"✓ Sent."}
	}
}

type waNoteMsg struct{ text string }

func (m *home) waEditKey(msg tea.KeyMsg) tea.Cmd {
	p := m.wa
	switch msg.String() {
	case "esc":
		p.edit = nil
		p.note = "Edit cancelled."
		return nil
	case "ctrl+s":
		text := strings.TrimSpace(p.edit.Value())
		id := p.editID
		p.edit = nil
		if text == "" {
			p.note = "Empty: nothing sent."
			return nil
		}
		return m.waSend(id, text)
	}
	ta, cmd := p.edit.Update(msg)
	p.edit = &ta
	return cmd
}

func (m *home) waAddKey(msg tea.KeyMsg) tea.Cmd {
	p, a := m.wa, m.wa.add
	projects := m.projectTabs.Projects()
	switch msg.String() {
	case "esc":
		p.add = nil
		return nil
	case "up":
		if a.chat == nil {
			a.sel = max(0, a.sel-1)
		} else {
			a.proj = max(0, a.proj-1)
		}
		return nil
	case "down":
		if a.chat == nil {
			a.sel = min(max(0, len(a.matches)-1), a.sel+1)
		} else {
			a.proj = min(max(0, len(projects)-1), a.proj+1)
		}
		return nil
	case "enter":
		if a.chat == nil {
			if a.sel < len(a.matches) {
				c := a.matches[a.sel]
				a.chat = &c
			}
			return nil
		}
		if a.proj < len(projects) {
			_ = whatsapp.SetLink(whatsapp.Link{JID: a.chat.JID, Name: a.chat.Name, Group: a.chat.Group, Project: projects[a.proj], Mode: "draft"})
			p.note = fmt.Sprintf("Linked %s to %s: questions there get a draft here.", a.chat.Name, filepath.Base(projects[a.proj]))
			p.focusChats = true
		}
		p.add = nil
		return nil
	}
	if a.chat != nil {
		return nil
	}
	in, cmd := a.input.Update(msg)
	a.input = in
	a.matches = whatsapp.FindChats(whatsapp.ReadChats(), a.input.Value())
	if a.input.Value() == "" {
		a.matches = nil
	}
	a.sel = min(a.sel, max(0, len(a.matches)-1))
	return cmd
}

var (
	waBox  = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("#25D366")).Padding(0, 1)
	waHead = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#25D366"))
	waDim  = lipgloss.NewStyle().Foreground(lipgloss.Color("#888888"))
	waSel  = lipgloss.NewStyle().Background(lipgloss.Color("#25D366")).Foreground(lipgloss.Color("#000000"))
	waQR   = lipgloss.NewStyle().Foreground(lipgloss.Color("#FFFFFF")).Background(lipgloss.Color("#000000"))
)

// renderQR draws a QR code with half blocks, two modules per character
// row: light modules in white on black, so a phone reads dark-on-light.
func renderQR(code string) string {
	q, err := qrcode.New(code, qrcode.Low)
	if err != nil {
		return ""
	}
	bm := q.Bitmap() // true = dark module; includes the quiet zone
	light := func(y, x int) bool { return y >= len(bm) || !bm[y][x] }
	var rows []string
	for y := 0; y < len(bm); y += 2 {
		var b strings.Builder
		for x := range bm[y] {
			top, bot := light(y, x), light(y+1, x)
			switch {
			case top && bot:
				b.WriteRune('█')
			case top:
				b.WriteRune('▀')
			case bot:
				b.WriteRune('▄')
			default:
				b.WriteRune(' ')
			}
		}
		rows = append(rows, waQR.Render(b.String()))
	}
	return strings.Join(rows, "\n")
}

const waWidth = 66

// waWrap wraps text to the window width, keeping its own line breaks.
func waWrap(s, indent string) []string {
	var out []string
	for _, para := range strings.Split(s, "\n") {
		line := ""
		for _, w := range strings.Fields(para) {
			if line != "" && runewidth.StringWidth(indent+line+" "+w) > waWidth {
				out = append(out, indent+line)
				line = w
			} else if line == "" {
				line = w
			} else {
				line += " " + w
			}
		}
		out = append(out, indent+line)
	}
	return out
}

func (m *home) renderWhatsApp() string {
	st := whatsapp.ReadStatus()
	rows := []string{waHead.Render("WhatsApp"), ""}
	switch st.State {
	case "linked":
		rows = append(rows, m.renderWhatsAppLinked(st)...)
	case "pairing":
		if time.Since(st.Updated) > 90*time.Second {
			rows = append(rows, "Getting a new QR code…")
			break
		}
		qr := renderQR(st.QR)
		if m.screenHeight > 0 && lipgloss.Height(qr)+10 > m.screenHeight {
			rows = append(rows, fmt.Sprintf("The QR code needs %d rows; this window has %d.", lipgloss.Height(qr)+10, m.screenHeight),
				"Make the terminal taller or zoom out (Cmd -), and it shows here.")
			break
		}
		rows = append(rows, qr, "",
			"On your phone: WhatsApp → Settings → Linked devices",
			"→ Link a device, then scan this code.")
	default:
		line := "Getting a QR code from WhatsApp…"
		if st.Error != "" && time.Since(st.Updated) < 5*time.Second {
			line = st.Error
		}
		rows = append(rows, line, "", waDim.Render("The background runner links it; this takes a few seconds."))
	}
	if st.State != "linked" {
		rows = append(rows, "", waDim.Render("Esc close"))
	}
	return waBox.Render(strings.Join(rows, "\n"))
}

func (m *home) renderWhatsAppLinked(st whatsapp.Status) []string {
	p := m.wa
	if p == nil {
		p = &waPanel{}
	}
	rows := []string{"✓ Linked as " + st.Phone, ""}
	if p.add != nil {
		return append(rows, m.renderWhatsAppAdd(p.add)...)
	}
	drafts, links := readyDrafts(), whatsapp.ReadLinks()
	head := func(s string, on bool) string {
		if on {
			return waHead.Render("▸ " + s)
		}
		return waDim.Render("  " + s)
	}
	rows = append(rows, head(fmt.Sprintf("Drafts (%d)", len(drafts)), !p.focusChats))
	if len(drafts) == 0 {
		rows = append(rows, waDim.Render("  None. A question in a linked chat gets a draft reply here."))
	}
	for i, d := range drafts {
		label := fmt.Sprintf("%s · %s · %s", d.Chat, d.From, ago(d.At))
		if d.State == "writing" {
			label += " · writing…"
		}
		label = runewidth.Truncate(label, waWidth-4, "…")
		if i == p.draft && !p.focusChats {
			rows = append(rows, waSel.Render("  "+label+" "))
			rows = append(rows, waWrap(d.Message, "    › ")...)
			if p.edit != nil && p.editID == d.ID {
				rows = append(rows, "", p.edit.View(), waDim.Render("  Ctrl+S send · Esc cancel"))
			} else if d.State == "ready" {
				rows = append(rows, "")
				rows = append(rows, waWrap(d.Reply, "    ")...)
			}
		} else {
			rows = append(rows, "  "+label)
		}
	}
	// A draft that failed (Claude error, Ollama down) says so instead of vanishing.
	for _, d := range whatsapp.ReadDrafts() {
		if d.State == "failed" && time.Since(d.At) < 24*time.Hour {
			rows = append(rows, waDim.Render(runewidth.Truncate(fmt.Sprintf("  ✗ %s · %s: no draft (%s)", d.Chat, ago(d.At), d.Note), waWidth, "…")))
		}
	}
	rows = append(rows, "", head(fmt.Sprintf("Linked chats (%d)", len(links)), p.focusChats))
	if len(links) == 0 {
		rows = append(rows, waDim.Render("  None yet: press a to link a group or contact to a project."),
			waDim.Render("  Other chats (friends, family) are never answered."))
	}
	for i, l := range links {
		line := runewidth.Truncate(fmt.Sprintf("%s → %s", l.Name, filepath.Base(l.Project)), waWidth-4, "…")
		if i == p.chat && p.focusChats {
			rows = append(rows, waSel.Render("  "+line+" "))
		} else {
			rows = append(rows, "  "+line)
		}
	}
	if p.note != "" {
		rows = append(rows, "", p.note)
	}
	keys := "Enter send · e edit · d drop · Tab chats · a link chat · u unlink · Esc"
	if p.focusChats {
		keys = "a link a chat · x unlink this chat · Tab drafts · Esc close"
	}
	return append(rows, "", waDim.Render(keys))
}

func (m *home) renderWhatsAppAdd(a *waAdd) []string {
	if a.chat == nil {
		rows := []string{waHead.Render("Link a chat to a project"), "", a.input.View(), ""}
		for i, c := range a.matches {
			if i == 8 {
				rows = append(rows, waDim.Render(fmt.Sprintf("  … %d more: type more of the name", len(a.matches)-8)))
				break
			}
			kind := "contact"
			if c.Group {
				kind = "group"
			}
			line := runewidth.Truncate(c.Name, waWidth-14, "…") + "  " + waDim.Render(kind)
			if i == a.sel {
				line = waSel.Render(runewidth.Truncate(c.Name, waWidth-14, "…")) + "  " + waDim.Render(kind)
			}
			rows = append(rows, "  "+line)
		}
		if len(whatsapp.ReadChats()) == 0 {
			rows = append(rows, waDim.Render("  Chats are still loading from your phone; try again in a minute."))
		}
		return append(rows, "", waDim.Render("↑↓ choose · Enter next · Esc cancel"))
	}
	rows := []string{waHead.Render("Which project is " + a.chat.Name + " about?"), ""}
	projects := m.projectTabs.Projects()
	names := ui.TabNames(projects)
	for i, n := range names {
		if i == a.proj {
			rows = append(rows, "  "+waSel.Render(" "+n+" "))
		} else {
			rows = append(rows, "   "+n)
		}
	}
	return append(rows, "", waDim.Render("Its questions get a draft written from this project's code."),
		waDim.Render("↑↓ choose · Enter link · Esc cancel"))
}
