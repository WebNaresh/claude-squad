package main

import (
	"claude-squad/config"
	"claude-squad/session"
	"claude-squad/session/whatsapp"
	"context"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"
)

// whatsappCmd sends WhatsApp messages from the phone cs is linked to
// (Ctrl+Space B in cs shows the QR). Claude sessions use it instead of
// typing into WhatsApp Web in Chrome (~/.claude/docs/whatsapp-message.md).
var whatsappCmd = &cobra.Command{
	Use:   "whatsapp",
	Short: "Send WhatsApp messages from the linked phone (status|chats|read|send|transcribe|watching|unwatch|unlink)",
	Long: "status: is cs linked to WhatsApp (link: Ctrl+Space then B in cs).\n" +
		"chats [name|number]: contacts and groups whose name or number contains it.\n" +
		"read <name|number> [-n 20]: the chat's last messages (kept on this Mac since linking).\n" +
		"send --to <name|number> --text <message> [--then <next message>]...: send one message, or up to 5 in a row with one command: all are checked first, a typing pause (3-12 s) goes between them, and the rest stops when they write meanwhile. More than 8 in 10 minutes with no answer is refused. A name must match one chat. --reply-to latest|<id> quotes that message (WhatsApp's Reply). In a group, \"@Siddhi\" or \"@Siddhi Bhosale\" becomes a real mention when one member matches. Replies come back to the Claude tile that sent (8 s after they stop typing); a send is refused when a newer message arrived since you last read the chat.\n" +
		"transcribe <audio file>: a voice note saved from WhatsApp as text (whisper on this Mac; a Hindi note goes to Sarvam when a key is set, see status). Voice notes that arrive while linked are transcribed by themselves and shown by read.\n" +
		"react --to <chat> [--emoji 👍] [--id <id>]: react to their latest message instead of replying (👍 🙏 🎉 👏 ✅ only, never ❤️).\n" +
		"watch <name|number>: this Claude tile follows that chat without sending first (a group: every member's messages).\n" +
		"edit --to <chat> [--id] --text <new>: change your message (latest by default; WhatsApp allows ~15 min).\n" +
		"delete --to <chat> [--id] --confirm: delete your message for everyone.\n" +
		"send-file --to <chat> --file <path> [--text caption]: send a photo (jpg/png/webp) or any file as a document.\n" +
		"allow --to <chat> [--hours 12] [--issue <follow-up#>] / allow --off: this tile may message that chat without asking each time (only when the user asked for it in this tile; max 12 h; delete still asks). allowed: list.\n" +
		"when-live --to <chat> --after <owner/repo#PR> --text <message> [--reply-to <id>] [--auto]: keep \"I'll message you once it is live\" without a GitHub issue: once that PR is merged and deployed to production, cs sends it (--auto, 10:00-22:00) or puts it in the WhatsApp window as a draft. No flags: list. --now: check now. --id <id> --text <new>: change the text. --off --id <id>: cancel. --again --id <id>: book a cancelled or never-sent one again.\n" +
		"history [name|number] [-n 20]: what cs sent there, and from which Claude session (tile, session id, project).\n" +
		"watching: chats whose replies go to a Claude tile. unwatch <name|number>: stop that (no name, inside a tile: all of its chats).\n" +
		"calendar [connect|disconnect|status|task <name> <number> <what>]: where call tasks go. Replies never promise a call; only when a customer is still stuck after the guide (last option) cs books a 30-min \"Call <name>\" at your next free slot and tells the customer no time. connect = your Google Calendar (cs adds it there); always also a message to your own WhatsApp with an add-to-calendar link.\n" +
		"facts [add|drop <n>]: what a code check learned (after a \"check karke batata hun\" reply), waiting for your OK before it goes into the project's playbook.\n" +
		"pause [chat] / resume [chat]: stop every automatic message at once (auto-replies, campaign and Sonnet drafts, so no Claude usage), or with a chat name only that chat (drafts only for it). resume puts back what was on.\n" +
		"campaign [on|signups|off|now|welcome <number> <name> [library]|preview [n] [number]|import <file.csv> [project]|stop|resume <number>|list]: marketing follow-up that SENDS on its own once on (default off; signups = only new sign-ups get a personal welcome the moment the playbook `signup-alert:` alert arrives, then follow-ups): people who sent the playbook's `enquiry:` text, plus imported numbers (CSV phone,name,status,note; status paid or skip: <why> = never message), get up to 4 messages days apart, 10:00-19:30 IST, 10 new people and 20 messages a day; stops when they reply (auto-reply takes over), say stop, or are imported as paid. preview writes the next messages without sending. learn = the weekly pitch review now: sales points with positive answers go first in the playbook, points tried 6+ times with none are deleted.\n" +
		"leads [on|off|now]: lead follow-up: a chat about a project that went quiet 3+ days gets a nudge as a draft (never sent on its own); now = look today instead of at the next hourly check. No argument: the switch and the last week's follow-ups.\n" +
		"link <chat> <project> [auto|draft|off]: tie a chat to a project so cs answers it (auto = simple answers go out; draft = always ask); project \"-\" unlinks.\n" +
		"live [-n 30]: the live feed of auto-reply: messages in, typing, Sonnet's decision, what was sent and by which session. Keep it open in a terminal tile.\n" +
		"autoreply [off|dry|on|only <project>]: customer auto-reply (docs/whatsapp-support.md in each project). No argument: the switch, linked chats and what cs did in the last 24 h.\n" +
		"review [on|off|preview [project]|now|live <project>]: every Monday from 10:00 cs reads the replies its AI wrote and what happened to them, and files one GitHub issue per project (names and numbers left out) when something went wrong; a session then fixes the playbook through a PR. Replies keep the old playbook until that issue closes; live = use the edited file now. preview prints the issue without filing it; now = don't wait for Monday.\n" +
		"unlink: log cs out of WhatsApp (Ctrl+Space B links it again).",
	Args: cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		if cmd.Flags().Changed("then") && args[0] != "send" {
			return fmt.Errorf("--then works only with send; nothing was done (its text would be lost)")
		}
		switch args[0] {
		case "status":
			st := whatsapp.ReadStatus()
			line := st.State
			if st.Phone != "" {
				line += " as " + st.Phone
			}
			if st.Error != "" {
				line += " · " + st.Error
			}
			fmt.Println(line)
			fmt.Println(whatsapp.VoiceSetup())
			fmt.Println("campaign: " + whatsapp.CampaignSummary() + "  (cs whatsapp campaign)")
			if n := len(whatsapp.PendingFacts()); n > 0 {
				fmt.Printf("facts waiting for your OK: %d  (cs whatsapp facts)\n", n)
			}
			fmt.Println("calendar: " + calendarSummary() + "  (cs whatsapp calendar)")
			if st.State != "linked" {
				fmt.Println("link it: press Ctrl+Space then B in cs and scan the QR with WhatsApp → Linked devices")
			}
		case "link":
			if len(args) < 3 {
				return fmt.Errorf("usage: cs whatsapp link <name|number> <project folder> [auto|draft|off] [team]  (project \"-\" unlinks; team = your own team's group)")
			}
			jid, name, err := whatsapp.ResolveChat(args[1])
			if err != nil {
				return err
			}
			project, mode := args[2], "draft"
			if len(args) > 3 {
				mode = args[3]
			}
			if mode != "auto" && mode != "draft" && mode != "off" {
				return fmt.Errorf("mode is auto, draft or off, not %q", mode)
			}
			if project == "-" {
				if err := whatsapp.SetLink(whatsapp.Link{JID: jid}); err != nil {
					return err
				}
				fmt.Printf("%s unlinked: cs no longer answers it\n", name)
				return nil
			}
			if abs, err := filepath.Abs(project); err == nil {
				project = abs
			}
			if st, err := os.Stat(project); err != nil || !st.IsDir() {
				return fmt.Errorf("no project folder at %s", project)
			}
			group := strings.HasSuffix(jid, "@g.us")
			team := len(args) > 4 && args[4] == "team"
			if team && !group {
				return fmt.Errorf("team is for a group of your own team")
			}
			if err := whatsapp.SetLink(whatsapp.Link{JID: jid, Name: name, Group: group, Project: project, Mode: mode, Team: team}); err != nil {
				return err
			}
			fmt.Printf("%s → %s (%s). Notes for how to reply to them: %s\n", name, filepath.Base(project), mode, whatsapp.ContactNotesPath(jid))
			if whatsapp.AutoMode() == "off" && mode == "auto" {
				fmt.Println("auto-reply is off, so this chat gets drafts until: cs whatsapp autoreply on")
			}
			if team {
				fmt.Println("your team's group: its members count as teammates; cs answers only messages that tag you or reply to you")
			} else if group {
				fmt.Println("a client group: cs answers what tags you at once, and a client's other questions if no teammate answered them in 2 minutes")
			}
			if mode != "off" {
				if err := whatsapp.RequestAnswer(jid); err == nil {
					fmt.Println("if their last message (under 1 h old) is still unanswered, cs answers it now; watch: cs whatsapp live")
				}
			}
		case "live":
			n, _ := cmd.Flags().GetInt("n")
			fmt.Println("WhatsApp live · ← in  → out  … typing")
			fmt.Printf("auto-reply %s · follow-ups %s · campaign %s\n", whatsapp.AutoMode(), map[bool]string{true: "on", false: "off"}[whatsapp.LeadsOn()], whatsapp.CampaignMode())
			if !whatsapp.Paused().IsZero() {
				fmt.Println("⏸ PAUSED since " + whatsapp.Paused().Local().Format("15:04") + ": no auto-replies, no campaign messages (booked when-live messages still go)")
			}
			fmt.Println("keys (click this pane first): p = pause every automatic message · r = resume")
			lines := whatsapp.FeedTail(n)
			for _, l := range lines {
				fmt.Println(l)
			}
			if len(lines) == 0 {
				fmt.Println("nothing yet: waiting for the next message")
			}
			stop := make(chan struct{})
			sig := make(chan os.Signal, 1)
			signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
			go func() { <-sig; close(stop) }()
			if restore := liveKeys(); restore != nil {
				defer restore()
			}
			whatsapp.FollowFeed(os.Stdout, stop)
		case "read":
			q := strings.Join(args[1:], " ")
			if q == "" {
				return fmt.Errorf("usage: cs whatsapp read <name|number> [-n 20]")
			}
			n, _ := cmd.Flags().GetInt("n")
			jid, name, err := whatsapp.ResolveChat(q)
			if err != nil {
				return err
			}
			recs := whatsapp.ReadMessages(jid)
			if len(recs) == 0 {
				return fmt.Errorf("no messages stored for %s yet: cs keeps messages that arrive after linking (and the history WhatsApp sends when you link)", name)
			}
			if len(recs) > n {
				recs = recs[len(recs)-n:]
			}
			whatsapp.MarkSeen(whatsapp.CurrentTile(), jid)
			fmt.Printf("%s (last %d)\n", name, len(recs))
			names := whatsapp.ReadNames()
			for _, r := range recs {
				if ids, _ := cmd.Flags().GetBool("ids"); ids {
					fmt.Printf("[%s] ", r.ID)
				}
				text := r.Text
				if raw, _ := cmd.Flags().GetBool("raw"); raw && r.RawText != "" {
					text = r.RawText + "  (raw whisper)"
					if r.Audio != "" {
						text += "  audio: " + r.Audio
					}
				}
				fmt.Printf("%s  %s: %s\n", r.At.Local().Format("02 Jan 15:04"), whatsapp.DisplayFrom(r.From, names), strings.ReplaceAll(whatsapp.DisplayMentions(text, names), "\n", "\n      "))
			}
			if whatsapp.IsTyping(jid) {
				fmt.Printf("… %s is typing right now: more is coming, wait a little before you answer\n", name)
			}
		case "transcribe":
			if len(args) != 2 {
				return fmt.Errorf("usage: cs whatsapp transcribe <audio file>")
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()
			text, raw, err := whatsapp.TranscribeBoth(ctx, args[1])
			if err != nil {
				return err
			}
			if r, _ := cmd.Flags().GetBool("raw"); r {
				fmt.Println(raw)
			} else {
				fmt.Println(text)
			}
		case "watching":
			w := whatsapp.ReadWatches()
			if len(w) == 0 {
				fmt.Println("no chat sends its replies to a Claude tile right now")
			}
			for _, x := range w {
				fmt.Printf("%s → tile %s (since %s)\n", x.Name, x.Tile, x.Sent.Local().Format("02 Jan 15:04"))
			}
		case "react":
			to, _ := cmd.Flags().GetString("to")
			emoji, _ := cmd.Flags().GetString("emoji")
			id, _ := cmd.Flags().GetString("id")
			if to == "" {
				return fmt.Errorf("usage: cs whatsapp react --to <chat> [--emoji 👍] [--id <message id>] (default: their latest message)")
			}
			jid, name, err := whatsapp.ResolveChat(to)
			if err != nil {
				return err
			}
			var target *whatsapp.Record
			recs := whatsapp.ReadMessages(jid)
			for i := len(recs) - 1; i >= 0; i-- {
				r := recs[i]
				if (id != "" && r.ID == id) || (id == "" && !r.FromMe) {
					target = &r
					break
				}
			}
			if target == nil {
				return fmt.Errorf("no such message stored in %s", name)
			}
			res, err := whatsapp.QueueReaction(jid, target.ID, target.Sender, target.From, emoji, 30*time.Second)
			if err != nil {
				return err
			}
			if !res.OK {
				return fmt.Errorf("not sent: %s", res.Error)
			}
			if emoji == "none" {
				emoji = "removed the reaction"
			}
			fmt.Printf("reacted %s to %s's %s message in %s: %q\n", emoji, whatsapp.DisplayFrom(target.From, whatsapp.ReadNames()), target.At.Local().Format("15:04"), name, target.Text)
		case "edit", "delete":
			// Your own message: --id, or your latest one in that chat.
			to, _ := cmd.Flags().GetString("to")
			id, _ := cmd.Flags().GetString("id")
			if to == "" {
				return fmt.Errorf("usage: cs whatsapp %s --to <chat> [--id <message id>] %s", args[0], map[bool]string{true: "--text <new text>", false: "--confirm"}[args[0] == "edit"])
			}
			jid, name, err := whatsapp.ResolveChat(to)
			if err != nil {
				return err
			}
			var target *whatsapp.Record
			recs := whatsapp.ReadMessages(jid)
			for i := len(recs) - 1; i >= 0; i-- {
				if recs[i].FromMe && (id == "" || recs[i].ID == id) {
					target = &recs[i]
					break
				}
			}
			if target == nil {
				return fmt.Errorf("no message of yours stored in %s (cs whatsapp read %q --ids lists them)", name, to)
			}
			var res whatsapp.Result
			if args[0] == "edit" {
				text, _ := cmd.Flags().GetString("text")
				if time.Since(target.At) > 15*time.Minute {
					return fmt.Errorf("that message is from %s: WhatsApp only edits messages for about 15 minutes. Send a correction instead", target.At.Local().Format("15:04"))
				}
				if whatsapp.InlineList(text) {
					return fmt.Errorf("not edited: several points in one paragraph; put each on its own numbered line")
				}
				if whatsapp.TooLong(text) {
					return fmt.Errorf("not edited: %d characters is more than a person types (max %d)", len([]rune(text)), whatsapp.MaxHumanLen)
				}
				res, err = whatsapp.QueueEdit(jid, target.ID, text, 30*time.Second)
			} else {
				if ok, _ := cmd.Flags().GetBool("confirm"); !ok {
					return fmt.Errorf("deleting for everyone can't be undone: add --confirm after the user said yes (message %s: %q)", target.At.Local().Format("15:04"), target.Text)
				}
				res, err = whatsapp.QueueDelete(jid, target.ID, 30*time.Second)
			}
			if err != nil {
				return err
			}
			if !res.OK {
				return fmt.Errorf("not done: %s", res.Error)
			}
			fmt.Printf("%s: your %s message in %s (%q)\n", map[bool]string{true: "edited", false: "deleted for everyone"}[args[0] == "edit"], target.At.Local().Format("15:04"), name, target.Text)
		case "send-file":
			to, _ := cmd.Flags().GetString("to")
			file, _ := cmd.Flags().GetString("file")
			caption, _ := cmd.Flags().GetString("text")
			if to == "" || file == "" {
				return fmt.Errorf("usage: cs whatsapp send-file --to <chat> --file <path> [--text caption]")
			}
			if jid, _, err := whatsapp.ResolveChat(to); err == nil && caption != "" {
				if why := whatsapp.SendBlocked(jid, caption); why != "" {
					return fmt.Errorf("not sent: the caption: %s. Rewrite it, ask the user again, then send", why)
				}
			}
			res, err := whatsapp.QueueFile(to, file, caption, 2*time.Minute+10*time.Second)
			if err != nil {
				return err
			}
			if !res.OK {
				return fmt.Errorf("not sent: %s", res.Error)
			}
			fmt.Printf("sent %s to %s\n", file, res.Chat)
		case "allow":
			// Only when the user's own message in this tile asked for it.
			tile := whatsapp.CurrentTile()
			if tile == "" {
				return fmt.Errorf("run it inside the Claude tile that should send on its own")
			}
			to, _ := cmd.Flags().GetString("to")
			if off, _ := cmd.Flags().GetBool("off"); off {
				if issue, _ := cmd.Flags().GetInt("issue"); issue > 0 {
					tile = followUpTile(tile, issue)
					fmt.Printf("issue #%d's tile (%s): ", issue, tile)
				}
				chat := ""
				if to != "" {
					jid, _, err := whatsapp.ResolveChat(to)
					if err != nil {
						return err
					}
					chat = jid
				}
				fmt.Printf("auto-send off (%d stopped): this tile asks again (Send · Send + auto 3 h · Send + auto 6 h · Don't send)\n", whatsapp.Disallow(tile, chat))
				return nil
			}
			if to == "" {
				return fmt.Errorf("usage: cs whatsapp allow --to <chat> [--hours 12] (or --off)")
			}
			jid, name, err := whatsapp.ResolveChat(to)
			if err != nil {
				return err
			}
			h, _ := cmd.Flags().GetFloat64("hours")
			if issue, _ := cmd.Flags().GetInt("issue"); issue > 0 {
				// A promise to message later ("will message you once it is
				// live"): the follow-up issue's tile sends it, on its own.
				ft := followUpTile(tile, issue)
				if ft == "" {
					return fmt.Errorf("can't tell this project's tile names; run it inside the project's Claude tile")
				}
				g := whatsapp.Book(ft, jid, name, time.Duration(h*float64(time.Hour)))
				fmt.Printf("auto-send BOOKED: when issue #%d's tile (%s) opens, it messages %s without asking for %s h. Waits until %s. Stop: cs whatsapp allow --off --issue %d\n", issue, ft, name, strconv.FormatFloat(g.For.Hours(), 'f', -1, 64), g.Until.Local().Format("02 Jan 15:04"), issue)
				return nil
			}
			g := whatsapp.Allow(tile, jid, name, time.Duration(h*float64(time.Hour)))
			fmt.Printf("auto-send ON: this tile messages %s without asking each time, until %s. Deleting still asks. Stop: cs whatsapp allow --off\n", name, g.Until.Local().Format("02 Jan 15:04"))
		case "leads":
			if len(args) > 1 {
				switch args[1] {
				case "on", "off":
					if err := whatsapp.SetLeads(args[1] == "on"); err != nil {
						return err
					}
				case "now":
					if !whatsapp.LeadsOn() {
						return fmt.Errorf("lead follow-ups are off: cs whatsapp leads on")
					}
					if err := whatsapp.RequestLeadScan(); err != nil {
						return err
					}
					fmt.Println("asked the runner to look for quiet leads now; drafts show in the WhatsApp window (Ctrl+Space B) within a few minutes")
				default:
					return fmt.Errorf("cs whatsapp leads [on|off|now]")
				}
			}
			fmt.Println("lead follow-ups: " + whatsapp.LeadsLabel(whatsapp.LeadsOn()) + whatsapp.LeadsLastRun())
			for _, d := range whatsapp.ReadDrafts() {
				if d.Kind == "LEAD" && time.Since(d.At) < 7*24*time.Hour {
					fmt.Printf("  %s %s · %s: %s (%s)\n", d.At.Local().Format("02 Jan 15:04"), d.Chat, d.State, strings.ReplaceAll(d.Reply, "\n", " / "), d.Note)
				}
			}
		case "campaign":
			return campaignCmd(args[1:])
		case "facts":
			return factsCmd(args[1:])
		case "review":
			return reviewCmd(args[1:])
		case "cache":
			return cacheCmd(args[1:])
		case "ollama":
			if whatsapp.CloudflareSet() {
				fmt.Println("Cloudflare is used instead of Ollama (cs cloudflare off switches back);", whatsapp.CloudflareUsage())
			}
			fmt.Println("Free reply gate:", whatsapp.OllamaStats())
			if whatsapp.OllamaDisabledEnv() {
				fmt.Println("  CS_NO_OLLAMA=1 is set → all replies go to Sonnet")
				fmt.Println("  To re-enable: unset CS_NO_OLLAMA")
			} else {
				fmt.Println("  To disable: export CS_NO_OLLAMA=1")
			}
			return nil
		case "pause":
			if len(args) > 1 { // one chat: it gets drafts only from now on
				return whatsappPauseChat(strings.Join(args[1:], " "))
			}
			if err := whatsapp.PauseAll(); err != nil {
				return err
			}
			fmt.Println("paused: no auto-replies and no campaign messages go out, and no Sonnet drafts are written (no Claude usage). Back on: cs whatsapp resume")
			return nil
		case "resume":
			if len(args) > 1 {
				name, err := whatsapp.ResumeChat(strings.Join(args[1:], " "))
				if err != nil {
					return err
				}
				fmt.Printf("%s: replies and follow-ups go out on their own again\n", name)
				return nil
			}
			if err := whatsapp.ResumeAll(); err != nil {
				return err
			}
			fmt.Println("resumed: auto-replies and the campaign are back as they were")
			return nil
		case "calendar":
			return calendarCmd(args[1:])
		case "autoreply":
			if len(args) > 1 && args[1] == "only" {
				if len(args) < 3 {
					return fmt.Errorf("cs whatsapp autoreply only <project> [project…]  (all = every project)")
				}
				if err := whatsapp.SetAutoScope(args[2:]); err != nil {
					return err
				}
			} else if len(args) > 1 {
				if err := whatsapp.SetAutoMode(args[1]); err != nil {
					return err
				}
			}
			fmt.Println("auto-reply: " + whatsapp.AutoModeLabel(whatsapp.AutoMode()))
			fmt.Println("for: " + whatsapp.ScopeLabel() + "  (cs whatsapp autoreply only <project> | all)")
			for _, l := range whatsapp.ReadLinks() {
				how := "linked by you"
				if l.Auto {
					how = "linked by its saved name"
				}
				fmt.Printf("  %s → %s · %s · %s · notes %s\n", l.Name, filepath.Base(l.Project), l.Mode, how, whatsapp.ContactNotesPath(l.JID))
			}
			for _, d := range whatsapp.ReadDrafts() {
				if time.Since(d.At) > 24*time.Hour || d.State == "writing" {
					continue
				}
				fmt.Printf("%s %s · %s · %s: %s", d.At.Local().Format("15:04"), d.Chat, d.State, strings.ToLower(d.Kind), strings.ReplaceAll(d.Reply, "\n", " / "))
				if d.Note != "" {
					fmt.Printf(" (%s)", d.Note)
				}
				fmt.Println()
			}
		case "allowed":
			gs := whatsapp.Grants()
			if len(gs) == 0 && len(whatsapp.Booked()) == 0 {
				fmt.Println("no tile may message anyone without asking")
			}
			for _, g := range gs {
				fmt.Printf("%s → %s, until %s\n", g.Tile, g.Name, g.Until.Local().Format("02 Jan 15:04"))
			}
			for _, g := range whatsapp.Booked() {
				fmt.Printf("%s → %s, booked: %s h from when that tile opens (waits until %s)\n", g.Tile, g.Name, strconv.FormatFloat(g.For.Hours(), 'f', -1, 64), g.Until.Local().Format("02 Jan 15:04"))
			}
		case "history":
			// Who sent what, from which Claude session (sent log).
			q := strings.Join(args[1:], " ")
			chat := ""
			if q != "" {
				jid, _, err := whatsapp.ResolveChat(q)
				if err != nil {
					return err
				}
				chat = jid
			}
			n, _ := cmd.Flags().GetInt("n")
			log := whatsapp.SentLog(chat)
			if len(log) == 0 {
				return fmt.Errorf("nothing sent through cs there yet (the log starts 13 Dec 2026 15:00)")
			}
			if len(log) > n {
				log = log[len(log)-n:]
			}
			for _, e := range log {
				fmt.Printf("%s  %s  %s: %s\n      from %s\n", e.At.Local().Format("02 Jan 15:04"), e.Kind, e.Name, strings.ReplaceAll(e.Text, "\n", " / "), e.SessionLine())
			}
		case "watch":
			q := strings.Join(args[1:], " ")
			if q == "" {
				return fmt.Errorf("usage: cs whatsapp watch <name|number>")
			}
			tile := whatsapp.CurrentTile()
			if tile == "" {
				return fmt.Errorf("run it inside the Claude tile that should get the replies")
			}
			jid, name, err := whatsapp.ResolveChat(q)
			if err != nil {
				return err
			}
			dir, _ := os.Getwd()
			whatsapp.WatchChat(tile, dir, jid, name)
			fmt.Printf("watching %s: new messages there come to this tile (8 s after they stop typing) for 24 h. cs whatsapp unwatch %q stops it.\n", name, name)
		case "unwatch":
			q := strings.Join(args[1:], " ")
			chat := ""
			if q != "" {
				jid, _, err := whatsapp.ResolveChat(q)
				if err != nil {
					return err
				}
				chat = jid
			}
			tile := whatsapp.CurrentTile()
			if chat == "" && tile == "" {
				return fmt.Errorf("usage: cs whatsapp unwatch <name|number> (or run it inside the tile to stop all of its chats)")
			}
			fmt.Printf("stopped %d\n", whatsapp.Unwatch(chat, tile))
		case "unlink":
			if whatsapp.ReadStatus().State != "linked" {
				return fmt.Errorf("not linked")
			}
			if err := whatsapp.RequestUnlink(); err != nil {
				return err
			}
			fmt.Println("unlinking: cs leaves the phone's Linked devices in a few seconds")
		case "chats":
			q := strings.Join(args[1:], " ")
			all := whatsapp.ReadChats()
			found := all
			if q != "" {
				found = whatsapp.FindChats(all, q)
			}
			if len(all) == 0 {
				return fmt.Errorf("no chats saved yet: link WhatsApp first (cs whatsapp status)")
			}
			for _, c := range found {
				kind := "contact"
				if c.Group {
					kind = "group"
				}
				fmt.Printf("%s\t%s\n", c.Name, kind)
			}
			if len(found) == 0 {
				return fmt.Errorf("no contact or group matches %q", q)
			}
		case "send":
			to, _ := cmd.Flags().GetString("to")
			text, _ := cmd.Flags().GetString("text")
			if to == "" || text == "" {
				return fmt.Errorf("usage: cs whatsapp send --to <name|number> --text <message>")
			}
			more, _ := cmd.Flags().GetStringArray("then")
			texts := append([]string{text}, more...)
			force, _ := cmd.Flags().GetBool("force")
			if len(texts) > whatsapp.MaxSeries {
				return fmt.Errorf("not sent: %d messages in a row reads as spam (max %d). Join some of them", len(texts), whatsapp.MaxSeries)
			}
			// Every message is checked before the first goes out, so a set is
			// never left half sent by a rule. Longer than a person types reads
			// as AI (user, 13 Dec 15:40: a 1,100-character brief to Prajakta);
			// points crammed in one paragraph are unreadable (13 Dec 14:22).
			for i, t := range texts {
				why := whatsapp.CheckText(t)
				if why != "" && (!force || strings.TrimSpace(t) == "") {
					if len(texts) > 1 {
						why = fmt.Sprintf("message %d: %s", i+1, why)
					}
					return fmt.Errorf("not sent: %s", why)
				}
			}
			// Customer rules (no call offers, no asking for their login,
			// never-say words): no --force, the message is rewritten.
			if jid, _, err := whatsapp.ResolveChat(to); err == nil {
				for _, t := range texts {
					if why := whatsapp.SendBlocked(jid, t); why != "" {
						return fmt.Errorf("not sent: %s. Rewrite it, ask the user again, then send", why)
					}
				}
				if why := whatsapp.SpamBlocked(jid, len(texts)); why != "" && !force {
					return fmt.Errorf("not sent: %s", why)
				}
			}
			// A reply that came in after this session last read the chat:
			// sending now would answer an older conversation.
			if !force {
				if jid, _, err := whatsapp.ResolveChat(to); err == nil {
					if news := whatsapp.Unseen(whatsapp.CurrentTile(), jid); len(news) > 0 {
						names := whatsapp.ReadNames()
						fmt.Println("NOT SENT: the chat moved on since you last read it (their new messages, or the user's own reply from the phone):")
						for _, r := range news {
							fmt.Printf("  %s  %s: %s\n", r.At.Local().Format("15:04"), whatsapp.DisplayFrom(r.From, names), r.Text)
						}
						whatsapp.MarkSeen(whatsapp.CurrentTile(), jid)
						return fmt.Errorf("rewrite the reply for these, ask again (Send · Send + auto 3 h · Send + auto 6 h · Don't send), then send (--force sends the old text anyway)")
					}
				}
			}
			var quote *whatsapp.Record
			if rt, _ := cmd.Flags().GetString("reply-to"); rt != "" {
				// Quote one message: "latest" = their newest, else a message id
				// (cs whatsapp read --ids shows them).
				jid, name, rerr := whatsapp.ResolveChat(to)
				if rerr != nil {
					return rerr
				}
				recs := whatsapp.ReadMessages(jid)
				for i := len(recs) - 1; i >= 0; i-- {
					if (rt == "latest" && !recs[i].FromMe) || recs[i].ID == rt {
						quote = &recs[i]
						break
					}
				}
				if quote == nil {
					return fmt.Errorf("no message %q stored in %s (cs whatsapp read %q --ids lists them)", rt, name, to)
				}
			}
			var chat string
			sent, err := whatsapp.SendSeries(texts, func(i int, t string, wait time.Duration) error {
				var res whatsapp.Result
				var err error
				if quote != nil && i == 0 {
					res, err = whatsapp.QueueReply(to, t, *quote, wait)
				} else {
					res, err = whatsapp.Queue(to, t, wait)
				}
				if err != nil {
					return err
				}
				if !res.OK {
					for _, m := range res.Matches {
						fmt.Println("  " + m)
					}
					return fmt.Errorf("not sent: %s", res.Error)
				}
				chat = res.Chat
				if quote != nil && i == 0 {
					fmt.Printf("replying to %s's %s message: %q\n", whatsapp.DisplayFrom(quote.From, whatsapp.ReadNames()), quote.At.Local().Format("15:04"), quote.Text)
				}
				if len(texts) > 1 {
					fmt.Printf("sent %d of %d to %s\n", i+1, len(texts), res.Chat)
				}
				if len(res.Mentioned) > 0 {
					fmt.Printf("mentioned: %s\n", strings.Join(res.Mentioned, ", "))
				} else if strings.Contains(t, "@") {
					fmt.Println("no @mention made: no group member matched the name after @, or two members share it (it went as plain text). Tag by number instead: @+91 90280 76388")
				}
				return nil
			}, func() []whatsapp.Record {
				jid, _, err := whatsapp.ResolveChat(to)
				if force || err != nil {
					return nil
				}
				return whatsapp.Unseen(whatsapp.CurrentTile(), jid)
			})
			if err != nil {
				if sent > 0 {
					return fmt.Errorf("%d of %d sent, the rest NOT sent: %w. Don't send the first %d again; read the chat, then send only what still fits", sent, len(texts), err, sent)
				}
				return err
			}
			if len(texts) == 1 {
				fmt.Printf("sent to %s\n", chat)
			}
			if jid, _, err := whatsapp.ResolveChat(to); err == nil {
				if g, ok := whatsapp.Allowed(whatsapp.CurrentTile(), jid); ok {
					fmt.Printf("(auto-send on until %s)\n", g.Until.Local().Format("15:04"))
				}
			}
		case "when-live":
			return whenLiveCmd(cmd)
		default:
			return fmt.Errorf("unknown: %s (status|chats|read|send|send-file|edit|delete|react|allow|allowed|when-live|history|transcribe|watch|watching|unwatch|unlink)", args[0])
		}
		return nil
	},
}

