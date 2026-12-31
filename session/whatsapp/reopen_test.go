package whatsapp

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Mosam ji (2026-12-15 21:10) answered questions cc_abhyaiska_3 asked; the
// tile was closed. The runner reopens that conversation and types the reply
// note into the new tile instead of drafting it.
func TestReplyReopensClosedTile(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
	chat, dir := "919173276527@s.whatsapp.net", t.TempDir()
	logSent(SentEntry{At: time.Now().Add(-27 * time.Hour), Chat: chat, Name: "Mosam", Kind: "message", Text: "Do cheez bata dijiye", Tile: "cc_abhyaiska_3", Session: "sess-1", Dir: dir})
	updateWatches(func(m map[string]Watch) {
		m[wkey(chat, "cc_abhyaiska_3")] = Watch{Chat: chat, Tile: "cc_abhyaiska_3", Dir: dir, Name: "Mosam", Sent: time.Now().Add(-2 * time.Hour)}
	})
	storeMessages(chat, Record{ID: "ABC123DEF", At: time.Now(), From: "Mosam", Text: "10 minute, alert bhi", For: "cc_abhyaiska_3"})
	var typed []string
	oldType, oldReopen, oldWait := typeInto, ReopenTile, waitReady
	typeInto = func(tile, text string) error {
		if tile == "cc_abhyaiska_3" {
			return fmt.Errorf("no tile")
		}
		typed = append(typed, tile)
		return nil
	}
	var gotID, gotDir string
	ReopenTile = func(d, id, old string) (string, bool, error) {
		gotDir, gotID = d, id
		return "cc_abhyaiska_4", false, nil
	}
	waitReady = func(string, time.Duration) {}
	t.Cleanup(func() { typeInto, ReopenTile, waitReady = oldType, oldReopen, oldWait })
	(&Runner{Log: func(string, ...any) {}}).deliverReplies(chat, "cc_abhyaiska_3")
	if gotID != "sess-1" || gotDir != dir {
		t.Errorf("reopened %q in %q", gotID, gotDir)
	}
	if len(typed) != 1 || typed[0] != "cc_abhyaiska_4" {
		t.Errorf("typed into %v", typed)
	}
	if _, ok := getWatch(chat, "cc_abhyaiska_4"); !ok {
		t.Error("watch not moved to the reopened tile")
	}
	for _, d := range ReadDrafts() {
		if d.JID == chat {
			t.Errorf("no draft expected, got %+v", d)
		}
	}
}

