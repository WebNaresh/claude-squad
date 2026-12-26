package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"claude-squad/session"
	"claude-squad/session/whatsapp"

	"github.com/spf13/cobra"
)

// `cs teach "…"`: say once how replies should be, and every AI that writes
// or checks a WhatsApp reply follows it (session/whatsapp/teach.go).
var teachFor string

var teachCmd = &cobra.Command{
	Use:   "teach [\"rule\" | try \"question\" | remove <number>]",
	Short: "Teach the WhatsApp AIs how you want replies done, in plain words",
	Long: "cs teach \"always ask the library name first\"              every project\n" +
		"cs teach --for abhyaiska \"reply in Marathi\"               one project\n" +
		"cs teach                                                 lists what you taught\n" +
		"cs teach try --for abhyaiska \"room kaise add karu\"        shows the reply a client would get; sends nothing\n" +
		"cs teach remove 2                                        forgets rule 2\n" +
		"A rule works from the next message. It is sent to the AI with every message, so no passwords or client details.",
	RunE: func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 {
			return listRules()
		}
		switch args[0] {
		case "list":
			return listRules()
		case "remove":
			if len(args) != 2 {
				return fmt.Errorf("cs teach remove <number>  (cs teach lists them)")
			}
			n, err := strconv.Atoi(args[1])
			if err != nil {
				return fmt.Errorf("cs teach remove <number>  (cs teach lists them)")
			}
			r, err := whatsapp.Unteach(n)
			if err != nil {
				return err
			}
			fmt.Println("forgotten: " + r.Text)
			return nil
		case "try":
			q := strings.TrimSpace(strings.Join(args[1:], " "))
			if q == "" || teachFor == "" {
				return fmt.Errorf("cs teach try --for <project> \"a client's question\"  (projects: %s)", teachNames())
			}
			fmt.Println("Asking as a client would (nothing is sent)…")
			ctx, cancel := context.WithTimeout(cmd.Context(), 5*time.Minute)
			defer cancel()
			label, reply, who, err := whatsapp.TryQuestion(ctx, session.RealClaude(), teachFor, q)
			if err != nil {
				return err
			}
			if reply == "" {
				reply = "(no words needed)"
			}
			fmt.Printf("\n%s\n\n(%s, by %s)\nNot how you want it? cs teach --for %s \"what to do instead\"\n", reply, label, who, teachFor)
			return nil
		}
		text := strings.Join(args, " ")
		if err := whatsapp.Teach(text, teachFor); err != nil {
			return err
		}
		where := "every project"
		if teachFor != "" {
			where = teachFor
		}
		fmt.Printf("✓ taught for %s, from the next message\nSee it: cs teach try --for <project> \"a client's question\"\n", where)
		return nil
	},
}

func teachNames() string {
	var n []string
	for _, p := range whatsapp.TeachProjects() {
		n = append(n, filepath.Base(p))
	}
	return strings.Join(n, ", ")
}

func listRules() error {
	rules := whatsapp.Rules()
	if len(rules) == 0 {
		fmt.Println("Nothing taught yet. Say it in plain words: cs teach \"always ask the library name first\"")
		return nil
	}
	for i, r := range rules {
		where := "every project"
		if r.Project != "" {
			where = r.Project
		}
		fmt.Printf("%d. [%s] %s\n", i+1, where, r.Text)
	}
	fmt.Println("\ncs teach remove <number>  forgets one")
	return nil
}

func init() {
	teachCmd.Flags().StringVar(&teachFor, "for", "", "one project's folder name (default: every project)")
	rootCmd.AddCommand(teachCmd)
}