func init() {
	whatsappCmd.Flags().String("to", "", "contact or group name (must match one chat), or a phone number with country code")
	whatsappCmd.Flags().String("text", "", "the message")
	whatsappCmd.Flags().StringArray("then", nil, "send: the next message of the same set, after a typing pause (repeat it, 5 messages at most)")
	whatsappCmd.Flags().IntP("n", "n", 20, "read: how many messages")
	whatsappCmd.Flags().String("emoji", "👍", "react: 👍 🙏 🎉 👏 or ✅ (never ❤️); none removes your reaction")
	whatsappCmd.Flags().String("id", "", "react: the message id (default: their latest message)")
	whatsappCmd.Flags().String("reply-to", "", "send: quote a message, like WhatsApp's Reply: latest (their newest) or a message id")
	whatsappCmd.Flags().Bool("raw", false, "read: voice notes as whisper heard them, before clean-up (slips kept), with the audio file while kept")
	whatsappCmd.Flags().Bool("ids", false, "read: show each message's id (for --reply-to / react --id)")
	whatsappCmd.Flags().Bool("off", false, "allow: end auto-send (this tile; with --to only that chat)")
	whatsappCmd.Flags().Float64("hours", 12, "allow: how long auto-send lasts (max 12)")
	whatsappCmd.Flags().Int("issue", 0, "allow: book auto-send for this follow-up issue's tile (starts when it opens)")
	whatsappCmd.Flags().String("file", "", "send-file: the photo or document to send")
	whatsappCmd.Flags().Bool("confirm", false, "delete: the user said yes (deleting for everyone can't be undone)")
	whatsappCmd.Flags().String("after", "", "when-live: the PR to wait for: 123, repo#123 or owner/repo#123")
	whatsappCmd.Flags().Bool("now", false, "when-live: check every waiting promise now instead of within 5 min")
	whatsappCmd.Flags().Bool("again", false, "when-live: with --id, book a cancelled or never-sent message again")
	whatsappCmd.Flags().Bool("auto", false, "when-live: send on its own once live (else a ready draft in the WhatsApp window)")
	whatsappCmd.Flags().Bool("force", false, "send: even if new messages arrived since you last read the chat")
	rootCmd.AddCommand(whatsappCmd)
}