// Prajakta (2026-12-26 22:39) answered a Drive link the user had sent by hand;
// cs reopened #3995, closed a minute before, because it had written there at
// 17:01. Only a reply to what a tile sent may reopen it.
func TestReplyToUserKeepsTileClosed(t *testing.T) {
	const direct, group = "918767019852@s.whatsapp.net", "120363000000000001@g.us"
	now := time.Now()
	tileSent := Record{ID: "TILE01", At: now.Add(-5 * time.Hour), FromMe: true, ByCS: true, Tile: "cc_ps_i3995", Text: "update live jhala ahe"}
	hand := Record{ID: "HAND01", At: now.Add(-8 * time.Minute), FromMe: true, Text: "https://drive.google.com/x"}
	reply := Record{ID: "REPLY1", At: now, From: "Prajakta", Text: "Ny open hot", For: "cc_ps_i3995"}
	quoting := reply
	quoting.ToTile = true
	tileAgain := Record{ID: "TILE02", At: now.Add(-time.Minute), FromMe: true, ByCS: true, Tile: "cc_ps_i3995", Text: "ata bagh"}
	for name, c := range map[string]struct {
		chat   string
		recs   []Record
		reopen bool
	}{
		"answers the user":            {direct, []Record{tileSent, hand, reply}, false},
		"answers the tile":            {direct, []Record{tileSent, reply}, true},
		"tile wrote after the user":   {direct, []Record{tileSent, hand, tileAgain, reply}, true},
		"quotes the tile's message":   {direct, []Record{tileSent, hand, quoting}, true},
		"group: user's message aside": {group, []Record{tileSent, hand, reply}, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
			_ = os.MkdirAll(Dir(), 0o700)
			dir := t.TempDir()
			// Three closed tiles wrote there today, as in the real chat: the
			// next one must not be reopened instead.
			updateWatches(func(m map[string]Watch) {
				for i, tile := range []string{"cc_ps_i3995", "cc_ps_i3979", "cc_glitchgrab_2"} {
					logSent(SentEntry{At: now.Add(-6 * time.Hour), Chat: c.chat, Kind: "message", Tile: tile, Session: "sess-" + tile, Dir: dir})
					// Sent = now for the first: adoptFromLog sets it so when it
					// picks a chat up again.
					m[wkey(c.chat, tile)] = Watch{Chat: c.chat, Tile: tile, Dir: dir, Sent: now.Add(-time.Duration(i) * time.Hour)}
				}
			})
			storeMessages(c.chat, c.recs...)
			var opened, typed []string
			oldType, oldReopen, oldWait := typeInto, ReopenTile, waitReady
			t.Cleanup(func() { typeInto, ReopenTile, waitReady = oldType, oldReopen, oldWait })
			typeInto = func(tile, _ string) error {
				if tile != "cc_new" {
					return fmt.Errorf("no tile")
				}
				typed = append(typed, tile)
				return nil
			}
			ReopenTile = func(_, id, _ string) (string, bool, error) { opened = append(opened, id); return "cc_new", false, nil }
			waitReady = func(string, time.Duration) {}
			r := &Runner{Log: func(string, ...any) {}}
			r.deliverReplies(c.chat, "cc_ps_i3995")
			r.deliverReplies(c.chat, "cc_ps_i3995") // and not on a later try
			if got := len(opened) == 1 && len(typed) == 1; got != c.reopen || (!c.reopen && len(opened) > 0) {
				t.Errorf("opened %v, typed %v, want reopen=%v", opened, typed, c.reopen)
			}
			if n := len(ReadDrafts()); n != 0 {
				t.Errorf("%d draft(s), want none", n)
			}
		})
	}
}

// The same, in a chat linked to a project: the tile stays closed, and the
// message still gets the draft it would get without the closed tile.
func TestReplyToUserInLinkedChatDrafts(t *testing.T) {
	const chat = "919173276527@s.whatsapp.net"
	for mode, want := range map[string]int{"draft": 1, "off": 0} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
			_ = os.MkdirAll(Dir(), 0o700)
			now := time.Now()
			_ = writeJSON(filepath.Join(Dir(), "links.json"), []Link{{JID: chat, Name: "Client", Project: "/linked", Mode: mode}})
			updateWatches(func(m map[string]Watch) {
				m[wkey(chat, "cc_old")] = Watch{Chat: chat, Tile: "cc_old", Dir: "/tile", Sent: now.Add(-time.Hour)}
			})
			storeMessages(chat,
				Record{ID: "HAND01", At: now.Add(-9 * time.Minute), FromMe: true, Text: "ok sir"},
				Record{ID: "REPLY1", At: now, From: "Client", Text: "internet gela tar?", For: "cc_old"})
			oldType, oldReopen, oldRetry := typeInto, ReopenTile, claudeRetry
			t.Cleanup(func() { typeInto, ReopenTile, claudeRetry = oldType, oldReopen, oldRetry })
			typeInto = func(string, string) error { return fmt.Errorf("no tile") }
			ReopenTile = func(string, string, string) (string, bool, error) { t.Error("reopened"); return "", false, nil }
			claudeRetry = nil
			(&Runner{Log: func(string, ...any) {}, Claude: "/nonexistent-claude"}).deliverReplies(chat, "cc_old")
			drafts := ReadDrafts()
			if len(drafts) != want || (want == 1 && drafts[0].Project != "/linked") {
				t.Errorf("drafts %+v, want %d for /linked", drafts, want)
			}
			// Let the draft's writer finish before the temp folder is removed.
			for i := 0; i < 100 && want == 1 && ReadDrafts()[0].State == "writing"; i++ {
				time.Sleep(50 * time.Millisecond)
			}
		})
	}
}

