package main

import (
	"claude-squad/session/whatsapp"
	"context"
	"fmt"
	"os"
	"strings"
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
		"send --to <name|number> --text <message>: send one message. A name must match one chat. --reply-to latest|<id> quotes that message (WhatsApp's Reply). In a group, \"@Siddhi\" or \"@Siddhi Bhosale\" becomes a real mention when one member matches. Replies come back to the Claude tile that sent (8 s after they stop typing); a send is refused when a newer message arrived since you last read the chat.\n" +
		"transcribe <audio file>: a voice note saved from WhatsApp as text (whisper on this Mac; a Hindi note goes to Sarvam when a key is set, see status). Voice notes that arrive while linked are transcribed by themselves and shown by read.\n" +
		"react --to <chat> [--emoji 👍] [--id <id>]: react to their latest message instead of replying (👍 🙏 🎉 👏 ✅ only, never ❤️).\n" +
		"watch <name|number>: this Claude tile follows that chat without sending first (a group: every member's messages).\n" +
		"watching: chats whose replies go to a Claude tile. unwatch <name|number>: stop that (no name, inside a tile: all of its chats).\n" +
		"unlink: log cs out of WhatsApp (Ctrl+Space B links it again).",
	Args: cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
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
			if st.State != "linked" {
				fmt.Println("link it: press Ctrl+Space then B in cs and scan the QR with WhatsApp → Linked devices")
			}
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
				fmt.Printf("%s  %s: %s\n", r.At.Local().Format("02 Jan 15:04"), whatsapp.DisplayFrom(r.From, names), strings.ReplaceAll(whatsapp.DisplayMentions(r.Text, names), "\n", "\n      "))
			}
		case "transcribe":
			if len(args) != 2 {
				return fmt.Errorf("usage: cs whatsapp transcribe <audio file>")
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()
			text, err := whatsapp.Transcribe(ctx, args[1])
			if err != nil {
				return err
			}
			fmt.Println(text)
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
			// Several points crammed into one paragraph ("a) … b) … c) …"):
			// unreadable on a phone (user, 13 Dec 14:22). Ask for line breaks.
			if force, _ := cmd.Flags().GetBool("force"); !force && whatsapp.InlineList(text) {
				return fmt.Errorf("not sent: several points in one paragraph. Put each point on its own numbered line (1. 2. 3.) with real line breaks, links on their own line, then ask again (--force sends it as is)")
			}
			// A reply that came in after this session last read the chat:
			// sending now would answer an older conversation.
			if force, _ := cmd.Flags().GetBool("force"); !force {
				if jid, _, err := whatsapp.ResolveChat(to); err == nil {
					if news := whatsapp.Unseen(whatsapp.CurrentTile(), jid); len(news) > 0 {
						names := whatsapp.ReadNames()
						fmt.Println("NOT SENT: the chat moved on since you last read it (their new messages, or the user's own reply from the phone):")
						for _, r := range news {
							fmt.Printf("  %s  %s: %s\n", r.At.Local().Format("15:04"), whatsapp.DisplayFrom(r.From, names), r.Text)
						}
						whatsapp.MarkSeen(whatsapp.CurrentTile(), jid)
						return fmt.Errorf("rewrite the reply for these, ask Send / Edit / Don't send again, then send (--force sends the old text anyway)")
					}
				}
			}
			var res whatsapp.Result
			var err error
			if rt, _ := cmd.Flags().GetString("reply-to"); rt != "" {
				// Quote one message: "latest" = their newest, else a message id
				// (cs whatsapp read --ids shows them).
				jid, name, rerr := whatsapp.ResolveChat(to)
				if rerr != nil {
					return rerr
				}
				var quote *whatsapp.Record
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
				res, err = whatsapp.QueueReply(to, text, *quote, 30*time.Second)
				if err == nil && res.OK {
					fmt.Printf("replying to %s's %s message: %q\n", whatsapp.DisplayFrom(quote.From, whatsapp.ReadNames()), quote.At.Local().Format("15:04"), quote.Text)
				}
			} else {
				res, err = whatsapp.Queue(to, text, 30*time.Second)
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
			fmt.Printf("sent to %s\n", res.Chat)
			if len(res.Mentioned) > 0 {
				fmt.Printf("mentioned: %s\n", strings.Join(res.Mentioned, ", "))
			} else if strings.Contains(text, "@") {
				fmt.Println("no @mention made: no single group member matched the name after @ (it went as plain text)")
			}
		default:
			return fmt.Errorf("unknown: %s (status|chats|read|send|react|transcribe|watch|watching|unwatch|unlink)", args[0])
		}
		return nil
	},
}

func init() {
	whatsappCmd.Flags().String("to", "", "contact or group name (must match one chat), or a phone number with country code")
	whatsappCmd.Flags().String("text", "", "the message")
	whatsappCmd.Flags().IntP("n", "n", 20, "read: how many messages")
	whatsappCmd.Flags().String("emoji", "👍", "react: 👍 🙏 🎉 👏 or ✅ (never ❤️); none removes your reaction")
	whatsappCmd.Flags().String("id", "", "react: the message id (default: their latest message)")
	whatsappCmd.Flags().String("reply-to", "", "send: quote a message, like WhatsApp's Reply: latest (their newest) or a message id")
	whatsappCmd.Flags().Bool("ids", false, "read: show each message's id (for --reply-to / react --id)")
	whatsappCmd.Flags().Bool("force", false, "send: even if new messages arrived since you last read the chat")
	rootCmd.AddCommand(whatsappCmd)
}