// followUpTile: the tmux name issue's tile will get, in the same project as
// tile (cc_practice-stack_i3923 → cc_practice-stack_i3925).
func followUpTile(tile string, issue int) string {
	if session.IssueNumberOf(tile) > 0 {
		return tile[:strings.LastIndex(tile, "_i")] + "_i" + strconv.Itoa(issue)
	}
	out, err := exec.Command("git", "rev-parse", "--path-format=absolute", "--git-common-dir").Output()
	if err != nil {
		return ""
	}
	return session.IssueSessionName(filepath.Dir(strings.TrimSpace(string(out))), issue)
}

// campaignCmd is `cs whatsapp campaign …` (session/whatsapp/campaign.go).
func campaignCmd(args []string) error {
	projects := config.LoadConfig().OpenProjects
	sub := ""
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "on", "off", "signups":
		if err := whatsapp.SetCampaignMode(sub); err != nil {
			return err
		}
	case "welcome":
		if len(args) < 3 {
			return fmt.Errorf("cs whatsapp campaign welcome <number> <name> [what they signed up for…]  (a sign-up whose alert cs missed)")
		}
		project := ""
		for _, p := range projects {
			if len(whatsapp.PlaybookSignupAlert(p)) > 0 {
				project = p
			}
		}
		if project == "" {
			return fmt.Errorf("no open project has a playbook `signup-alert:` line")
		}
		note := "just signed up: " + strings.Join(args[3:], " ") + ". The app already sent them its official welcome with the demo video; this is the developer's own personal welcome"
		if err := whatsapp.EnrolSignup(project, args[1], args[2], note); err != nil {
			return err
		}
		fmt.Printf("%s added as a new sign-up for %s: the runner welcomes them now (10:00-19:30 IST, mode signups or on)\n", args[2], filepath.Base(project))
		return nil
	case "now":
		if whatsapp.CampaignMode() == "off" {
			return fmt.Errorf("the campaign is off: cs whatsapp campaign on (or signups)")
		}
		if err := whatsapp.RequestCampaign(); err != nil {
			return err
		}
		fmt.Println("asked the runner to look now (it still sends only 10:00-19:30 IST, 5-20 min apart, within the daily caps)")
	case "learn":
		// the weekly pitch review, now (session/whatsapp/pitchlearn.go)
		fmt.Println("reviewing which sales points got positive answers (last 30 days)…")
		for _, l := range whatsapp.PitchLearn("", projects, time.Now()) {
			fmt.Println("  " + l)
		}
		return nil
	case "preview":
		n := 4
		if len(args) > 1 {
			if v, err := strconv.Atoi(args[1]); err == nil && v > 0 {
				n = v
			}
		}
		fmt.Printf("writing the next message for up to %d leads (nothing is sent)…\n\n", n)
		only := ""
		if len(args) > 2 {
			only = args[2]
		}
		lines, err := whatsapp.PreviewCampaign("", projects, n, only)
		for _, l := range lines {
			fmt.Println(l + "\n")
		}
		if err != nil {
			return err
		}
		if len(lines) == 0 {
			fmt.Println("no running leads: add the playbook's `enquiry:` line, or import a CSV")
		}
		return nil
	case "import":
		if len(args) < 2 {
			return fmt.Errorf("cs whatsapp campaign import <file.csv> [project folder]  (columns: phone,name,status,note; Abhyasika owners: python3 -I ~/.claude-squad/whatsapp/abhyasika-owners.py writes one)")
		}
		project, _ := os.Getwd()
		if len(args) > 2 {
			project = args[2]
		}
		project, _ = filepath.Abs(project)
		f, err := os.Open(args[1])
		if err != nil {
			return err
		}
		defer f.Close()
		res, err := whatsapp.ImportCampaign(f, project)
		if err != nil {
			return err
		}
		fmt.Printf("imported for %s: %d added, %d updated, %d paid and %d skipped (never messaged), %d bad rows\n", filepath.Base(project), res.Added, res.Updated, res.Paid, res.Skipped, res.Bad)
	case "stop", "resume":
		if len(args) < 2 {
			return fmt.Errorf("cs whatsapp campaign %s <number>", sub)
		}
		key := args[1]
		if !strings.Contains(key, "@") {
			d := strings.Map(func(r rune) rune {
				if r >= '0' && r <= '9' {
					return r
				}
				return -1
			}, key)
			if len(d) == 10 {
				d = "91" + d
			}
			key = d + "@s.whatsapp.net"
		}
		if sub == "resume" {
			if !whatsapp.ResumeCampaign(key) {
				return fmt.Errorf("%s is not in the campaign, or already got all 4 messages", key)
			}
			fmt.Println("resumed: " + key)
			break
		}
		whatsapp.StopCampaign(key, "stopped by you")
		fmt.Println("stopped: " + key + " (cs whatsapp campaign resume " + strings.TrimSuffix(key, "@s.whatsapp.net") + " brings it back)")
	case "", "list":
	default:
		return fmt.Errorf("cs whatsapp campaign [on|off|now|preview [n] [number]|import <file.csv> [project]|stop|resume <number>|list]")
	}
	fmt.Println("campaign: " + whatsapp.CampaignSummary())
	for i, l := range whatsapp.CampaignLeads() {
		if i == 40 && sub != "list" {
			fmt.Println("  … cs whatsapp campaign list for all")
			break
		}
		state := "next " + l.NextAt.Local().Format("02 Jan 15:04")
		if l.Stopped != "" {
			state = l.Stopped
		}
		count := fmt.Sprintf("sent %d/4", l.Step)
		if l.Talking {
			count = fmt.Sprintf("talking · %d/4 follow-ups unanswered", l.Nudges)
			if l.Stopped == "" {
				state = "next follow-up if quiet: " + l.NextAt.Local().Format("02 Jan 15:04")
			}
		}
		fmt.Printf("  %s · %s · %s · %s · %s\n", l.Name, l.Source, filepath.Base(l.Project), count, state)
	}
	return nil
}

