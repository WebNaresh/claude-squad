package whatsapp

import (
	"encoding/json"
	"fmt"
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

// 24 Dec: "stop auto" and an "ok" typed in the chat held booked messages.
func TestWhenLiveSendsWhilePausedAndAfterTyping(t *testing.T) {
	sent := fakeLive(t, LiveState{Merged: true, Live: true})
	p := book(t, true)
	f := messagesFile(p.Chat)
	_ = os.MkdirAll(filepath.Dir(f), 0o700)
	if err := writeJSON(f, []Record{{ID: "m1", At: time.Now().Add(time.Second), FromMe: true, Text: "ok"}}); err != nil {
		t.Fatal(err)
	}
	if err := PauseAll(); err != nil || Paused().IsZero() {
		t.Fatalf("pause: %v", err)
	}
	(&Runner{}).whenLiveTick(time.Now().Add(time.Minute))
	if len(*sent) != 1 || onlyPromise(t).State != "sent" {
		t.Fatalf("sent=%d state=%s", len(*sent), onlyPromise(t).State)
	}
	if Paused().IsZero() {
		t.Error("sending it ended the pause")
	}
}

// Typing in the chat drops an ordinary draft, never a promised one.
func TestTypingKeepsPromiseDraft(t *testing.T) {
	fakeLive(t, LiveState{Merged: true, Live: true})
	p := book(t, false)
	(&Runner{}).whenLiveTick(time.Now())
	addDraft(Draft{ID: "d1", JID: p.Chat, Key: p.Chat, State: "ready", At: time.Now()})
	if n := dropDraftsAnsweredByUser(p.Chat, nil); n != 1 {
		t.Errorf("dropped %d, want only the ordinary draft", n)
	}
	if ds := promiseDrafts(); len(ds) != 1 || ds[0].State != "ready" {
		t.Errorf("promise draft = %+v", ds)
	}
}

// practise_stack #4145: the worker was live 3 minutes before the web app.
func TestLiveCheckWaitsForVercel(t *testing.T) {
	old := ghJSON
	t.Cleanup(func() { ghJSON = old })
	run := func(newSt, oldSt string) LiveState {
		t.Helper()
		ghJSON = func(v any, args ...string) error {
			u, body := args[1], ""
			switch {
			case strings.Contains(u, "/pulls/"):
				body = `{"state":"closed","merged_at":"2026-12-24T17:12:12Z","merge_commit_sha":"new"}`
			case strings.Contains(u, "/deployments?"):
				body = `[{"id":2,"sha":"new","environment":"worker / production","created_at":"2026-12-24T17:12:31Z"},
					{"id":1,"sha":"old","environment":"worker / production","created_at":"2026-12-24T12:58:38Z"}]`
			case strings.Contains(u, "/statuses?"):
				body = `[{"state":"inactive"},{"state":"success"}]` // superseded since
			case strings.Contains(u, "/compare/"):
				body = `{"status":"identical"}`
			case strings.Contains(u, "/commits/new/"):
				body = `{"statuses":[` + newSt + `]}`
			case strings.Contains(u, "/commits/old/"):
				body = `{"statuses":[` + oldSt + `]}`
			}
			return json.Unmarshal([]byte(body), v)
		}
		ls, err := ghLiveCheck("o/r", 1)
		if err != nil {
			t.Fatal(err)
		}
		return ls
	}
	vercel := func(s string) string { return `{"context":"Vercel","state":"` + s + `"}` }
	worker := `{"context":"filing-worker","state":"success"}`
	for _, c := range []struct {
		name, now, before string
		live              bool
	}{
		{"web app built", vercel("success"), vercel("success"), true},
		{"building", vercel("pending"), vercel("success"), false},
		{"failed", vercel("failure"), vercel("success"), false},
		{"not started yet", worker, vercel("success"), false},
		{"repo without Vercel", worker, worker, true},
	} {
		if ls := run(c.now, c.before); ls.Live != c.live {
			t.Errorf("%s: live=%v (%s)", c.name, ls.Live, ls.Why)
		}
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

// Ten worker-only deploys after the merge hid the deploy that made it live.
func TestLiveCheckManyLaterDeploys(t *testing.T) {
	old := ghJSON
	t.Cleanup(func() { ghJSON = old })
	for _, vercel := range []bool{true, false} {
		ghJSON = func(v any, args ...string) error {
			u, body := args[1], ""
			switch {
			case strings.Contains(u, "/pulls/"):
				body = `{"state":"closed","merged_at":"2026-12-22T06:00:00Z","merge_commit_sha":"new"}`
			case strings.Contains(u, "/deployments?"):
				for i := 0; i < 12; i++ {
					body += fmt.Sprintf(`{"id":%d,"sha":"w%d","environment":"worker / production","created_at":"2026-12-22T10:00:00Z"},`, i+10, i)
				}
				body = "[" + body + `{"id":1,"sha":"new","environment":"prod-database","created_at":"2026-12-22T06:01:00Z"},
					{"id":2,"sha":"old","environment":"prod-database","created_at":"2026-12-21T06:01:00Z"}]`
			case strings.Contains(u, "/statuses?"):
				body = `[{"state":"success"}]`
			case strings.Contains(u, "/compare/"):
				body = `{"status":"ahead"}`
			case strings.Contains(u, "/commits/old/"), vercel && strings.Contains(u, "/commits/new/"):
				body = `{"statuses":[{"context":"Vercel","state":"success"}]}`
			default:
				body = `{"statuses":[]}`
			}
			return json.Unmarshal([]byte(body), v)
		}
		if ls, err := ghLiveCheck("o/r", 1); err != nil || ls.Live != vercel {
			t.Errorf("web built=%v: live=%v (%s) %v", vercel, ls.Live, ls.Why, err)
		}
	}
}

func TestRebookPromise(t *testing.T) {
	sent := fakeLive(t, LiveState{Merged: true, Live: true})
	p := book(t, false)
	if _, err := RebookPromise(p.ID, true); err == nil {
		t.Error("a waiting promise was booked twice")
	}
	(&Runner{}).whenLiveTick(time.Now()) // a ready draft
	n, err := RebookPromise(p.ID, true)
	if err != nil || n.ID == p.ID || !n.Auto || n.Text != p.Text {
		t.Fatalf("rebook: %+v %v", n, err)
	}
	if promiseDraftState(p.ID) != "dropped" {
		t.Error("the old draft can still be sent as well")
	}
	if _, err := RebookPromise(p.ID, true); err == nil {
		t.Error("rebooked twice")
	}
	(&Runner{}).whenLiveTick(time.Now())
	if len(*sent) != 1 {
		t.Fatalf("sent %d", len(*sent))
	}
	if _, err := RebookPromise(n.ID, true); err == nil {
		t.Error("a sent promise was booked again")
	}
	c := book(t, true)
	if err := CancelPromise(c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := RebookPromise(c.ID, false); err != nil {
		t.Errorf("cancel cannot be undone: %v", err)
	}
	d := book(t, false)
	(&Runner{}).whenLiveTick(time.Now().Add(time.Hour))
	_ = UpdateDraft("promise-"+d.ID, func(x *Draft) { x.State = "sent" })
	if _, err := RebookPromise(d.ID, true); err == nil {
		t.Error("a draft you sent was booked again")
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
	_ = UpdateDraft("promise-"+p.ID, func(x *Draft) { x.State = "dropped" })
	if o := onlyPromise(t).Outcome(); o != "may have gone" {
		t.Errorf("outcome = %q", o)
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