// A lead we were talking to signs up: the follow-up is due at once.
func TestSignupOfTalkingLead(t *testing.T) {
	project, _, now := campSetup(t)
	key := "918262900150@s.whatsapp.net"
	_ = changeCamp(func(s *campState) {
		s.Leads[key] = &CampLead{Key: key, Project: project, Step: 1, Talking: true, Nudges: 2, NextAt: now.AddDate(0, 0, 3)}
	})
	if err := EnrolSignup(project, "918262900150", "Ayush", "RK Library"); err != nil {
		t.Fatal(err)
	}
	l := readCamp().Leads[key]
	if l.NextAt.After(*now) || l.Nudges != 0 || !strings.Contains(l.Note, "signed up") || l.Source == "signup" {
		t.Errorf("lead %+v", l)
	}
}

func TestNudgeDue(t *testing.T) {
	now := time.Date(2026, 12, 15, 21, 50, 0, 0, ist)
	chat := func(gapReply, sinceReply time.Duration, extra ...Record) []Record {
		them := now.Add(-sinceReply - gapReply)
		recs := []Record{{ID: "a", At: them, Text: "Approx 200"}, {ID: "b", At: them.Add(gapReply), FromMe: true, Text: "sir 200 seats tak ₹549 mahina"}}
		return append(recs, extra...)
	}
	if !nudgeDue(chat(time.Minute, 8*time.Minute), now) {
		t.Error("quiet 8 min after a live exchange: want ?")
	}
	if nudgeDue(chat(time.Minute, 3*time.Minute), now) {
		t.Error("only 3 min: too early")
	}
	if nudgeDue(chat(time.Minute, 45*time.Minute), now) {
		t.Error("45 min: campaign follow-up's job")
	}
	if nudgeDue(chat(time.Minute, 8*time.Minute, Record{ID: "c", At: now.Add(-7 * time.Minute), FromMe: true, Text: "?"}), now) {
		t.Error("already nudged")
	}
	if nudgeDue(chat(2*time.Hour, 8*time.Minute), now) {
		t.Error("they were not live (2 h before our reply)")
	}
}

func TestReplyHours(t *testing.T) {
	alwaysDay = false
	defer func() { alwaysDay = true }()
	for h, want := range map[int]bool{7: false, 9: false, 10: true, 21: true, 22: false, 23: false, 2: false} {
		if got := replyHours(time.Date(2026, 12, 15, h, 30, 0, 0, ist)); got != want {
			t.Errorf("%d:30 = %v", h, got)
		}
	}
}

func TestMorningAnswers(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
	now := time.Now()
	addDraft(Draft{ID: "n1", Key: "91777@s.whatsapp.net", At: now.Add(-6 * time.Hour), State: "night"})
	addDraft(Draft{ID: "n2", Key: "91777@s.whatsapp.net", At: now.Add(-5 * time.Hour), State: "night"})
	var asked []string
	old := answerAgainFn
	answerAgainFn = func(_ *Runner, key string) { asked = append(asked, key) }
	t.Cleanup(func() { answerAgainFn = old })
	(&Runner{}).morningAnswers(now)
	if len(asked) != 1 {
		t.Errorf("asked %v, want the chat once", asked)
	}
	for _, d := range ReadDrafts() {
		if d.State == "night" {
			t.Errorf("%s still night", d.ID)
		}
	}
}

// "We will use ur software after one year, close this lead for now": the
// reply's FOLLOWUP line sets the lead's next follow-up to that date.
func TestScheduleLater(t *testing.T) {
	project, _, now := campSetup(t)
	key := "918237383964@s.whatsapp.net"
	_ = changeCamp(func(s *campState) {
		s.Leads[key] = &CampLead{Key: key, Project: project, Step: 1, Talking: true, NextAt: now.AddDate(0, 0, 2)}
	})
	p := parsePlan("ANSWER\nREPLY: theek hai sir, plan kab khatam hoga?\nFOLLOWUP: 2027-11-30")
	if p.FollowUp.IsZero() {
		t.Fatal("FOLLOWUP not parsed")
	}
	if got := scheduleLater(key, p.FollowUp, "after one year"); got != "30 Nov 2027" {
		t.Errorf("saved %q", got)
	}
	if l := readCamp().Leads[key]; l.NextAt.Year() != 2027 || !strings.Contains(l.Note, "later:") {
		t.Errorf("lead %+v", l)
	}
	if scheduleLater(key, now.AddDate(-1, 0, 0), "x") != "" {
		t.Error("a past date must be ignored")
	}
}

