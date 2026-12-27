package remote

import (
	"bufio"
	"claude-squad/config"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// cs for other Macs runs in a tmux server of its own: a lost connection only
// detaches from it. Not the server the agents are on, or cs would list itself.
const (
	screenServer  = "cs-screen"
	screenSession = "cs"
	screenAgent   = "dev.claudesquad.screen"
)

// screenConf makes that tmux invisible: no keys or status line of its own,
// and mouse reports go to cs, which asked for them.
const screenConf = `set -g prefix None
set -g prefix2 None
unbind -a
unbind -a -T root
set -g status off
set -g mouse off
set -s escape-time 10
set -g focus-events on
set -g window-size latest
set -g history-limit 0
set -g default-terminal "tmux-256color"
`

func screenTmux(args ...string) *exec.Cmd {
	return exec.Command("tmux", append([]string{"-L", screenServer}, args...)...)
}

// Hosted reports whether cs is running where other Macs can join it.
func Hosted() bool { return screenTmux("has-session", "-t", "="+screenSession).Run() == nil }

// Serve shows the shared cs in this terminal, starting it first if needed.
// It returns only on an error: tmux takes over the process.
func Serve(rgb bool) error {
	if _, err := exec.LookPath("tmux"); err != nil {
		return fmt.Errorf("tmux is not installed on this Mac (brew install tmux)")
	}
	if !Hosted() {
		if err := takeOver(); err != nil {
			return err
		}
		if err := startScreen(); err != nil {
			return err
		}
	}
	return Attach(rgb)
}

// Attach replaces this process with a view of the shared cs.
func Attach(rgb bool) error {
	bin, err := exec.LookPath("tmux")
	if err != nil {
		return err
	}
	// A terminal this Mac has never heard of (Ghostty, kitty): tmux would
	// refuse to start.
	if t := os.Getenv("TERM"); t == "" || exec.Command("infocmp", t).Run() != nil {
		_ = os.Setenv("TERM", "xterm-256color")
	}
	_ = os.Unsetenv("TMUX")
	args := []string{"tmux", "-u", "-L", screenServer}
	if rgb {
		args = append(args, "-T", "RGB")
	}
	return syscall.Exec(bin, append(args, "attach-session", "-t", "="+screenSession), os.Environ())
}

// takeOver closes a cs open in an ordinary window on this Mac, if the user
// agrees: only one may run. Its agents are in tmux and carry on.
func takeOver() error {
	pid := config.LockHolder(config.UILock)
	if pid == 0 {
		return nil
	}
	fmt.Print("cs is open in a window on that Mac. Move it here? Agents keep running. [Y/n] ")
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if a := strings.ToLower(strings.TrimSpace(line)); err != nil || (a != "" && a != "y" && a != "yes") {
		return fmt.Errorf("left it where it is")
	}
	// Ask again who holds it: it may have quit while the question was open,
	// and its number may belong to another program by now.
	if config.LockHolder(config.UILock) != pid {
		return nil
	}
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
		return err
	}
	for range 50 {
		if config.LockHolder(config.UILock) == 0 {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return fmt.Errorf("cs (process %d) did not close; quit it on that Mac", pid)
}

// screenCommand is what runs in the shared screen: the user's own shell
// setup, then cs. TMUX is cleared so cs talks to the agents' tmux server.
func screenCommand() (string, error) {
	bin, err := os.Executable()
	if err != nil {
		return "", err
	}
	// The launcher keeps cs up to date; a test home uses this very build.
	if home, err := os.UserHomeDir(); err == nil && os.Getenv("CLAUDE_SQUAD_HOME") == "" {
		if l := filepath.Join(home, ".local", "bin", "cs"); fileExists(l) {
			bin = l
		}
	}
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/zsh"
	}
	return "env -u TMUX -u TMUX_PANE COLORTERM=truecolor " + shellQuote(shell) + " -lic " + shellQuote(shellQuote(bin)) +
		` || { echo; echo "cs stopped with an error. Press Enter to close."; read _; }`, nil
}

// startScreen starts the shared cs from the desktop login, not from ssh: a
// process born in ssh can't read the login keychain, where Claude keeps its
// login, nor drive Chrome.
func startScreen() error {
	dir, err := config.GetConfigDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	conf := filepath.Join(dir, "remote-tmux.conf")
	if err := os.WriteFile(conf, []byte(screenConf), 0o644); err != nil {
		return err
	}
	command, err := screenCommand()
	if err != nil {
		return err
	}
	bin, err := exec.LookPath("tmux")
	if err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	args := []string{bin, "-u", "-L", screenServer, "-f", conf, "new-session", "-d", "-s", screenSession, "-c", home, "-x", "200", "-y", "50", command}

	domain := "gui/" + strconv.Itoa(os.Getuid())
	if exec.Command("launchctl", "print", domain).Run() == nil {
		plist := filepath.Join(dir, "remote-screen.plist")
		if err := os.WriteFile(plist, []byte(screenPlist(args, home)), 0o600); err != nil {
			return err
		}
		_ = exec.Command("launchctl", "bootout", domain+"/"+screenAgent).Run()
		for i := 0; i < 20 && exec.Command("launchctl", "print", domain+"/"+screenAgent).Run() == nil; i++ {
			time.Sleep(200 * time.Millisecond)
		}
		out, err := exec.Command("launchctl", "bootstrap", domain, plist).CombinedOutput()
		if err == nil && waitHosted() {
			return nil
		}
		fmt.Fprintf(os.Stderr, "cs: could not start from the desktop login (%v %s)\n", err, strings.TrimSpace(string(out)))
	}
	fmt.Fprintln(os.Stderr, "cs: nobody is logged in on that Mac's desktop. Starting anyway, but Claude may ask to log in and Chrome won't work.\nLog in there once (Screen Sharing works), quit cs and connect again.")
	time.Sleep(4 * time.Second)
	cmd := exec.Command(args[0], args[1:]...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("could not start cs: %v %s", err, strings.TrimSpace(string(out)))
	}
	if !waitHosted() {
		return fmt.Errorf("cs did not start; run cs on that Mac to see why")
	}
	return nil
}

func waitHosted() bool {
	for range 50 {
		if Hosted() {
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

// screenPlist is a one-time launchd job: it starts tmux and is done.
// AbandonProcessGroup keeps launchd from closing the tmux it started.
func screenPlist(args []string, home string) string {
	esc := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace
	var a, e strings.Builder
	for _, s := range args {
		a.WriteString("<string>" + esc(s) + "</string>")
	}
	env := map[string]string{"HOME": home, "LANG": "en_US.UTF-8", "PATH": os.Getenv("PATH"), "SHELL": os.Getenv("SHELL")}
	for _, k := range []string{"CLAUDE_SQUAD_HOME", "TMUX_TMPDIR"} {
		if v := os.Getenv(k); v != "" {
			env[k] = v
		}
	}
	for k, v := range env {
		if v != "" {
			e.WriteString("<key>" + k + "</key><string>" + esc(v) + "</string>")
		}
	}
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>Label</key><string>` + screenAgent + `</string>
<key>ProgramArguments</key><array>` + a.String() + `</array>
<key>EnvironmentVariables</key><dict>` + e.String() + `</dict>
<key>RunAtLoad</key><true/>
<key>AbandonProcessGroup</key><true/>
</dict></plist>
`
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