func calendarSummary() string {
	if ok, cal := whatsapp.CalendarConnected(); ok {
		return "connected (" + cal + "): call tasks go in your Google Calendar and to your WhatsApp"
	}
	return "not connected: call tasks come to your own WhatsApp as an add-to-calendar link"
}

func calendarCmd(args []string) error {
	sub := ""
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "", "status":
		fmt.Println("calendar: " + calendarSummary())
		if ok, _ := whatsapp.CalendarConnected(); !ok {
			fmt.Println("connect: cs whatsapp calendar connect")
		}
		return nil
	case "connect":
		if _, err := os.Stat(whatsapp.CalClientPath()); err != nil {
			return fmt.Errorf("first save your Google OAuth client (Google Cloud → APIs & Services → Credentials → Create OAuth client ID → Desktop app → Download JSON, with the Google Calendar API enabled) as %s, then run this again", whatsapp.CalClientPath())
		}
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		if err := whatsapp.ConnectCalendar(ctx, func(s string) { fmt.Println(s) }); err != nil {
			return err
		}
		fmt.Println("calendar: " + calendarSummary())
		return nil
	case "disconnect":
		if err := whatsapp.DisconnectCalendar(); err != nil {
			return err
		}
		fmt.Println("calendar: " + calendarSummary())
		return nil
	case "task":
		if len(args) < 4 {
			return fmt.Errorf("cs whatsapp calendar task <name> <number> <what the call is about>")
		}
		done, err := whatsapp.CallTask(args[1], args[2], strings.Join(args[3:], " "))
		if err != nil {
			return err
		}
		fmt.Println(done)
		return nil
	}
	return fmt.Errorf("cs whatsapp calendar [connect|disconnect|status|task <name> <number> <what>]")
}

