package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"claude-squad/session/whatsapp"

	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// `cs cloudflare login`: the free online AI that replaces the 9 GB local
// model (user, 2026-12-26). The token is typed hidden, so it never lands in
// the shell history or a Claude session.
var cloudflareCmd = &cobra.Command{
	Use:   "cloudflare [login | try <question> | off]",
	Short: "Save your Cloudflare login (free online AI instead of the local model), show it is set, or remove it",
	Long: "cs cloudflare login   asks for the Account ID and API token, checks them, saves them on this Mac (never in a repo)\n" +
		"cs cloudflare         says whether a login is saved and how much of today's free limit is used\n" +
		"cs cloudflare try \"…\"  asks it one question and shows the answer, time and cost\n" +
		"cs cloudflare off     removes it\n" +
		"Get both at dash.cloudflare.com → Workers AI → Use REST API. Free: 10,000 neurons a day, back at 05:30 IST.",
	Args:      cobra.ArbitraryArgs,
	ValidArgs: []string{"login", "try", "off"},
	RunE: func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			if whatsapp.CloudflareSet() {
				fmt.Printf("✓ Cloudflare login saved (%s)\n", whatsapp.CloudflareKeyPath())
				fmt.Println("  " + whatsapp.CloudflareUsage())
				fmt.Println("  used for: first try at WhatsApp replies, and clean-up of English voice notes; Claude answers when it can't")
			} else {
				fmt.Println("No Cloudflare login. Save one: cs cloudflare login")
			}
			return nil
		}
		switch args[0] {
		case "try":
			if len(args) < 2 {
				return fmt.Errorf("cs cloudflare try \"your question\"")
			}
			out, err := whatsapp.TryCloudflare(cmd.Context(), strings.Join(args[1:], " "))
			if err != nil {
				return err
			}
			fmt.Println(out)
			return nil
		case "off":
			if err := os.Remove(whatsapp.CloudflareKeyPath()); err != nil && !os.IsNotExist(err) {
				return err
			}
			fmt.Println("Cloudflare login removed: WhatsApp uses the local Ollama model again (several GB of memory while loaded)")
			return nil
		case "login":
			if !term.IsTerminal(int(os.Stdin.Fd())) {
				return fmt.Errorf("run this in your own terminal window: it asks for the token without showing it")
			}
			fmt.Print("Account ID: ")
			account, err := bufio.NewReader(os.Stdin).ReadString('\n')
			if err != nil {
				return err
			}
			fmt.Print("API token (hidden while you paste): ")
			token, err := term.ReadPassword(int(os.Stdin.Fd()))
			fmt.Println()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			fmt.Println("Checking it with Cloudflare…")
			if err := whatsapp.SaveCloudflare(ctx, strings.TrimSpace(account), string(token)); err != nil {
				return err
			}
			fmt.Println("✓ Cloudflare login works and is saved. WhatsApp replies and voice notes now use it, not the local model. Try it: cs cloudflare try \"GST return kab file karna hai?\"")
			return nil
		}
		return fmt.Errorf("cs cloudflare [login | try <question> | off]")
	},
}

func init() { rootCmd.AddCommand(cloudflareCmd) }
