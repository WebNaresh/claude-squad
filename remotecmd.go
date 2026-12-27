package main

import (
	"claude-squad/app"
	"claude-squad/config"
	"claude-squad/remote"
	"claude-squad/session"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
)

// `cs remote`: use the cs of another Mac (a Mac mini at home) from here.
// Setup and how it works: docs/remote-access.md.
var remoteCmd = &cobra.Command{
	Use:   "remote [user@host | check [user@host] | here]",
	Short: "Use the cs running on another Mac, over ssh",
	Long: "remote <host>: show that Mac's cs here: tiles, keys, mouse, pasted images, copy and open.\n" +
		"remote: the same, with the host used last.\n" +
		"remote check [host]: which set-up step is missing, if any.\n" +
		"remote here: on the home Mac itself, open the screen the other Macs see.\n" +
		"Close the window to leave it running; q quits cs there (agents keep running either way).\n" +
		"Setup: docs/remote-access.md",
	Args:         cobra.MaximumNArgs(2),
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		dir, err := config.GetConfigDir()
		if err != nil {
			return err
		}
		saved := filepath.Join(dir, "remote-host")
		check := len(args) > 0 && args[0] == "check"
		if check {
			args = args[1:]
		}
		if len(args) > 1 {
			return fmt.Errorf("one Mac at a time: cs remote <host>")
		}
		host := ""
		if len(args) == 1 {
			host = args[0]
		} else {
			b, _ := os.ReadFile(saved)
			if host = strings.TrimSpace(string(b)); host == "" {
				return fmt.Errorf("which Mac? cs remote <host>, e.g. cs remote mac-mini")
			}
		}
		if check {
			return remote.Check(host, os.Stdout)
		}
		if host == "here" {
			return remote.Serve(truecolor())
		}
		if err := remote.CheckHost(host); err != nil {
			return err
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(saved, []byte(host+"\n"), 0o644); err != nil {
			return err
		}
		remote.Page = func(title string, batches []remote.Batch, focus string) string {
			sent := make([]session.SentBatch, len(batches))
			for i, b := range batches {
				sent[i].Caption = b.Caption
				for _, f := range b.Files {
					sent[i].Files = append(sent[i].Files, f.Path)
				}
			}
			return app.GalleryPage(title, sent, focus)
		}
		return remote.Run(host)
	},
}

func truecolor() bool {
	c := os.Getenv("COLORTERM")
	return c == "truecolor" || c == "24bit"
}

// The home Mac's side; `cs remote` runs these over ssh.
var (
	remoteServeCmd = &cobra.Command{
		Use: "remote-serve", Hidden: true, SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			rgb, _ := cmd.Flags().GetBool("rgb")
			return remote.Serve(rgb)
		},
	}
	remoteAgentCmd = &cobra.Command{
		Use: "remote-agent", Hidden: true, SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error { return remote.Agent(os.Stdin, os.Stdout) },
	}
	remotePutCmd = &cobra.Command{
		Use: "remote-put <ext> <size>", Hidden: true, SilenceUsage: true, Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			size, err := strconv.ParseInt(args[1], 10, 64)
			if err != nil {
				return err
			}
			p, err := remote.Put(os.Stdin, args[0], size)
			if err == nil {
				fmt.Println(p)
			}
			return err
		},
	}
)

func init() {
	remoteServeCmd.Flags().Bool("rgb", false, "the terminal shows 24-bit colour")
	rootCmd.AddCommand(remoteCmd, remoteServeCmd, remoteAgentCmd, remotePutCmd)
}
