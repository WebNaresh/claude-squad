package remote

import (
	"strings"
	"testing"
)

func TestCheckReport(t *testing.T) {
	facts := func(change ...string) map[string]string {
		f := map[string]string{"cs": "yes", "build": "yes", "go": "yes", "tmux": "yes", "git": "yes", "gh": "yes", "gai": "yes", "claude": "yes", "desktop": "yes", "runner": "yes", "sleep": "0"}
		for i := 0; i < len(change); i += 2 {
			f[change[i]] = change[i+1]
		}
		return f
	}
	for _, c := range []struct {
		name  string
		facts map[string]string
		here  bool
		bad   int
		says  string
	}{
		{"all good", facts(), false, 0, "✓ cs is installed"},
		{"both runners", facts(), true, 1, "both Macs"},
		{"runner only here", facts("runner", "no"), true, 0, "✓"},
		{"two tools missing", facts("gh", "no", "claude", "no"), false, 1, "not installed there: gh, claude"},
		{"sleeps", facts("sleep", "10"), false, 1, "goes to sleep"},
		{"old cs", facts("build", "old"), false, 1, "older"},
		{"not built", facts("build", "none"), false, 0, "first connect"},
		{"no desktop", facts("desktop", "no"), false, 1, "logged in"},
	} {
		var b strings.Builder
		if bad := report(&b, c.facts, c.here); bad != c.bad || !strings.Contains(b.String(), c.says) {
			t.Errorf("%s: %d bad, want %d with %q:\n%s", c.name, bad, c.bad, c.says, b.String())
		}
	}
}

func TestWhyNoSSH(t *testing.T) {
	for out, want := range map[string]string{
		"ssh: Could not resolve hostname mini: nodename nor servname provided":   "Tailscale",
		"ssh: connect to host mini port 22: Connection refused":                  "Remote Login",
		"ssh: connect to host mini port 22: Operation timed out":                 "awake",
		"No ED25519 host key is known for mini\nHost key verification failed.":   "fingerprint",
		"REMOTE HOST IDENTIFICATION HAS CHANGED!\nHost key verification failed.": "ssh-keygen -R mini",
		"me@mini: Permission denied (publickey,password).":                       "ssh-copy-id me@mini",
	} {
		if got := whyNoSSH(out, "me@mini", nil); !strings.Contains(got, want) {
			t.Errorf("%q: %q lacks %q", out, got, want)
		}
	}
}