// whatsappPauseChat: one chat gets drafts only and leaves the campaign.
func whatsappPauseChat(chat string) error {
	name, err := whatsapp.PauseChat(chat)
	if err != nil {
		return err
	}
	fmt.Printf("%s: nothing goes out on its own any more; replies wait as drafts for you, and the campaign stopped for them. Undo: cs whatsapp resume <same chat>\n", name)
	return nil
}

// liveKeys: the live pane is the kill switch (user, 2026-12-15: "give one
// button on WhatsApp live to stop the auto reply"). p pauses every automatic
// message, r resumes; each prints its line into the feed. Keys are read one
// at a time without echo; Ctrl+C still ends the pane. Returns the terminal
// restore, or nil when stdin is not a terminal.
func liveKeys() func() {
	if fi, err := os.Stdin.Stat(); err != nil || fi.Mode()&os.ModeCharDevice == 0 {
		return nil
	}
	get := exec.Command("stty", "-g") // stty acts on its stdin: the pane's terminal
	get.Stdin = os.Stdin
	saved, err := get.Output()
	if err != nil {
		return nil
	}
	stty := func(args ...string) {
		c := exec.Command("stty", args...)
		c.Stdin = os.Stdin
		_ = c.Run()
	}
	stty("-icanon", "-echo", "min", "1")
	go func() {
		b := make([]byte, 1)
		for {
			if n, err := os.Stdin.Read(b); err != nil || n == 0 {
				return
			}
			switch b[0] {
			case 'p', 'P':
				if err := whatsapp.PauseAll(); err != nil {
					fmt.Println("pause failed: " + err.Error())
				} else if !whatsapp.Paused().IsZero() {
					fmt.Println("⏸ paused: no auto-replies, no campaign messages. Press r to resume")
				}
			case 'r', 'R':
				if err := whatsapp.ResumeAll(); err != nil {
					fmt.Println("resume: " + err.Error())
				} else {
					fmt.Println("▶ resumed: automatic messages are back as they were")
				}
			}
		}
	}()
	return func() { stty(strings.TrimSpace(string(saved))) }
}

