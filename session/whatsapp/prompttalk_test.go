package whatsapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const leakedReply = "Hamare software ka naam Abhyasika hai sir. 🙏\n\nOutput format reminder:\n- First line is exactly one label (ANSWER, REACT, NONE, DRAFT, WORK).\n- Then: REPLY: <short reply, 1-2 lines>."

func TestPromptTalk(t *testing.T) {
	for _, s := range []string{leakedReply,
		"sir ek baar dekhiye 🙂\n\nReact with a thumbs up emoji.",
		"ok sir\nANSWER", "ok sir\nNONE = nothing to answer", "ok\nSUMMARY: wants x"} {
		if !promptTalk(s) {
			t.Errorf("let through: %q", s)
		}
	}
	for _, s := range []string{"Settings > Fees > Export dabaiye sir", "The answer is in the guide", "Work: 9 to 5",
		"Export format CSV hai", "aap 👍 react kar sakte hain", "Draft invoice banega, phir Send dabaiye", "Reply: message kijiye"} {
		if promptTalk(s) {
			t.Errorf("held a normal reply: %q", s)
		}
	}
}

func TestPromptTalkNeverSent(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
	project := filepath.Join(t.TempDir(), "proj")
	_ = os.MkdirAll(filepath.Join(project, "docs"), 0o755)
	_ = os.WriteFile(filepath.Join(project, SupportDoc), []byte("# Playbook\n"), 0o644)
	jid := "919000000001@s.whatsapp.net"
	if _, ok := usableReply("ANSWER\nREPLY: " + leakedReply); ok {
		t.Error("the free model's reply was used")
	}
	if campGuard(leakedReply, project) != promptTalkNote {
		t.Error("the campaign would send it")
	}
	// Claude keeps echoing them: asked twice, then a draft
	calls := filepath.Join(t.TempDir(), "calls")
	fake := filepath.Join(t.TempDir(), "claude")
	_ = os.WriteFile(fake, []byte("#!/bin/sh\necho x >> \""+calls+"\"\ncat <<'X'\nANSWER\nREPLY: "+leakedReply+"\nX\n"), 0o755)
	_ = SetLink(Link{JID: jid, Name: "Test", Project: project, Mode: "auto"})
	if err := SetAutoMode("on"); err != nil {
		t.Fatal(err)
	}
	r := &Runner{Log: func(string, ...any) {}, Claude: fake}
	d := Draft{ID: "a", JID: jid, Key: jid, Chat: "Test", Project: project, Message: "naam kya hai", At: time.Now(), State: "writing"}
	addDraft(d)
	r.writeDraft(d)
	got := ReadDrafts()[0]
	b, _ := os.ReadFile(calls)
	if n := strings.Count(string(b), "x"); got.State != "ready" || got.Note != promptTalkNote || n != 2 {
		t.Fatalf("state %q note %q, Claude asked %d times", got.State, got.Note, n)
	}
	if err := SendDraft("a", got.Reply); err == nil || !strings.Contains(err.Error(), "instructions") {
		t.Fatalf("sent by hand with them: %v", err)
	}
}