// The chat going quiet after "later" must not pull the follow-up back to a
// 2-day nudge (Abhishek Jagtap: saved 15 Nov 2027, then next_at 17 Dec 2026).
// A new message from them after the later clears it.
func TestLaterSurvivesQuiet(t *testing.T) {
	project, _, now := campSetup(t)
	key := "918237383964@s.whatsapp.net"
	sentAt := now.Add(-2 * time.Hour)
	_ = changeCamp(func(s *campState) {
		s.Leads[key] = &CampLead{Key: key, Project: project, Step: 1, Talking: true, NextAt: now.AddDate(0, 0, 2),
			Sent: []CampMsg{{Step: 1, At: sentAt, Text: "kitni seats hain sir", Reply: true}}}
	})
	storeMessages(key, Record{ID: "a", At: sentAt.Add(time.Minute), Text: "use ur software after one year, close this lead"})
	later := time.Date(2027, 11, 15, 11, 0, 0, 0, ist)
	if scheduleLater(key, later, "after one year") == "" {
		t.Fatal("not saved")
	}
	storeMessages(key, Record{ID: "b", At: now.Add(5 * time.Minute), FromMe: true, Text: "done thanks sir"})
	*now = now.Add(10 * time.Minute)
	settleCampaign()
	if l := readCamp().Leads[key]; !l.NextAt.Equal(later) {
		t.Fatalf("quiet chat moved the later date to %v", l.NextAt)
	}
	*now = now.Add(2 * time.Hour)
	storeMessages(key, Record{ID: "c", At: *now, Text: "sir abhi demo chahiye"})
	settleCampaign()
	if l := readCamp().Leads[key]; !l.LaterAt.IsZero() || l.NextAt.Year() != 2026 {
		t.Errorf("a new message must clear the later date: %+v", l)
	}
}

// The log says what happened: a conversation already open in another tile
// (#4237, 2026-12-30) was not "reopened".
func TestReplyToOpenConversationSaysSo(t *testing.T) {
	const chat = "919173276527@s.whatsapp.net"
	for wasOpen, want := range map[bool]string{true: "already open as cc_web", false: "reopened as cc_web"} {
		t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
		_ = os.MkdirAll(Dir(), 0o700)
		dir := t.TempDir()
		logSent(SentEntry{At: time.Now().Add(-3 * time.Hour), Chat: chat, Kind: "message", Tile: "cc_ps_3", Session: "sess-1", Dir: dir})
		updateWatches(func(m map[string]Watch) {
			m[wkey(chat, "cc_ps_3")] = Watch{Chat: chat, Tile: "cc_ps_3", Dir: dir, Sent: time.Now().Add(-2 * time.Hour)}
		})
		storeMessages(chat, Record{ID: "ABC123DEF", At: time.Now(), From: "Pradip", Text: "video sent", For: "cc_ps_3"})
		oldType, oldReopen, oldWait := typeInto, ReopenTile, waitReady
		typeInto = func(tile, _ string) error {
			if tile != "cc_web" {
				return fmt.Errorf("no tile")
			}
			return nil
		}
		ReopenTile = func(string, string, string) (string, bool, error) { return "cc_web", wasOpen, nil }
		waitReady = func(string, time.Duration) {}
		var lines []string
		(&Runner{Log: func(f string, a ...any) { lines = append(lines, fmt.Sprintf(f, a...)) }}).deliverReplies(chat, "cc_ps_3")
		typeInto, ReopenTile, waitReady = oldType, oldReopen, oldWait
		if got := strings.Join(lines, "\n"); !strings.Contains(got, want) {
			t.Errorf("wasOpen=%v: log %q lacks %q", wasOpen, got, want)
		}
		if live, _ := os.ReadFile(filepath.Join(Dir(), "live.log")); strings.Contains(string(live), "was closed: reopened") == wasOpen {
			t.Errorf("wasOpen=%v: live feed says %q", wasOpen, live)
		}
	}
}
