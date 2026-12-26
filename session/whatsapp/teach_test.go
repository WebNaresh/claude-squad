package whatsapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTeachReachesEveryReply(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	os.MkdirAll(Dir(), 0o700)
	root := t.TempDir()
	mk := func(name, jid string) string {
		p := filepath.Join(root, name)
		os.MkdirAll(filepath.Dir(filepath.Join(p, SupportDoc)), 0o755)
		os.WriteFile(filepath.Join(p, SupportDoc), []byte("Rooms: Settings → Add Room"), 0o644)
		_ = SetLink(Link{JID: jid, Name: name, Project: p, Mode: "auto"})
		return p
	}
	lib, tax := mk("library", "1@s.whatsapp.net"), mk("tax", "2@s.whatsapp.net")
	CacheSave(lib, "naya room kaise banau branch mein", "Settings → Add Room", "ANSWER", true)
	if r, _ := CacheLookup(lib, "naya room kaise banau branch mein"); r == "" {
		t.Fatal("no saved answer")
	}
	if err := Teach("reply in Marathi", "Library"); err != nil {
		t.Fatal(err)
	}
	if err := Teach("always say ji", ""); err != nil {
		t.Fatal(err)
	}
	if p := quickPrompt(Draft{Project: lib, JID: "1", Message: "hi"}, 60000); !strings.Contains(p, "reply in Marathi") || !strings.Contains(p, "always say ji") {
		t.Error("a rule is missing from the prompt")
	}
	if p := playbookText(tax); strings.Contains(p, "Marathi") || !strings.Contains(p, "always say ji") {
		t.Error("one project's rule reached another, or the shared one is missing")
	}
	if r, _ := CacheLookup(lib, "naya room kaise banau branch mein"); r != "" {
		t.Error("an answer from before the rule was still served")
	}
	if SonnetExamples(lib, "", 5) == "" {
		t.Error("teaching a rule threw away the examples")
	}
	for _, bad := range []error{Teach("Always say JI", ""), Teach("say x", "nope"), Teach("lst", ""), Teach(" ", ""), Teach(strings.Repeat("a", 401), "")} {
		if bad == nil {
			t.Error("a bad rule was saved")
		}
	}
	if _, err := Unteach(1); err != nil || strings.Contains(playbookText(lib), "Marathi") {
		t.Errorf("rule not forgotten: %v", err)
	}
	if playbookText(filepath.Join(root, "none")) != "" {
		t.Error("a project without a playbook got one from the rules")
	}
}
