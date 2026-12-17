package whatsapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParsePeek(t *testing.T) {
	in := "cc_practice-stack  [busy]  🟢 update-ui-ux-here\n" +
		"    task:  [Image #1] update the ui ux here\n" +
		"    changed (uncommitted): apps/web/app/dashboard/invoices/_components/create-receipt-sheet.tsx\n" +
		"    ⚠ same file as another session: x\n" +
		"cc_practice-stack_i3689  [shell]  🟢 invoices-module-redesign-v5-#3689\n" +
		"    last:  continue\n"
	got := parsePeek(in)
	if w := got["cc_practice-stack"]; !strings.Contains(w, "task: [Image #1] update the ui ux here") || !strings.Contains(w, "create-receipt-sheet.tsx") || strings.Contains(w, "same file") {
		t.Fatalf("plain tile: %q", w)
	}
	if got["cc_practice-stack_i3689"] != "last: continue" {
		t.Fatalf("issue tile: %q", got["cc_practice-stack_i3689"])
	}
}

func TestTileSuffix(t *testing.T) {
	for s, want := range map[string]bool{"_i3689": true, "_2": true, "": false, "_x": false, "-web_i3": false} {
		if tileSuffixRe.MatchString(s) != want {
			t.Fatalf("%q", s)
		}
	}
}

// A work ask whose TELL names an open plain tile (not an issue tile) goes to
// that tile, never a new issue; in a draft-mode chat the draft carries it.
func TestWorkAskTellsPlainTile(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
	project := filepath.Join(t.TempDir(), "practice-stack")
	_ = os.MkdirAll(filepath.Join(project, "docs"), 0o700)
	_ = os.WriteFile(filepath.Join(project, SupportDoc), []byte("contacts: x\n"), 0o600)
	chat := "120363000000000001@g.us"
	_ = SetLink(Link{JID: chat, Name: "Kolte Group", Group: true, Project: project, Mode: "auto"})
	_ = SetAutoMode("on")
	sendText = func(Draft, string) (string, error) { return "S1", nil }
	openIssues = func(string) map[int]string { return nil }
	filed := 0
	fileIssue = func(string, string, string) (int, error) { filed++; return 9, nil }
	var told []string
	tellTile = func(tile, note string) error { told = append(told, tile); return nil }
	projectTiles = func(string) map[string]string { return map[string]string{"cc_practice-stack": "update-ui-ux-here"} }
	waitWhileTyping = func(string, time.Time) {}

	r := &Runner{Log: t.Logf}
	plan := "WORK\nREPLY: @Kolte receipt me narration aur edit kar rahe hain\nTITLE: Receipt narration and edit\nSUMMARY: x\nTELL: cc_practice-stack"
	d := Draft{ID: "k1", JID: chat, Key: chat, Chat: "Kolte Group", From: "Kolte", Message: "1. Narration 2. Edit receipt", Project: project, At: time.Now(), State: "writing"}
	addDraft(d)
	r.decide(d, parsePlan(plan))
	if filed != 0 || len(told) != 1 || told[0] != "cc_practice-stack" {
		t.Fatalf("filed %d, told %v", filed, told)
	}

	// Draft-mode chat: the draft remembers the tile, and says Enter tells it.
	_ = SetLink(Link{JID: chat, Name: "Kolte Group", Group: true, Project: project, Mode: "draft"})
	d2 := Draft{ID: "k2", JID: chat, Key: chat, Chat: "Kolte Group", From: "Kolte", Message: "edit receipt", Project: project, At: time.Now(), State: "writing"}
	addDraft(d2)
	r.decide(d2, parsePlan(plan))
	for _, x := range ReadDrafts() {
		if x.ID == "k2" && (x.Tell != "cc_practice-stack" || !strings.Contains(x.Note, "Enter tells cc_practice-stack")) {
			t.Fatalf("draft %+v", x)
		}
	}
}

// matchTile keeps only a name that is one of the project's open tiles.
func TestMatchTileValidates(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
	dir := t.TempDir()
	fake := filepath.Join(dir, "claude")
	projectTiles = func(string) map[string]string { return map[string]string{"cc_practice-stack": "update-ui-ux-here"} }
	d := Draft{Chat: "Kolte", Project: dir}
	p := replyPlan{Kind: "WORK", Title: "Receipt edit", Summary: "edit a receipt after it is made"}
	for out, want := range map[string]string{"cc_practice-stack\n": "cc_practice-stack", "`cc_practice-stack`": "cc_practice-stack", "NONE": "", "cc_other_i1": "", "sir ye lo token": ""} {
		_ = os.WriteFile(fake, []byte("#!/bin/sh\nprintf '%s' '"+out+"'\n"), 0o700)
		if got := matchTile(fake, d, p); got != want {
			t.Fatalf("%q → %q, want %q", out, got, want)
		}
	}
}

func TestRedactSecrets(t *testing.T) {
	if got := redactSecrets("key sk_live_abc123 and ghp_abcdefghijklmnopqrstuvwx1234"); strings.Contains(got, "sk_live") || strings.Contains(got, "ghp_") {
		t.Fatal(got)
	}
}
