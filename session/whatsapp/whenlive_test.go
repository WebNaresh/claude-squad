package whatsapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeLive swaps the GitHub check and the send for one test.
func fakeLive(t *testing.T, ls LiveState) *[]Promise {
	t.Helper()
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	oldCheck, oldSend := liveCheck, promiseSend
	sent := &[]Promise{}
	liveCheck = func(string, int) (LiveState, error) { return ls, nil }
	promiseSend = func(p Promise) error { *sent = append(*sent, p); return nil }
	t.Cleanup(func() { liveCheck, promiseSend = oldCheck, oldSend })
	return sent
}

func book(t *testing.T, auto bool) Promise {
	t.Helper()
	p, err := AddPromise(Promise{Chat: "123@g.us", Name: "Kolte Group", Text: "Fixed and live now, please check", Repo: "o/r", PR: 4074, Auto: auto})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func onlyPromise(t *testing.T) Promise {
	t.Helper()
	ps := Promises()
	if len(ps) != 1 {
		t.Fatalf("promises = %d", len(ps))
	}
	return ps[0]
}

func promiseDrafts() []Draft {
	var out []Draft
	for _, d := range ReadDrafts() {
		if d.Kind == "PROMISE" {
			out = append(out, d)
		}
	}
	return out
}

// Kolte, 20 Dec: auto-send goes once, when live, and never twice.
func TestWhenLiveAutoSendsOnce(t *testing.T) {
	sent := fakeLive(t, LiveState{Merged: true, Live: true, Why: "deployed"})
	book(t, true)
	r := &Runner{}
	r.whenLiveTick(time.Now())
	r.whenLiveTick(time.Now().Add(time.Hour)) // a later pass
	if len(*sent) != 1 {
		t.Fatalf("sent %d times", len(*sent))
	}
	if p := onlyPromise(t); p.State != "sent" {
		t.Errorf("state = %s", p.State)
	}
	if len(promiseDrafts()) != 0 {
		t.Error("auto send also made a draft")
	}
}

func TestWhenLiveWaitsUntilDeployed(t *testing.T) {
	sent := fakeLive(t, LiveState{Merged: true, Why: "merged, not deployed yet"})
	book(t, true)
	(&Runner{}).whenLiveTick(time.Now())
	p := onlyPromise(t)
	if len(*sent) != 0 || p.State != "waiting" || p.Note != "merged, not deployed yet" {
		t.Errorf("sent=%d state=%s note=%q", len(*sent), p.State, p.Note)
	}
	// checked a minute later: gh is not asked again so soon
	calls := 0
	liveCheck = func(string, int) (LiveState, error) { calls++; return LiveState{}, nil }
	(&Runner{}).whenLiveTick(time.Now().Add(time.Minute))
	if calls != 0 {
		t.Errorf("gh asked again after a minute")
	}
}

func TestWhenLiveAskMakesDraft(t *testing.T) {
	sent := fakeLive(t, LiveState{Merged: true, Live: true, Why: "deployed"})
	book(t, false)
	(&Runner{}).whenLiveTick(time.Now())
	ds := promiseDrafts()
	if len(*sent) != 0 || len(ds) != 1 || ds[0].State != "ready" || ds[0].Reply != "Fixed and live now, please check" {
		t.Fatalf("sent=%d drafts=%+v", len(*sent), ds)
	}
	if p := onlyPromise(t); p.State != "drafted" {
		t.Errorf("state = %s", p.State)
	}
}

func TestWhenLiveClosedUnmergedTellsDeveloper(t *testing.T) {
	sent := fakeLive(t, LiveState{Closed: true})
	book(t, true)
	(&Runner{}).whenLiveTick(time.Now())
	if len(*sent) != 0 || len(promiseDrafts()) != 1 {
		t.Fatalf("closed PR: sent=%d drafts=%d", len(*sent), len(promiseDrafts()))
	}
}

func TestWhenLiveGivesUpAfterAWeek(t *testing.T) {
	fakeLive(t, LiveState{Merged: true, Why: "merged, not deployed yet"})
	book(t, true)
	(&Runner{}).whenLiveTick(time.Now().Add(8 * 24 * time.Hour))
	if len(promiseDrafts()) != 1 || onlyPromise(t).State != "drafted" {
		t.Fatal("a week-old promise was not handed over")
	}
}

// The developer wrote in the chat by hand after promising: cs asks.
func TestWhenLiveAsksIfDeveloperWroteSince(t *testing.T) {
	sent := fakeLive(t, LiveState{Merged: true, Live: true})
	p := book(t, true)
	f := messagesFile(p.Chat)
	_ = os.MkdirAll(filepath.Dir(f), 0o700)
	if err := writeJSON(f, []Record{{ID: "m1", At: time.Now().Add(time.Second), FromMe: true, Text: "it's live sir"}}); err != nil {
		t.Fatal(err)
	}
	(&Runner{}).whenLiveTick(time.Now().Add(time.Minute))
	if len(*sent) != 0 || len(promiseDrafts()) != 1 {
		t.Fatalf("sent=%d drafts=%d", len(*sent), len(promiseDrafts()))
	}
}

func TestWhenLiveCancel(t *testing.T) {
	sent := fakeLive(t, LiveState{Merged: true, Live: true})
	p := book(t, true)
	if err := CancelPromise(p.ID); err != nil {
		t.Fatal(err)
	}
	(&Runner{}).whenLiveTick(time.Now())
	if len(*sent) != 0 {
		t.Error("cancelled promise was sent")
	}
	if CancelPromise(p.ID) == nil {
		t.Error("cancelling twice should fail")
	}
}

func TestProdEnv(t *testing.T) {
	for env, want := range map[string]bool{"Production": true, "prod-database": true, "practicestacks-filing-worker / production": true, "Preview": false, "dev": false} {
		if prodEnv(env) != want {
			t.Errorf("%s = %v", env, !want)
		}
	}
}

func TestWhenLiveNowEditAndLine(t *testing.T) {
	fakeLive(t, LiveState{Merged: true, Why: "merged, not deployed yet"})
	if PromisesLine() != "" {
		t.Error("line shown with nothing booked")
	}
	p := book(t, true)
	(&Runner{}).whenLiveTick(time.Now())
	if err := EditPromise(p.ID, "Live now sir"); err != nil || onlyPromise(t).Text != "Live now sir" {
		t.Fatalf("edit: %v", err)
	}
	calls := 0
	liveCheck = func(string, int) (LiveState, error) { calls++; return LiveState{Merged: true}, nil }
	if CheckNow() != 1 {
		t.Error("CheckNow count")
	}
	(&Runner{}).whenLiveTick(time.Now().Add(time.Minute))
	if calls != 1 {
		t.Errorf("check now did not ask GitHub (calls=%d)", calls)
	}
	if l := PromisesLine(); !strings.Contains(l, "Kolte Group after #4074") {
		t.Errorf("line = %q", l)
	}
}

func TestWhenLiveStuckSendingBecomesDraft(t *testing.T) {
	sent := fakeLive(t, LiveState{Merged: true, Live: true})
	p := book(t, true)
	claimPromise(p.ID) // cs died after claiming
	setPromise(p.ID, func(x *Promise) { x.Checked = time.Now().Add(-time.Hour) })
	(&Runner{}).whenLiveTick(time.Now())
	if len(*sent) != 0 {
		t.Error("a send that may have gone was sent again")
	}
	if got := onlyPromise(t); got.State != "drafted" || len(promiseDrafts()) != 1 {
		t.Errorf("state %q, drafts %d; want drafted, 1", got.State, len(promiseDrafts()))
	}
}

func TestWhenLiveCancelledMeanwhileMakesNoDraft(t *testing.T) {
	fakeLive(t, LiveState{Closed: true, Why: "PR closed, not merged"})
	p := book(t, false)
	promiseDraft(p, "x") // first draft takes it
	CancelPromise(p.ID)
	p2 := book(t, false)
	if err := CancelPromise(p2.ID); err != nil {
		t.Fatal(err)
	}
	promiseDraft(p2, "closed") // the tick had read it before the cancel
	for _, x := range Promises() {
		if x.ID == p2.ID && x.State != "cancelled" {
			t.Errorf("cancelled promise became %q", x.State)
		}
	}
	if n := len(promiseDrafts()); n != 1 {
		t.Errorf("drafts = %d, want 1", n)
	}
}
