package remote

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

// checkScript asks the home Mac about each set-up step. An interactive login
// shell, like the one cs starts in, so the PATH is the one Claude will get.
const checkScript = `PATH="$PATH:/opt/homebrew/bin:/usr/local/bin"
for t in go tmux git gh gai claude; do command -v $t >/dev/null && echo "cs-check $t yes" || echo "cs-check $t no"; done
[ -x "$HOME/.local/bin/cs" ] && echo "cs-check cs yes" || echo "cs-check cs no"
if [ -x "$HOME/.local/bin/cs-fork" ]; then "$HOME/.local/bin/cs-fork" remote-agent --help >/dev/null 2>&1 && echo "cs-check build yes" || echo "cs-check build old"; else echo "cs-check build none"; fi
launchctl print gui/$(id -u) >/dev/null 2>&1 && echo "cs-check desktop yes" || echo "cs-check desktop no"
launchctl print gui/$(id -u)/dev.claudesquad.issues >/dev/null 2>&1 && echo "cs-check runner yes" || echo "cs-check runner no"
echo "cs-check sleep $(pmset -g | awk '$1=="sleep"{print $2}')"`

// Check says which set-up step (docs/remote-access.md) is missing.
func Check(host string, w io.Writer) error {
	if err := CheckHost(host); err != nil {
		return err
	}
	out, err := exec.Command("ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=10", "--", host,
		"/bin/zsh -lic "+shellQuote(checkScript)+" </dev/null").CombinedOutput()
	facts := map[string]string{}
	for _, l := range strings.Split(string(out), "\n") {
		if f := strings.Fields(l); len(f) == 3 && f[0] == "cs-check" {
			facts[f[1]] = f[2]
		}
	}
	if len(facts) == 0 {
		return fmt.Errorf("✗ can't reach %s: %s", host, whyNoSSH(string(out), host, err))
	}
	fmt.Fprintf(w, "✓ connected to %s\n", host)
	runnerHere := exec.Command("launchctl", "print", fmt.Sprintf("gui/%d/dev.claudesquad.issues", os.Getuid())).Run() == nil
	if bad := report(w, facts, runnerHere); bad > 0 {
		return fmt.Errorf("%d thing(s) to fix; steps: docs/remote-access.md", bad)
	}
	fmt.Fprintln(w, "All set: cs remote "+host)
	return nil
}

// report prints a line per step and returns how many need fixing.
func report(w io.Writer, facts map[string]string, runnerHere bool) (bad int) {
	line := func(ok bool, good, fix string) {
		if ok {
			fmt.Fprintln(w, "✓ "+good)
			return
		}
		bad++
		fmt.Fprintln(w, "✗ "+fix)
	}
	line(facts["cs"] == "yes", "cs is installed", "cs is not there: it needs ~/coding-line/claude-squad and ~/.local/bin/cs")
	switch facts["build"] {
	case "old":
		line(false, "", "its cs is older than cs remote: pull claude-squad there and run cs once")
	case "none":
		fmt.Fprintln(w, "· cs is not built there yet: the first connect takes a minute or two")
	}
	var missing []string
	for _, t := range []string{"go", "tmux", "git", "gh", "gai", "claude"} {
		if facts[t] != "yes" {
			missing = append(missing, t)
		}
	}
	line(len(missing) == 0, "go, tmux, git, gh, gai and claude are installed", "not installed there: "+strings.Join(missing, ", "))
	line(facts["desktop"] == "yes", "someone is logged in on its desktop", "nobody is logged in on its desktop: Claude can't read its login. Log in there once")
	line(facts["sleep"] == "0", "it doesn't go to sleep", "it goes to sleep: System Settings → Energy → Prevent automatic sleeping")
	if facts["runner"] == "yes" && runnerHere {
		line(false, "", "the issue runner is on both Macs: they will pick up the same issues and answer the same chats. Turn one off")
	}
	return bad
}

// whyNoSSH turns ssh's message into the step that is missing.
func whyNoSSH(out, host string, err error) string {
	has := func(s string) bool { return strings.Contains(out, s) }
	switch {
	case has("Could not resolve hostname"):
		return "no Mac with that name. Is Tailscale connected on both, and is this the name it shows?"
	case has("Connection refused"):
		return "it is on, but Remote Login is off there (System Settings → General → Sharing)"
	case has("timed out"), has("No route to host"), has("Host is down"):
		return "no answer. Is it on and awake, and Tailscale connected on both?"
	case has("REMOTE HOST IDENTIFICATION HAS CHANGED"):
		return "it is not the Mac ssh saw before under that name. If you reinstalled it: ssh-keygen -R " + host[strings.LastIndex(host, "@")+1:]
	case has("Host key verification failed"):
		return "ssh doesn't know that Mac yet. Run once: ssh " + host + " (say yes only if it is yours; its fingerprint: ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub on that Mac)"
	case has("Permission denied"):
		return "it wants a password. Run once: ssh-copy-id " + host
	}
	return strings.TrimSpace(fmt.Sprintf("%s (%v)", strings.TrimSpace(out), err))
}
