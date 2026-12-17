package whatsapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An owner imported from the database never chatted with us: the first
// message says who is writing (user, 2026-12-17: "sir 2 students add kiye
// the aapne ..." to a stranger read as mocking them).
func TestImportLeadGetsIntro(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CLAUDE_SQUAD_HOME", home)
	_ = os.MkdirAll(Dir(), 0o755)
	old := devFirstName
	devFirstName = func(string) string { return "Naresh" }
	defer func() { devFirstName = old }()

	dir := t.TempDir()
	got := filepath.Join(dir, "prompt")
	fake := filepath.Join(dir, "claude")
	_ = os.WriteFile(fake, []byte("#!/bin/sh\nprintf '%s' \"$*\" > "+got+"\necho SEND\necho 'REPLY: hi'\n"), 0o755)

	l := &CampLead{Key: "910000000001@s.whatsapp.net", Name: "Aspire", Project: dir, Source: "import",
		Note: "signed up for Abhyasika in Jun 2026 for their library \"Aspire Study Space\"; 2 members added"}
	if !l.needsIntro() {
		t.Fatal("a never-chatted import lead must need an intro")
	}
	if _, err := campaignWrite(fake, dir, l, ""); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(got)
	p := string(b)
	for _, want := range []string{"INTRODUCTION FIRST", "main Naresh", "Never point at how little they did"} {
		if !strings.Contains(p, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}

	// Once introduced (or for a sign-up, who already knows us): no intro.
	l.Intro = true
	if l.needsIntro() {
		t.Error("intro again after it was sent")
	}
	s := &CampLead{Key: l.Key, Project: dir, Source: "signup"}
	if s.needsIntro() {
		t.Error("a fresh sign-up got the import intro")
	}
}
