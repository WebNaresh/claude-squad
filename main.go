package main

import (
	"claude-squad/app"
	cmd2 "claude-squad/cmd"
	"claude-squad/config"
	"claude-squad/daemon"
	"claude-squad/log"
	"claude-squad/remote"
	"claude-squad/session"
	"claude-squad/session/git"
	"claude-squad/session/tmux"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"
)

var (
	version     = "1.0.20"
	programFlag string
	autoYesFlag bool
	daemonFlag  bool
	// issuesDaemonFlag runs the background issue runner (app/issuesdaemon.go);
	// installIssuesFlag registers it to start at login.
	issuesDaemonFlag  bool
	installIssuesFlag bool
	// installMenuBarFlag builds the Mac menu bar item and starts it at login.
	installMenuBarFlag   bool
	uninstallMenuBarFlag bool
	binName              string
	rootCmd              = &cobra.Command{
		Use:   "claude-squad",
		Short: "Claude Squad - Manage multiple AI agents like Claude Code, Aider, Codex, and Amp.",
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := context.Background()
			log.Initialize(daemonFlag)
			defer log.Close()

			if issuesDaemonFlag {
				return app.RunIssuesDaemon()
			}
			if installIssuesFlag {
				return app.InstallIssuesDaemon()
			}
			if installMenuBarFlag {
				return app.InstallMenuBar()
			}
			if uninstallMenuBarFlag {
				return app.UninstallMenuBar()
			}
			if daemonFlag {
				cfg := config.LoadConfig()
				err := daemon.RunDaemon(cfg)
				log.ErrorLog.Printf("failed to start daemon %v", err)
				return err
			}

			currentDir, err := filepath.Abs(".")
			if err != nil {
				return fmt.Errorf("failed to get current directory: %w", err)
			}

			release, err := config.AcquireLock()
			if err != nil {
				// Open for other Macs (cs remote): join that screen. Not from
				// inside tmux, where cs could end up showing itself.
				if os.Getenv("TMUX") == "" && remote.Hosted() {
					return remote.Attach(truecolor())
				}
				return err
			}
			defer release()

			cfg := config.LoadConfig()

			// Inside a git repository: open it as a tab. Anywhere else: reopen the
			// last active tab, or ask for a project folder the first time.
			project, err := git.RepoRoot(currentDir)
			if err != nil {
				project = cfg.StartProject()
				if project == "" {
					fmt.Println("Choose a project folder in the window that just opened…")
					project, err = app.ChooseProjectFolder()
					if err != nil {
						return err
					}
					if project == "" {
						return nil
					}
				}
				if err := os.Chdir(project); err != nil {
					return fmt.Errorf("failed to open project %s: %w", project, err)
				}
			}
			if err := cfg.OpenProject(project); err != nil {
				log.WarningLog.Printf("failed to save open project: %v", err)
			}

			// Program flag overrides config
			program := cfg.GetProgram()
			if programFlag != "" {
				program = programFlag
			}
			// AutoYes flag overrides config
			autoYes := cfg.AutoYes
			if autoYesFlag {
				autoYes = true
			}
			if autoYes {
				defer func() {
					if err := daemon.LaunchDaemon(); err != nil {
						log.ErrorLog.Printf("failed to launch daemon: %v", err)
					}
				}()
			}
			// Kill any daemon that's running.
			if err := daemon.StopDaemon(); err != nil {
				log.ErrorLog.Printf("failed to stop daemon: %v", err)
			}

			err = app.Run(ctx, program, autoYes)
			if errors.As(err, new(app.ErrRestart)) {
				// A newer build is in place: replace this process with it. Agents run
				// in tmux and carry on; the same pid keeps the lock.
				return restartSelf()
			}
			return err
		},
	}

	accountCmd = &cobra.Command{
		Use:   "account",
		Short: "Save Claude logins and switch between them (add|list|use|remove|primary|chrome|reload)",
		Long: "add <name>: save the login Claude is signed in to now.\n" +
			"primary <name|none>: the account used first; after it hits its limit and cs moves on, cs moves back when it resets.\n" +
			"list: saved logins and which is active.\n" +
			"remove <name>: forget a saved login (the active one is unchanged).\n" +
			"use <name>: switch to a saved login. When a limit is hit cs does this by itself.",
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			switch args[0] {
			case "add":
				if len(args) != 2 {
					return fmt.Errorf("usage: account add <name>")
				}
				acc, err := session.SaveAccount(args[1])
				if err != nil {
					return err
				}
				fmt.Printf("saved %s (%s)\n", acc.Name, acc.Email)
			case "list":
				all, err := session.ListAccounts()
				if err != nil {
					return err
				}
				cur := session.CurrentAccountUUID()
				prim, _ := session.PrimaryAccount()
				for _, a := range all {
					mark := " "
					if a.AccountUUID == cur {
						mark = "*"
					}
					lim := ""
					if a.LimitedUntil.After(time.Now()) {
						lim = "  limited until " + a.LimitedUntil.Format("15:04")
					}
					if prim != nil && prim.Name == a.Name {
						lim += "  (primary: used first)"
					}
					fmt.Printf("%s %s  %s%s\n", mark, a.Name, a.Email, lim)
				}
			case "remove", "rm":
				if len(args) != 2 {
					return fmt.Errorf("usage: account remove <name>")
				}
				if err := session.RemoveAccount(args[1]); err != nil {
					return err
				}
				fmt.Println("removed", args[1], "(the active login is unchanged)")
			case "chrome":
				// Re-run the Chrome extension step for an account (default: the active one).
				email := ""
				if len(args) == 2 {
					if acc, err := session.LoadAccount(args[1]); err == nil {
						email = acc.Email
					}
				} else if all, _ := session.ListAccounts(); all != nil {
					for _, a := range all {
						if a.AccountUUID == session.CurrentAccountUUID() {
							email = a.Email
						}
					}
				}
				res := session.ResetChromeExtension(email)
				fmt.Println("chrome extension:", res)
				session.MarkChromeAccount(session.CurrentAccountUUID())
				fmt.Println("tiles reloaded:", app.ReloadTilesAfterChrome(res))
				time.Sleep(2 * time.Second)
				fmt.Println("page now:", session.ChromePageText())
			case "reload":
				// Only the tile reload, for when the extension is already signed in.
				fmt.Println("tiles reloaded:", app.ReloadTilesAfterChrome("signed in as"))
			case "use":
				if len(args) != 2 {
					return fmt.Errorf("usage: account use <name>")
				}
				if err := session.UseAccount(args[1]); err != nil {
					return err
				}
				fmt.Println("switched to", args[1])
				if acc, err := session.LoadAccount(args[1]); err == nil {
					fmt.Println("chrome extension:", session.ResetChromeExtension(acc.Email))
					session.MarkChromeAccount(acc.AccountUUID)
				}
			case "primary":
				if len(args) == 1 {
					if p, ok := session.PrimaryAccount(); ok {
						fmt.Println("primary:", p.Name, p.Email)
					} else {
						fmt.Println("no primary account (cs account primary <name>)")
					}
					return nil
				}
				name := args[1]
				if name == "none" {
					name = ""
				}
				if err := session.SetPrimaryAccount(name); err != nil {
					return err
				}
				fmt.Println("primary account:", args[1], "(used first; cs moves back to it when its limit resets)")
			default:
				return fmt.Errorf("unknown: %s (add|list|use|remove|primary|chrome|reload)", args[0])
			}
			return nil
		},
	}

	resetCmd = &cobra.Command{
		Use:   "reset",
		Short: "Reset all stored instances",
		RunE: func(cmd *cobra.Command, args []string) error {
			log.Initialize(false)
			defer log.Close()

			state := config.LoadState()
			storage, err := session.NewStorage(state)
			if err != nil {
				return fmt.Errorf("failed to initialize storage: %w", err)
			}
			if err := storage.DeleteAllInstances(); err != nil {
				return fmt.Errorf("failed to reset storage: %w", err)
			}
			fmt.Println("Storage has been reset successfully")

			if err := tmux.CleanupSessions(cmd2.MakeExecutor()); err != nil {
				return fmt.Errorf("failed to cleanup tmux sessions: %w", err)
			}
			fmt.Println("Tmux sessions have been cleaned up")

			if err := git.CleanupWorktrees(); err != nil {
				return fmt.Errorf("failed to cleanup worktrees: %w", err)
			}
			fmt.Println("Worktrees have been cleaned up")

			// Kill any daemon that's running.
			if err := daemon.StopDaemon(); err != nil {
				return err
			}
			fmt.Println("daemon has been stopped")

			return nil
		},
	}

	debugCmd = &cobra.Command{
		Use:   "debug",
		Short: "Print debug information like config paths",
		RunE: func(cmd *cobra.Command, args []string) error {
			log.Initialize(false)
			defer log.Close()

			cfg := config.LoadConfig()

			configDir, err := config.GetConfigDir()
			if err != nil {
				return fmt.Errorf("failed to get config directory: %w", err)
			}
			configJson, _ := json.MarshalIndent(cfg, "", "  ")

			fmt.Printf("Config: %s\n%s\n", filepath.Join(configDir, config.ConfigFileName), configJson)

			return nil
		},
	}

	versionCmd = &cobra.Command{
		Use:   "version",
		Short: "Print the version number",
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Printf("%s version %s\n", binName, version)
			fmt.Printf("https://github.com/smtg-ai/claude-squad/releases/tag/v%s\n", version)
		},
	}
)

