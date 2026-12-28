package whatsapp

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

const sagar = "919999900000@s.whatsapp.net"

func watchHome(t *testing.T) {
	t.Helper()
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
}

// The user's own later phone messages stop a send once; reading the chat
// clears them. A chat already ending in them doesn't block a new watch.
func TestReadClearsOwnPhoneMessages(t *testing.T) {
	watchHome(t)
	now := time.Now()
	storeMessages(sagar,
		Record{ID: "a", At: now.Add(-48 * time.Hour), From: "Sushant", Text: "ok"},
		Record{ID: "b", At: now.Add(-24 * time.Hour), From: "me", FromMe: true, Text: "call me"})
	WatchChat("cc_ab", "/r", sagar, "Sushant")
	if n := len(Unseen("cc_ab", sagar)); n != 0 {
		t.Fatalf("messages from before the watch block it: %d", n)
	}
	storeMessages(sagar, Record{ID: "c", At: now.Add(time.Second), From: "me", FromMe: true, Text: "tomorrow?"})
	if n := len(Unseen("cc_ab", sagar)); n != 1 {
		t.Fatalf("own new message: unseen = %d, want 1", n)
	}
	MarkSeen("cc_ab", sagar)
	if n := len(Unseen("cc_ab", sagar)); n != 0 {
		t.Fatalf("still unseen after read: %d", n)
	}
	storeMessages(sagar, Record{ID: "d", At: now.Add(2 * time.Second), From: "Sushant", Text: "yes"})
	if n := len(Unseen("cc_ab", sagar)); n != 1 {
		t.Fatalf("their answer after the read: unseen = %d, want 1", n)
	}
}

// They wrote a moment before our message, and it reached cs after ours was
// stored: still theirs to answer, not "seen" because our own is newer.
func TestCrossingMessageIsNotSeen(t *testing.T) {
	watchHome(t)
	now := time.Now()
	storeMessages(sagar, Record{ID: "a", At: now, From: "me", FromMe: true, ByCS: true, Text: "hello"})
	watchSent("cc_ab", "/r", sagar, "Sagar", nil)
	storeMessages(sagar, Record{ID: "b", At: now.Add(-2 * time.Second), From: "Sagar", Text: "wait"})
	// deliverReplies skips what is older than Seen
	if w, _ := getWatch(sagar, "cc_ab"); !now.Add(-2 * time.Second).After(w.Seen) {
		t.Fatalf("our own message counts as seen: %s", w.Seen)
	}
}

// A tile sends; the person answers twice. Unseen lists both until the tile
// reads the chat, so a draft written before the second one isn't sent.
func TestUnseenAfterSend(t *testing.T) {
	watchHome(t)
	now := time.Now()
	storeMessages(sagar, Record{ID: "a", At: now.Add(-time.Hour), From: "Sagar", Text: "old"})
	watchSent("cc_ps_3", "/repo", sagar, "Sagar", nil)
	if n := len(Unseen("cc_ps_3", sagar)); n != 0 {
		t.Fatalf("old message counted as new: %d", n)
	}
	storeMessages(sagar,
		Record{ID: "b", At: now.Add(time.Second), From: "Sagar", Text: "Its sorted now"},
		Record{ID: "c", At: now.Add(5 * time.Second), From: "Sagar", Text: "Kal afternoon me it started working agn"})
	if n := len(Unseen("cc_ps_3", sagar)); n != 2 {
		t.Fatalf("unseen = %d, want 2", n)
	}
	if n := len(Unseen("cc_other", sagar)); n != 0 {
		t.Fatalf("another tile is not guarded: %d", n)
	}
	MarkSeen("cc_ps_3", sagar)
	if n := len(Unseen("cc_ps_3", sagar)); n != 0 {
		t.Fatalf("after read: %d", n)
	}
}