// factsCmd is `cs whatsapp facts [add|drop <n>]`: what a code check learned,
// waiting for an OK before it goes into the project's playbook.
func cacheCmd(args []string) error {
	links := whatsapp.ReadLinks()
	if len(args) > 0 && args[0] == "clear" {
		total := 0
		for _, l := range links {
			n := whatsapp.ClearCache(l.Project)
			if n > 0 {
				fmt.Printf("cleared %d cached answers for %s\n", n, filepath.Base(l.Project))
				total += n
			}
		}
		if total == 0 {
			fmt.Println("no cached answers to clear")
		}
		return nil
	}
	any := false
	for _, l := range links {
		s := whatsapp.CacheStats(l.Project)
		if s != "" && !strings.HasPrefix(s, "0 ") {
			fmt.Printf("%s: %s\n", filepath.Base(l.Project), s)
			any = true
		}
	}
	if !any {
		fmt.Println("no cached answers yet (they build up as customers ask questions)")
	}
	fmt.Println("\ncs whatsapp cache clear  removes all cached answers (forces Sonnet to re-answer)")
	return nil
}

func factsCmd(args []string) error {
	if len(args) == 2 && (args[0] == "add" || args[0] == "drop") {
		n, err := strconv.Atoi(args[1])
		if err != nil {
			return fmt.Errorf("cs whatsapp facts %s <number>", args[0])
		}
		f, err := whatsapp.DecideFact(n, args[0] == "add")
		if err != nil {
			return err
		}
		if args[0] == "add" {
			fmt.Printf("added to %s's playbook: %s\n", filepath.Base(f.Project), f.Fact)
		} else {
			fmt.Println("dropped: " + f.Fact)
		}
		return nil
	}
	f := whatsapp.PendingFacts()
	if len(f) == 0 {
		fmt.Println("no facts waiting")
		return nil
	}
	for i, x := range f {
		fmt.Printf("%d. [%s] %s  (from %s, %s)\n", i+1, filepath.Base(x.Project), x.Fact, x.Chat, x.At.Format("2 Jan 15:04"))
	}
	fmt.Println("\ncs whatsapp facts add <n>  puts it in the playbook · drop <n>  throws it away")
	return nil
}