func init() {
	rootCmd.Flags().StringVarP(&programFlag, "program", "p", "",
		"Program to run in new instances (e.g. 'aider --model ollama_chat/gemma3:1b')")
	rootCmd.Flags().BoolVarP(&autoYesFlag, "autoyes", "y", false,
		"[experimental] If enabled, all instances will automatically accept prompts")
	rootCmd.Flags().BoolVar(&daemonFlag, "daemon", false, "Run a program that loads all sessions"+
		" and runs autoyes mode on them.")

	// Hide the daemonFlag as it's only for internal use
	rootCmd.Flags().BoolVar(&issuesDaemonFlag, "issues-daemon", false, "Run the background issue runner (started at login)")
	rootCmd.Flags().BoolVar(&installIssuesFlag, "install-issues-daemon", false, "Start the background issue runner at every login")
	rootCmd.Flags().BoolVar(&installMenuBarFlag, "install-menubar", false, "Show sessions waiting for you in the Mac menu bar, now and at every login")
	rootCmd.Flags().BoolVar(&uninstallMenuBarFlag, "uninstall-menubar", false, "Remove the Mac menu bar item")
	err := rootCmd.Flags().MarkHidden("daemon")
	if err != nil {
		panic(err)
	}

	rootCmd.AddCommand(debugCmd)
	rootCmd.AddCommand(versionCmd)
	rootCmd.AddCommand(resetCmd)
	rootCmd.AddCommand(accountCmd)
	rootCmd.AddCommand(configCmd)
}

