package whatsapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWillCheckLine(t *testing.T) {
	for text, want := range map[string]bool{
		"check karto sir":                    true,
		"check karto sir, screenshot pathva": true,
		"payment ka hot nahi te baghto sir":  true,
		"check karke batata hun sir":         true,
		"चेक करतो सर":                        true,
		"check kara jal ase":                 false, // asks them to check
		"sir, check kiya: ho jata hai":       false, // a result
		"settings madhe ja sir":              false,
		"karun deto sir, zala ki sangto":     false, // a work ask's reply
		"1. Settings > Plans open kara\n2. Add Plan var tap kara\n3. fee taka ani save kara, baki check karke sangto": false,
	} {
		if willCheckLine(text) != want {
			t.Errorf("willCheckLine(%q) != %v", text, want)
		}
	}
}

// Afroz's chat of 2026-12-31: six "check karto" in one day.
func TestWillCheckOnce(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
	key := "917000000001@s.whatsapp.net"
	at := func(hms string) time.Time {
		x, err := time.ParseInLocation("2006-01-02 15:04:05", "2026-12-31 "+hms, time.Local)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	n := 0
	add := func(hms, text string, byCS bool, tile string) {
		n++
		storeMessages(key, Record{ID: "m" + string(rune('a'+n)), At: at(hms), FromMe: true, Text: text, ByCS: byCS, Tile: tile})
	}
	try := func(hms, text string, sends, alert bool) {
		t.Helper()
		why, waiting := willCheckHeld(key, "", text, at(hms))
		if (why == "") != sends || waiting != alert {
			t.Errorf("%s %q: why=%q waiting=%v", hms, text, why, waiting)
		}
		if why == "" {
			add(hms, text, true, "")
		}
	}
	add("11:48:04", "549 wala subscribe kara", false, "")
	try("12:23:30", "check karto sir, screenshot pathva", true, false)
	add("12:24:11", "[photo]", false, "")
	try("12:26:26", "check karto sir", false, false) // the developer is typing there
	add("13:03:47", "Member already aahe asa message", true, "cc_abhyaiska_3")
	try("14:46:15", "check karto sir, screenshot pathva", true, false) // a new problem
	try("14:53:28", "check karto sir", false, true)
	try("15:04:17", "check karto sir", false, true)
	try("15:04:18", "billing madhe ja sir", true, false) // a real answer still goes
	add("15:05:22", "ekda hi link try kara bar", false, "")
	try("15:06:28", "check karto sir", false, false)
}

// Through decide: the repeat is held and the developer told; a work ask is
// still filed, only its line is held.
func TestWillCheckHeldInDecide(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
	project := filepath.Join(t.TempDir(), "abhyaiska")
	_ = os.MkdirAll(filepath.Join(project, "docs"), 0o700)
	_ = os.WriteFile(filepath.Join(project, SupportDoc), []byte("# Support\n"), 0o600)
	key := "917000000001@s.whatsapp.net"
	_ = SetLink(Link{JID: key, Name: "Test", Project: project, Mode: "auto"})
	_ = SetAutoMode("on")

	oldSend, oldFile, oldTiles, oldQuiet := sendText, fileIssue, projectTiles, autoQuiet
	defer func() { sendText, fileIssue, projectTiles, autoQuiet = oldSend, oldFile, oldTiles, oldQuiet }()
	autoQuiet = 0
	sent, filed := 0, 0
	sendText = func(Draft, string) (string, error) { sent++; return "S", nil }
	fileIssue = func(string, string, string) (int, error) { filed++; return 88, nil }
	projectTiles = func(string) map[string]string { return nil }

	storeMessages(key, Record{ID: "old", At: time.Now().Add(-20 * time.Minute), FromMe: true, ByCS: true, Text: "check karto sir"})
	alerts := []string{}
	r := &Runner{Log: t.Logf, Alert: func(s string) { alerts = append(alerts, s) }}
	run := func(id string, p replyPlan) Draft {
		d := Draft{ID: id, JID: key, Key: key, Chat: "Test", Message: "same problem", Project: project, At: time.Now(), State: "writing"}
		addDraft(d)
		r.decide(d, p)
		for _, x := range ReadDrafts() {
			if x.ID == id {
				return x
			}
		}
		return Draft{}
	}
	// the first one goes out, and the developer is told: nothing else checks it
	first := "917000000009@s.whatsapp.net"
	_ = SetLink(Link{JID: first, Name: "First", Project: project, Mode: "auto"})
	fd := Draft{ID: "f1", JID: first, Key: first, Chat: "First", Message: "payment hot nahi", Project: project, At: time.Now(), State: "writing"}
	addDraft(fd)
	r.decide(fd, replyPlan{Kind: "DRAFT", Text: "payment ka hot nahi te check karun sangto sir"})
	if sent != 1 || len(alerts) != 1 || !strings.Contains(alerts[0], "was told you'll check") {
		t.Errorf("first: sent=%d alerts=%v", sent, alerts)
	}
	sent, alerts = 0, nil

	d := run("d1", replyPlan{Kind: "DRAFT", Text: "check karto sir"})
	if d.State != "ready" || !strings.Contains(d.Note, "already told them") || sent != 0 || len(alerts) != 1 {
		t.Errorf("repeat: %+v sent=%d alerts=%v", d, sent, alerts)
	}
	d = run("d1b", replyPlan{Kind: "DRAFT", Text: "payment cha issue pahila ahe sir, tyavar kaam chalu ahe, zala ki sangto"})
	if d.State != "ready" || !strings.Contains(d.Note, "nothing shows that") || sent != 0 || len(alerts) != 2 {
		t.Errorf("made-up progress: %+v sent=%d alerts=%v", d, sent, alerts)
	}
	d = run("d2", replyPlan{Kind: "WORK", Text: "check karto sir", Title: "Payment fails", Summary: "x"})
	if d.State != "ready" || d.Issue != 88 || filed != 1 || sent != 0 {
		t.Errorf("work: %+v filed=%d sent=%d", d, filed, sent)
	}
	r.remindWaiting(time.Now().Add(14 * time.Minute))
	if len(alerts) != 3 {
		t.Errorf("reminded too early: %v", alerts)
	}
	r.remindWaiting(time.Now().Add(16 * time.Minute))
	r.remindWaiting(time.Now().Add(17 * time.Minute))
	if len(alerts) != 4 { // three held replies in one chat: one reminder, once
		t.Errorf("reminders: %v", alerts)
	}
	d = run("d3", replyPlan{Kind: "ANSWER", Text: "billing madhe ja sir"})
	if d.State != "auto" || sent != 1 {
		t.Errorf("real answer: %+v sent=%d", d, sent)
	}
}

func TestMadeUpClaims(t *testing.T) {
	for text, want := range map[string]bool{
		"payment cha photo baghitla sir, autopay baddal kay dista te sanga": true,
		"screenshot dekha sir":                   true,
		"tyavar kaam chalu ahe sir":              true,
		"kay issue yetoy sir, screenshot pathva": false,
		"screenshot dekhao sir":                  false,
		"zala ki sanga sir":                      false,
		"ho gaya to batao sir":                   false,
		"kaam chalu ahe ka sir":                  false,
		"photo parat pathva sir":                 false,
		"ata dashboard var kay dista ahe sir":    false,
	} {
		if madeUpClaim(text) != want {
			t.Errorf("%q != %v", text, want)
		}
	}
}

// Someone else in the group, and a question after the code check answered,
// are not repeats.
func TestWillCheckNotARepeat(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
	now := time.Now()
	group, one := "1203630@g.us", "917000000002@s.whatsapp.net"
	addDraft(Draft{ID: "a", JID: group, Key: group, From: "Amit", State: "auto", SentID: "s1", At: now})
	storeMessages(group, Record{ID: "s1", At: now.Add(-time.Hour), FromMe: true, ByCS: true, Text: "@111 check karke batata hun sir"})
	if why, _ := willCheckHeld(group, "Ravi", "@Ravi check karke batata hun sir", now); why != "" {
		t.Errorf("other person held: %s", why)
	}
	if why, _ := willCheckHeld(group, "Amit", "@Amit check karke batata hun sir", now); why == "" {
		t.Error("same person not held")
	}
	storeMessages(one, Record{ID: "s2", At: now.Add(-2 * time.Hour), FromMe: true, ByCS: true, Text: "check karke batata hun sir"})
	if why, _ := willCheckHeld(one, "", "check karke batata hun sir", now); why == "" {
		t.Error("repeat not held")
	}
	addDraft(Draft{ID: "b-check", JID: one, Key: one, State: "auto", SentID: "s3", At: now})
	storeMessages(one, Record{ID: "s3", At: now.Add(-time.Hour), FromMe: true, ByCS: true, Text: "sir, check kiya: ho jata hai"})
	if why, _ := willCheckHeld(one, "", "check karke batata hun sir", now); why != "" {
		t.Errorf("held after the code check answered: %s", why)
	}
}

// Held while you were typing there: no notification at once, a reminder
// later. A held repeat still gets its code check, whose answer clears it.
func TestHeldIsNeverForgotten(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
	project := filepath.Join(t.TempDir(), "p")
	_ = os.MkdirAll(filepath.Join(project, "docs"), 0o700)
	_ = os.WriteFile(filepath.Join(project, SupportDoc), []byte("# Support\n"), 0o600)
	oldSend, oldCheck, oldPause := sendText, runCodeCheckFn, humanPauseOff
	defer func() { sendText, runCodeCheckFn, humanPauseOff = oldSend, oldCheck, oldPause }()
	humanPauseOff = true
	sendText = func(Draft, string) (string, error) { return "S9", nil }
	runCodeCheckFn = func(string, Draft, string) (string, error) {
		return "SURE\nREPLY: sir, check kiya: ho jata hai\nFACT: none", nil
	}
	_ = SetAutoMode("on")
	alerts := make(chan string, 9)
	r := &Runner{Log: t.Logf, Alert: func(s string) { alerts <- s }}
	run := func(id, key, text string) {
		_ = SetLink(Link{JID: key, Name: id, Project: project, Mode: "auto"})
		d := Draft{ID: id, JID: key, Key: key, Chat: id, Message: "face hai kya", Project: project, At: time.Now(), State: "writing"}
		addDraft(d)
		r.decide(d, replyPlan{Kind: "DRAFT", Text: text})
	}
	a, b := "917000000003@s.whatsapp.net", "917000000004@s.whatsapp.net"
	storeMessages(a, Record{ID: "x", At: time.Now().Add(-5 * time.Minute), FromMe: true, Text: "ekda try kara"})
	run("typing", a, "check karto sir")
	if len(alerts) != 0 {
		t.Error("notified while you were in the chat")
	}
	r.remindWaiting(time.Now().Add(16 * time.Minute))
	if len(alerts) != 1 {
		t.Errorf("no reminder after you left: %d", len(alerts))
	}
	storeMessages(b, Record{ID: "y", At: time.Now().Add(-time.Hour), FromMe: true, ByCS: true, Text: "check karke batata hun sir"})
	run("repeat", b, "face ka check karke batata hun sir")
	for i := 0; i < 200; i++ {
		for _, d := range ReadDrafts() {
			if d.ID == "repeat" && d.State == "dropped" {
				return
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Errorf("held draft not cleared by the code check: %+v", ReadDrafts())
}

func TestCodeCanTell(t *testing.T) {
	reply := "check karun sangto sir"
	for msg, want := range map[string]bool{
		"parents la attendance SMS jato ka": true,
		"Payment hot nahiye":                false,
		"ही autopay system kadh":            false,
	} {
		if codeCanTell(Draft{Message: msg}, reply) != want {
			t.Errorf("%q != %v", msg, want)
		}
	}
}