// whenLiveCmd is `cs whatsapp when-live`: book, list or cancel a "message
// them once it is live" (session/whatsapp/whenlive.go). No GitHub issue.
func whenLiveCmd(cmd *cobra.Command) error {
	to, _ := cmd.Flags().GetString("to")
	text, _ := cmd.Flags().GetString("text")
	after, _ := cmd.Flags().GetString("after")
	if off, _ := cmd.Flags().GetBool("off"); off {
		id, _ := cmd.Flags().GetString("id")
		if id == "" {
			return fmt.Errorf("usage: cs whatsapp when-live --off --id <id> (cs whatsapp when-live lists them)")
		}
		if err := whatsapp.CancelPromise(id); err != nil {
			return err
		}
		fmt.Println("cancelled: nothing will be sent")
		return nil
	}
	if again, _ := cmd.Flags().GetBool("again"); again {
		id, _ := cmd.Flags().GetString("id")
		if id == "" {
			return fmt.Errorf("usage: cs whatsapp when-live --again --id <id> [--auto] (cs whatsapp when-live lists them)")
		}
		auto, _ := cmd.Flags().GetBool("auto")
		p, err := whatsapp.RebookPromise(id, auto)
		if err != nil {
			return err
		}
		how := "as a draft for you to send"
		if p.Auto {
			how = "on its own (10:00-22:00)"
		}
		fmt.Printf("booked again as %s: goes to %s %s once %s#%d is live\n", p.ID, p.Name, how, p.Repo, p.PR)
		return nil
	}
	if now, _ := cmd.Flags().GetBool("now"); now {
		n := whatsapp.CheckNow()
		fmt.Printf("%d waiting: cs checks GitHub for them within a minute (cs whatsapp live shows what happened)\n", n)
		return nil
	}
	if id, _ := cmd.Flags().GetString("id"); id != "" && text != "" {
		if whatsapp.TooLong(text) || whatsapp.InlineList(text) {
			return fmt.Errorf("not changed: too long, or several points in one paragraph")
		}
		if err := whatsapp.EditPromise(id, text); err != nil {
			return err
		}
		fmt.Println("changed: that text goes once it is live")
		return nil
	}
	if to == "" && text == "" && after == "" {
		ps := whatsapp.Promises()
		if len(ps) == 0 {
			fmt.Println("no promises booked")
		}
		for _, p := range ps {
			mode := "draft"
			if p.Auto {
				mode = "auto"
			}
			fmt.Printf("%-11s %-21s %s#%d → %s (%s, booked %s)  %q", p.ID, p.Outcome(), p.Repo, p.PR, p.Name, mode, p.At.Local().Format("02 Jan 15:04"), p.Text)
			if p.Note != "" {
				fmt.Printf("  [%s]", p.Note)
			}
			fmt.Println()
		}
		return nil
	}
	if to == "" || text == "" || after == "" {
		return fmt.Errorf("usage: cs whatsapp when-live --to <chat> --after <owner/repo#PR> --text <message> [--reply-to <id|latest>] [--auto]")
	}
	if whatsapp.TooLong(text) {
		return fmt.Errorf("not booked: %d characters is more than a person types on WhatsApp (max %d)", len([]rune(text)), whatsapp.MaxHumanLen)
	}
	if whatsapp.InlineList(text) {
		return fmt.Errorf("not booked: several points in one paragraph; put each on its own line")
	}
	jid, name, err := whatsapp.ResolveChat(to)
	if err != nil {
		return err
	}
	if why := whatsapp.SendBlocked(jid, text); why != "" {
		return fmt.Errorf("not booked: %s", why)
	}
	repo, pr, err := parseAfter(after)
	if err != nil {
		return err
	}
	state, merged, _, err := whatsapp.PRState(repo, pr)
	if err != nil {
		return fmt.Errorf("%s#%d is not a pull request cs can read (give the PR, not the issue): %w", repo, pr, err)
	}
	if state == "closed" && merged.IsZero() {
		return fmt.Errorf("%s#%d was closed without merging: it will never go live", repo, pr)
	}
	replyID := ""
	if rt, _ := cmd.Flags().GetString("reply-to"); rt != "" {
		recs := whatsapp.ReadMessages(jid)
		for i := len(recs) - 1; i >= 0; i-- {
			if (rt == "latest" && !recs[i].FromMe) || recs[i].ID == rt {
				replyID = recs[i].ID
				break
			}
		}
		if replyID == "" {
			return fmt.Errorf("no message %q stored in %s (cs whatsapp read %q --ids lists them)", rt, name, to)
		}
	}
	auto, _ := cmd.Flags().GetBool("auto")
	p, err := whatsapp.AddPromise(whatsapp.Promise{Chat: jid, Name: name, Text: text, ReplyID: replyID,
		Repo: repo, PR: pr, Auto: auto, Tile: whatsapp.CurrentTile()})
	if err != nil {
		return err
	}
	how := "puts it in the WhatsApp window as a ready draft (Enter sends)"
	if auto {
		how = "sends it on its own (10:00-22:00)"
	}
	fmt.Printf("booked %s: once %s#%d is merged and deployed to production, cs %s to %s.\n", p.ID, repo, pr, how, name)
	fmt.Println("No issue needed; this tile can close. List: cs whatsapp when-live · cancel: cs whatsapp when-live --off --id " + p.ID)
	return nil
}