// configCmd: `cs config issues-per-pr [n] [project]` (user, 2026-12-16:
// "fix 10 issues instead of 15, and a limit per project"). Saved in
// session-limits.json next to the session limit (a running cs rewrites
// config.json from memory); the issue picker changes the same numbers with
// [ and ].
var configCmd = &cobra.Command{
	Use:   "config issues-per-pr [n] [project]",
	Short: "Show or change how many issues one PR takes (all projects, or one project)",
	Long: "cs config issues-per-pr                show the numbers\n" +
		"cs config issues-per-pr 10             all projects take 10 issues per PR\n" +
		"cs config issues-per-pr 8 practice-stack   only that project (a tab name or a folder)\n" +
		"cs config issues-per-pr 0 practice-stack   that project follows all projects again\n" +
		"In cs: N (issues) opens the picker; [ and ] change it, g switches this project / all projects.",
	RunE: func(cmd *cobra.Command, args []string) error {
		if len(args) == 0 || args[0] != "issues-per-pr" {
			return cmd.Help()
		}
		if len(args) == 1 {
			all, _ := app.IssuesPerPR("")
			fmt.Printf("all projects: %d issues per PR\n", all)
			for _, p := range config.LoadConfig().OpenProjects {
				if n, own := app.IssuesPerPR(p); own {
					fmt.Printf("  %s: %d\n", filepath.Base(p), n)
				}
			}
			return nil
		}
		n, err := strconv.Atoi(args[1])
		if err != nil || n < 0 || n > 50 {
			return fmt.Errorf("give a number from 1 to 50 (0 with a project: follow all projects)")
		}
		project := ""
		if len(args) > 2 {
			if project, err = findProject(args[2]); err != nil {
				return err
			}
		} else if n == 0 {
			return fmt.Errorf("0 only with a project name")
		}
		if n == 0 {
			n, _ = app.IssuesPerPR("") // equal to all projects = no own number
		}
		if err := app.SetIssuesPerPR(project, n); err != nil {
			return err
		}
		if project == "" {
			fmt.Printf("all projects: %d issues per PR (projects with their own number keep it)\n", n)
		} else {
			got, _ := app.IssuesPerPR(project)
			fmt.Printf("%s: %d issues per PR\n", filepath.Base(project), got)
		}
		fmt.Println("cs picks it up within 5 s; a PR already past it takes no new issues until merged")
		return nil
	},
}

// findProject: an open project tab by folder name, or a folder path.
func findProject(q string) (string, error) {
	var hits []string
	for _, p := range config.LoadConfig().OpenProjects {
		if p == q || filepath.Base(p) == q {
			return p, nil
		}
		if strings.Contains(strings.ToLower(filepath.Base(p)), strings.ToLower(q)) {
			hits = append(hits, p)
		}
	}
	if len(hits) == 1 {
		return hits[0], nil
	}
	if abs, err := filepath.Abs(q); err == nil {
		if fi, err := os.Stat(abs); err == nil && fi.IsDir() {
			return abs, nil
		}
	}
	if len(hits) > 1 {
		return "", fmt.Errorf("%q matches %d projects: give the full folder name", q, len(hits))
	}
	return "", fmt.Errorf("no open project called %q", q)
}

func main() {
	reapLeftoverChildren()
	// Extract the binary name from how this was invoked
	binName = filepath.Base(os.Args[0])
	rootCmd.Use = binName

	if err := rootCmd.Execute(); err != nil {
		fmt.Println(err)
	}
}

// reapLeftoverChildren collects child processes that already finished
// before this program started. cs restarts itself in place (syscall.Exec,
// app/selfupdate.go): helper commands still running at that moment lose
// whoever was waiting for them, and each became a zombie of cs when it ended
// (189 after 6 days). Nothing of this run has started a child yet, so no
// one else is waiting on these.
func reapLeftoverChildren() {
	for {
		var ws syscall.WaitStatus
		pid, err := syscall.Wait4(-1, &ws, syscall.WNOHANG, nil)
		if pid <= 0 || err != nil {
			return
		}
	}
}
