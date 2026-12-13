package main

import (
	"claude-squad/session/whatsapp"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

// whatsappCmd sends WhatsApp messages from the phone cs is linked to
// (Ctrl+Space B in cs shows the QR). Claude sessions use it instead of
// typing into WhatsApp Web in Chrome (~/.claude/docs/whatsapp-message.md).
var whatsappCmd = &cobra.Command{
	Use:   "whatsapp",
	Short: "Send WhatsApp messages from the linked phone (status|chats|read|send|transcribe|unlink)",
	Long: "status: is cs linked to WhatsApp (link: Ctrl+Space then B in cs).\n" +
		"chats [name|number]: contacts and groups whose name or number contains it.\n" +
		"read <name|number> [-n 20]: the chat's last messages (kept on this Mac since linking).\n" +
		"send --to <name|number> --text <message>: send one message. A name must match one chat. In a group, \"@Siddhi\" or \"@Siddhi Bhosale\" becomes a real mention when one member matches.\n" +
		"transcribe <audio file>: a voice note saved from WhatsApp as text (on this Mac, whisper). Voice notes that arrive while linked are transcribed by themselves and shown by read.\n" +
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
			fmt.Printf("%s (last %d)\n", name, len(recs))
			names := whatsapp.ReadNames()
			for _, r := range recs {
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
			res, err := whatsapp.Queue(to, text, 30*time.Second)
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
			return fmt.Errorf("unknown: %s (status|chats|read|send|transcribe|unlink)", args[0])
		}
		return nil
	},
}

func init() {
	whatsappCmd.Flags().String("to", "", "contact or group name (must match one chat), or a phone number with country code")
	whatsappCmd.Flags().String("text", "", "the message")
	whatsappCmd.Flags().IntP("n", "n", 20, "read: how many messages")
	rootCmd.AddCommand(whatsappCmd)
}