// parseAfter reads 123, #123, repo#123 (same owner as this folder's repo)
// or owner/repo#123.
func parseAfter(s string) (string, int, error) {
	s = strings.TrimSpace(s)
	repo, num := "", s
	if i := strings.LastIndex(s, "#"); i >= 0 {
		repo, num = s[:i], s[i+1:]
	}
	n, err := strconv.Atoi(num)
	if err != nil || n <= 0 {
		return "", 0, fmt.Errorf("--after %q: give the PR as 123, repo#123 or owner/repo#123", s)
	}
	if strings.Contains(repo, "/") {
		return repo, n, nil
	}
	out, err := exec.Command("gh", "repo", "view", "--json", "nameWithOwner", "-q", ".nameWithOwner").Output()
	here := strings.TrimSpace(string(out))
	if err != nil || here == "" {
		return "", 0, fmt.Errorf("--after %q: can't tell this folder's GitHub repo; give owner/repo#%d", s, n)
	}
	if repo == "" {
		return here, n, nil
	}
	return here[:strings.Index(here, "/")+1] + repo, n, nil
}

// reviewCmd: the weekly review of the AI's replies (session/whatsapp/weekreview.go).
func reviewCmd(args []string) error {
	sub := ""
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "":
		for _, l := range whatsapp.ReviewStatus(time.Now()) {
			fmt.Println(l)
		}
		return nil
	case "now":
		if err := whatsapp.RequestReview(); err != nil {
			return err
		}
		fmt.Println("asked the runner to review now; watch it: cs whatsapp live")
		return nil
	case "on", "off":
		whatsapp.SetReview(sub == "on")
		fmt.Println(whatsapp.ReviewStatus(time.Now())[0])
		return nil
	case "live":
		if len(args) < 2 {
			return fmt.Errorf("cs whatsapp review live <project>")
		}
		if err := whatsapp.ReleasePlaybook(args[1]); err != nil {
			return err
		}
		fmt.Println("replies use the project's own playbook file again")
		return nil
	case "preview":
		for _, p := range whatsapp.TeachProjects() {
			if len(args) > 1 && !strings.EqualFold(filepath.Base(p), args[1]) {
				continue
			}
			fmt.Printf("===== %s (nothing is filed)\n", filepath.Base(p))
			out, err := whatsapp.ReviewPreview("", p, time.Now())
			if err != nil {
				return err
			}
			fmt.Println(out)
		}
		return nil
	}
	return fmt.Errorf("cs whatsapp review [on | off | preview [project] | now | live <project>]")
}
