package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"claude-squad/session/whatsapp"

	"github.com/spf13/cobra"
)

// `cs sarvam <key>`: the easy way to switch on Sarvam transcription (user,
// 2026-12-15: "give me easy command like cs sarvam key").
var sarvamCmd = &cobra.Command{
	Use:   "sarvam [key | off]",
	Short: "Save your Sarvam key (more accurate Hindi/Marathi transcription), show it is set, or remove it",
	Long: "cs sarvam <key>   checks the key with Sarvam, then saves it on this Mac (never in a repo)\n" +
		"cs sarvam         says whether a key is set\n" +
		"cs sarvam off     removes the saved key\n" +
		"Get the key at dashboard.sarvam.ai → API keys. With a key, Hindi voice notes go to Sarvam by themselves,\n" +
		"and `cs transcribe --sarvam <file>` sends any recording there (paid; the audio leaves this Mac).",
	Args:         cobra.MaximumNArgs(1),
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			if ok, where := whatsapp.SarvamKeySet(); ok {
				fmt.Printf("✓ Sarvam key set (%s)\n", where)
			} else {
				fmt.Println("No Sarvam key. Save one: cs sarvam <key>  (dashboard.sarvam.ai → API keys)")
			}
			return nil
		}
		if args[0] == "off" {
			if err := os.Remove(whatsapp.SarvamKeyPath()); err != nil && !os.IsNotExist(err) {
				return err
			}
			fmt.Println("Sarvam key removed: transcription stays on this Mac (whisper)")
			return nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		fmt.Println("Checking the key with Sarvam…")
		if err := whatsapp.SaveSarvamKey(ctx, args[0]); err != nil {
			return err
		}
		fmt.Println("✓ Sarvam key saved. Hindi voice notes now go to Sarvam; any file: cs transcribe --sarvam <file>")
		return nil
	},
}

func init() { rootCmd.AddCommand(sarvamCmd) }