// Both messages reach the tile in one note; a closed tile gets a draft.
func TestDeliverReplies(t *testing.T) {
	watchHome(t)
	watchSent("cc_ps_3", "/repo", sagar, "Xlrate", nil)
	now := time.Now()
	storeMessages(sagar,
		Record{ID: "b", At: now.Add(time.Second), From: "Sagar", Text: "Its sorted now"},
		Record{ID: "c", At: now.Add(2 * time.Second), From: "Sagar", Text: "Kal afternoon me"})
	setRecordFor(sagar, "b", "cc_ps_3", false)
	setRecordFor(sagar, "c", "cc_ps_3", false)
	var got []string
	old := typeInto
	defer func() { typeInto = old }()
	typeInto = func(tile, text string) error { got = append(got, tile+"|"+text); return nil }
	r := &Runner{Log: func(string, ...any) {}}
	r.deliverReplies(sagar, "cc_ps_3")
	if len(got) != 1 || !strings.Contains(got[0], "cc_ps_3|") || !strings.Contains(got[0], "2 new message(s)") || !strings.Contains(got[0], "cs whatsapp read "+sagar+" ") {
		t.Fatalf("note = %q", got)
	}
	// The sender's words never go into the prompt (prompt injection).
	if strings.Contains(got[0], "Its sorted now") {
		t.Fatalf("message text pasted into the tile: %q", got[0])
	}
	r.deliverReplies(sagar, "cc_ps_3") // nothing new: no second note
	if len(got) != 1 {
		t.Fatalf("delivered twice")
	}
	storeMessages(sagar, Record{ID: "d", At: now.Add(3 * time.Second), From: "Sagar", Text: "thanks", For: "cc_ps_3"})
	typeInto = func(string, string) error { return errors.New("no tile") }
	r.Claude = "/nonexistent-claude"
	oldRetry := claudeRetry
	claudeRetry = nil
	defer func() { claudeRetry = oldRetry }()
	r.deliverReplies(sagar, "cc_ps_3")
	found := false
	for _, d := range ReadDrafts() {
		if d.ID == "d" && d.Project == "/repo" {
			found = true
		}
	}
	if !found {
		t.Fatalf("closed tile: no draft in the WhatsApp window")
	}
	// Let the draft's writer finish before the temp folder is removed.
	for i := 0; i < 100; i++ {
		done := true
		for _, d := range ReadDrafts() {
			if d.ID == "d" && d.State == "writing" {
				done = false
			}
		}
		if done {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestUnwatch(t *testing.T) {
	watchHome(t)
	watchSent("cc_a", "/r", sagar, "Sagar", nil)
	watchSent("cc_a", "/r", "120@g.us", "Group", nil)
	watchSent("cc_b", "/r", "919000000000@s.whatsapp.net", "Other", nil)
	if n := Unwatch(sagar, ""); n != 1 {
		t.Fatalf("unwatch chat = %d", n)
	}
	if n := Unwatch("", "cc_a"); n != 1 {
		t.Fatalf("unwatch tile = %d", n)
	}
	if len(ReadWatches()) != 1 {
		t.Fatalf("left %v", ReadWatches())
	}
}

// A chat name set by group members never reaches the command line.
func TestReplyNoteHasNoName(t *testing.T) {
	watchHome(t)
	evil := "120363000000000001@g.us"
	watchSent("cc_ps_3", "/repo", evil, "x$(touch /tmp/pwn)`id`", nil)
	storeMessages(evil, Record{ID: "z", At: time.Now().Add(time.Second), From: "A", Text: "hi", For: "cc_ps_3"})
	var got string
	old := typeInto
	defer func() { typeInto = old }()
	typeInto = func(_, text string) error { got = text; return nil }
	(&Runner{Log: func(string, ...any) {}}).deliverReplies(evil, "cc_ps_3")
	if strings.ContainsAny(got, "$`") || !strings.Contains(got, evil) {
		t.Fatalf("note = %q", got)
	}
	if safeJID.MatchString("1@g.us;rm -rf ~") {
		t.Fatal("unsafe id accepted")
	}
}

// The user answers from the phone while the tile drafts: the tile is told
// to drop it, and a send of the old draft is refused.
func TestUserRepliedByHand(t *testing.T) {
	watchHome(t)
	watchSent("cc_ps", "/r", sagar, "Rajan", nil)
	now := time.Now()
	storeMessages(sagar, Record{ID: "q", At: now.Add(time.Second), From: "Rajan", Text: "Which AI?", For: "cc_ps"})
	var notes []string
	old := typeInto
	defer func() { typeInto = old }()
	typeInto = func(_, text string) error { notes = append(notes, text); return nil }
	r := &Runner{Log: func(string, ...any) {}}
	r.deliverReplies(sagar, "cc_ps") // tile alerted, drafting
	MarkSeen("cc_ps", sagar)
	mine := Record{ID: "m", At: now.Add(2 * time.Second), From: "me", FromMe: true, Text: "i builded one for me sir"}
	storeMessages(sagar, mine)
	if n := len(Unseen("cc_ps", sagar)); n != 1 {
		t.Fatalf("own phone reply not unseen: %d", n)
	}
	r.userReplied(sagar, Record{}, mine.At)
	if len(notes) != 2 || !strings.Contains(notes[1], "replied") || !strings.Contains(notes[1], "Drop any draft") {
		t.Fatalf("notes = %q", notes)
	}
	// A message sent through cs is not "the user replied".
	storeMessages(sagar, Record{ID: "c", At: now.Add(3 * time.Second), From: "me", FromMe: true, Text: "x", ByCS: true})
	if !sentByCS(sagar, "c") || sentByCS(sagar, "m") {
		t.Fatal("ByCS mixed up")
	}
}

func TestDropDraftsAnsweredByUser(t *testing.T) {
	watchHome(t)
	addDraft(Draft{ID: "d1", JID: sagar, State: "ready", Reply: "x"})
	addDraft(Draft{ID: "d2", JID: "919000000000@s.whatsapp.net", State: "ready"})
	if n := dropDraftsAnsweredByUser(sagar, nil); n != 1 {
		t.Fatalf("dropped %d", n)
	}
	for _, d := range ReadDrafts() {
		if (d.ID == "d1") != (d.State == "dropped") {
			t.Fatalf("draft %s state %s", d.ID, d.State)
		}
	}
}

func TestWatchChatGroupAll(t *testing.T) {
	watchHome(t)
	g := "120363000000000002@g.us"
	storeMessages(g, Record{ID: "old", At: time.Now().Add(-time.Minute), From: "Siddhi", Text: "before"})
	WatchChat("cc_blog", "/r", g, "PracticeStacks Marketing")
	w, _ := getWatch(g, "cc_blog")
	if !w.All || w.Tile != "cc_blog" || len(Unseen("cc_blog", g)) != 0 {
		t.Fatalf("watch = %+v", w)
	}
}

// Three tiles in one group: each message goes to one tile only.
func TestRouteOneTile(t *testing.T) {
	now := time.Now()
	ws := []Watch{ // most recent sender first
		{Chat: "g", Tile: "billing", Sent: now},
		{Chat: "g", Tile: "blog", Sent: now.Add(-time.Minute), Tagged: []string{"111"}},
		{Chat: "g", Tile: "demo", Sent: now.Add(-2 * time.Minute)},
	}
	cases := []struct {
		name    string
		quoted  Record
		sender  string
		forUser bool
		want    string
	}{
		{"quotes demo's message", Record{ByCS: true, Tile: "demo"}, "999", false, "demo"},
		{"from someone blog tagged", Record{}, "111", false, "blog"},
		{"tags the user, no quote", Record{}, "999", true, "billing"},
		{"group chatter for nobody", Record{}, "999", false, ""},
	}
	for _, c := range cases {
		if got := route(ws, c.quoted, []string{c.sender}, c.forUser, true); got != c.want {
			t.Errorf("%s: got %q want %q", c.name, got, c.want)
		}
	}
	// Two tiles follow the same chat: both watches are kept.
	watchHome(t)
	watchSent("billing", "/r", "120@g.us", "Team", nil)
	watchSent("blog", "/r", "120@g.us", "Team", nil)
	if n := len(WatchesOf("120@g.us")); n != 2 {
		t.Fatalf("watches = %d, want 2", n)
	}
}

// A reply days later, no tile following: the tile that last wrote gets it.
func TestAdoptFromLog(t *testing.T) {
	watchHome(t)
	old := tileAlive
	defer func() { tileAlive = old }()
	tileAlive = func(tile string) bool { return tile == "cc_ps_i3892" }
	logSent(SentEntry{At: time.Now().Add(-2 * time.Hour), Chat: sagar, Name: "Xlrate", Kind: "message", Text: "hi", Tile: "cc_closed", Dir: "/r"})
	logSent(SentEntry{At: time.Now().Add(-time.Hour), Chat: sagar, Name: "Xlrate", Kind: "message", Text: "sign in with OTP", Tile: "cc_ps_i3892", Session: "abc"})
	if got := adoptFromLog(sagar); got != "cc_ps_i3892" {
		t.Fatalf("adopted %q", got)
	}
	if _, ok := getWatch(sagar, "cc_ps_i3892"); !ok {
		t.Fatal("no watch made")
	}
	if adoptFromLog(sagar) != "" {
		t.Fatal("adopted twice")
	}
	if n := len(SentLog(sagar)); n != 2 {
		t.Fatalf("log = %d", n)
	}
}

func TestAdoptClosedTileForDraft(t *testing.T) {
	watchHome(t)
	old := tileAlive
	defer func() { tileAlive = old }()
	tileAlive = func(string) bool { return false }
	logSent(SentEntry{At: time.Now().Add(-time.Hour), Chat: sagar, Name: "Xlrate", Kind: "message", Tile: "cc_gone", Dir: "/repo"})
	if got := adoptFromLog(sagar); got != "cc_gone" {
		t.Fatalf("adopted %q", got)
	}
}

func TestGrants(t *testing.T) {
	watchHome(t)
	old := tileAlive
	defer func() { tileAlive = old }()
	tileAlive = func(tile string) bool { return tile != "gone" }
	Allow("cc_blog", sagar, "Xlrate", 30*time.Hour) // capped at 12 h
	if g, ok := Allowed("cc_blog", sagar); !ok || time.Until(g.Until) > grantMax {
		t.Fatalf("grant %+v ok=%v", g, ok)
	}
	if _, ok := Allowed("cc_other", sagar); ok {
		t.Fatal("another tile allowed")
	}
	Allow("gone", sagar, "Xlrate", time.Hour)
	if n := len(Grants()); n != 1 {
		t.Fatalf("closed tile's grant counted: %d", n)
	}
	if Disallow("cc_blog", "") != 1 || len(Grants()) != 0 {
		t.Fatal("not disallowed")
	}
}

func TestBookedGrantStartsWhenTileOpens(t *testing.T) {
	watchHome(t)
	old := tileAlive
	defer func() { tileAlive = old }()
	open := map[string]bool{"cc_ps_i3923": true}
	tileAlive = func(tile string) bool { return open[tile] }
	Book("cc_ps_i3925", sagar, "Rohit", 6*time.Hour)
	Allow("cc_ps_i3923", sagar, "Rohit", time.Hour) // a write must keep the booking
	if _, ok := Allowed("cc_ps_i3925", sagar); ok {
		t.Fatal("booking allowed before its tile opened")
	}
	if b := Booked(); len(b) != 1 || b[0].For != 6*time.Hour {
		t.Fatalf("booking lost: %+v", b)
	}
	open["cc_ps_i3925"] = true
	g, ok := Allowed("cc_ps_i3925", sagar)
	if !ok || time.Until(g.Until) < 5*time.Hour || time.Until(g.Until) > 6*time.Hour {
		t.Fatalf("booking didn't start on open: %+v ok=%v", g, ok)
	}
	if len(Booked()) != 0 {
		t.Fatal("still listed as booked after starting")
	}
	Book("cc_ps_i3930", sagar, "Rohit", time.Hour)
	if Disallow("cc_ps_i3930", "") != 1 || len(Booked()) != 0 {
		t.Fatal("booking not cancelled by --off")
	}
}

// A tile name reused by another conversation must not take the chat back,
// and unwatch must stick until the next send.
func TestAdoptSkipsReusedTileAndUnwatched(t *testing.T) {
	watchHome(t)
	oldA, oldS := tileAlive, tileSession
	defer func() { tileAlive, tileSession = oldA, oldS }()
	tileAlive = func(string) bool { return true }
	tileSession = func(string) string { return "new-session" }
	logSent(SentEntry{At: time.Now().Add(-time.Hour), Chat: sagar, Name: "P", Kind: "reaction", Text: "👍", Tile: "cc_cs", Session: "old-session"})
	if got := adoptFromLog(sagar); got != "" {
		t.Fatalf("reused tile adopted the chat: %q", got)
	}
	tileSession = func(string) string { return "old-session" }
	if got := adoptFromLog(sagar); got != "cc_cs" {
		t.Fatalf("same session not adopted: %q", got)
	}
	Unwatch(sagar, "")
	if got := adoptFromLog(sagar); got != "" {
		t.Fatalf("adopted again after unwatch: %q", got)
	}
	logSent(SentEntry{At: time.Now().Add(time.Second), Chat: sagar, Name: "P", Kind: "message", Text: "hi", Tile: "cc_cs", Session: "old-session"})
	if got := adoptFromLog(sagar); got != "cc_cs" {
		t.Fatalf("a newer send did not bring it back: %q", got)
	}
}
