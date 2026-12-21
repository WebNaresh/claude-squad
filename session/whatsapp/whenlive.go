package whatsapp

// When-live promises (user, 20 Dec 2026, Kolte group / practise_stack #4074):
// "I'll message you once the fix is live" is kept by cs itself. It used to
// be a "[Follow-up] message <name> after #N deploys" GitHub issue that
// started a whole Claude tile only to send one line, and those issues piled
// up. Now the promising tile runs `cs whatsapp when-live`, and the runner
// checks every few minutes whether the PR is merged AND its commit is in a
// successful production deploy. Then it sends the promised text itself
// (--auto, 7:00-22:00, not while everything automatic is paused) or puts it
// in the WhatsApp window as a ready draft (Enter sends). A PR closed without
// merging, or one not live after a week, also becomes a draft: a promise
// never goes silent.

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Promise is one "message them once it is live".
type Promise struct {
	ID      string    `json:"id"`
	Chat    string    `json:"chat"` // chat key as messages are stored
	Name    string    `json:"name"`
	Text    string    `json:"text"`
	ReplyID string    `json:"reply_id,omitempty"` // message to quote
	Repo    string    `json:"repo"`               // owner/repo
	PR      int       `json:"pr"`
	Auto    bool      `json:"auto,omitempty"` // send without asking
	Tile    string    `json:"tile,omitempty"` // who promised
	At      time.Time `json:"at"`
	State   string    `json:"state"` // waiting | sending | sent | drafted | cancelled
	Note    string    `json:"note,omitempty"`
	Checked time.Time `json:"checked,omitempty"`
	Done    time.Time `json:"done,omitempty"`
}

const (
	liveEvery   = 5 * time.Minute    // gh is asked at most this often per promise
	liveGiveUp  = 7 * 24 * time.Hour // not live by then: hand it to the developer
	liveNoProd  = 10 * time.Minute   // repo without deploy records: merged this long = live
	liveStuck   = 10 * time.Minute   // "sending" this long: cs died mid-send
	promiseKeep = 30 * 24 * time.Hour
)

var (
	promiseMu sync.Mutex // the file
	liveMu    sync.Mutex // one check pass at a time (the tick runs every minute)
)

func promisesPath() string { return filepath.Join(Dir(), "whenlive.json") }

// Promises lists every kept promise, oldest first.
func Promises() []Promise {
	var ps []Promise
	_ = readJSON(promisesPath(), &ps)
	return ps
}

func changePromises(f func([]Promise) []Promise) error {
	promiseMu.Lock()
	defer promiseMu.Unlock()
	_ = os.MkdirAll(Dir(), 0o700)
	return writeJSON(promisesPath(), f(Promises()))
}

// AddPromise books one; its ID is returned.
func AddPromise(p Promise) (Promise, error) {
	p.ID = fmt.Sprintf("p%d", time.Now().UnixNano()%1e9)
	p.At, p.State = time.Now(), "waiting"
	err := changePromises(func(ps []Promise) []Promise {
		kept := ps[:0]
		for _, x := range ps { // drop long-finished ones
			if x.State == "waiting" || x.State == "sending" || time.Since(x.At) < promiseKeep {
				kept = append(kept, x)
			}
		}
		return append(kept, p)
	})
	return p, err
}

// CancelPromise stops a waiting promise.
func CancelPromise(id string) error {
	found := false
	err := changePromises(func(ps []Promise) []Promise {
		for i := range ps {
			if ps[i].ID == id && ps[i].State == "waiting" {
				ps[i].State, ps[i].Done, found = "cancelled", time.Now(), true
			}
		}
		return ps
	})
	if err == nil && !found {
		err = fmt.Errorf("no waiting promise %q (cs whatsapp when-live lists them)", id)
	}
	return err
}

func setPromise(id string, f func(*Promise)) {
	_ = changePromises(func(ps []Promise) []Promise {
		for i := range ps {
			if ps[i].ID == id {
				f(&ps[i])
			}
		}
		return ps
	})
}

// claimPromise moves a waiting promise to sending; false if another pass
// already took it (sends at most once).
func claimPromise(id string) bool {
	ok := false
	_ = changePromises(func(ps []Promise) []Promise {
		for i := range ps {
			if ps[i].ID == id && ps[i].State == "waiting" {
				ps[i].State, ok = "sending", true
			}
		}
		return ps
	})
	return ok
}

// LiveState is what GitHub says about a promise's PR.
type LiveState struct {
	Merged   bool
	Closed   bool // closed without merging
	Live     bool // merged and in a successful production deploy
	MergedAt time.Time
	Why      string
}

// liveCheck asks GitHub (a var for tests).
var liveCheck = ghLiveCheck

func ghJSON(v any, args ...string) error {
	out, err := exec.Command("gh", args...).Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
			return fmt.Errorf("gh %s: %s", strings.Join(args, " "), strings.TrimSpace(string(ee.Stderr)))
		}
		return err
	}
	return json.Unmarshal(out, v)
}

// PRState reads a PR (used at booking time too, to refuse a wrong number).
func PRState(repo string, pr int) (state string, merged time.Time, sha string, err error) {
	var p struct {
		State    string     `json:"state"`
		MergedAt *time.Time `json:"merged_at"`
		Sha      string     `json:"merge_commit_sha"`
	}
	if err = ghJSON(&p, "api", fmt.Sprintf("repos/%s/pulls/%d", repo, pr)); err != nil {
		return
	}
	if p.MergedAt != nil {
		merged = *p.MergedAt
	}
	return p.State, merged, p.Sha, nil
}

// ghLiveCheck: merged, then a production deployment (any environment but a
// preview: Vercel "Production", Railway "… / production", "prod-database")
// made after the merge, whose latest status is success and whose commit
// contains the merge commit. A PR into dev is live once dev reaches main and
// deploys: the compare covers that.
func ghLiveCheck(repo string, pr int) (LiveState, error) {
	state, merged, sha, err := PRState(repo, pr)
	if err != nil {
		return LiveState{}, err
	}
	if merged.IsZero() {
		return LiveState{Closed: state == "closed", Why: "PR " + state + ", not merged"}, nil
	}
	ls := LiveState{Merged: true, MergedAt: merged}
	var deps []struct {
		ID          int64     `json:"id"`
		Sha         string    `json:"sha"`
		Environment string    `json:"environment"`
		CreatedAt   time.Time `json:"created_at"`
	}
	if err := ghJSON(&deps, "api", fmt.Sprintf("repos/%s/deployments?per_page=50", repo)); err != nil {
		return ls, err
	}
	prodSeen := false
	checked := 0
	for _, d := range deps { // newest first
		if !prodEnv(d.Environment) {
			continue
		}
		prodSeen = true
		if d.CreatedAt.Before(merged) || checked >= 6 {
			continue
		}
		checked++
		var sts []struct {
			State string `json:"state"`
		}
		if ghJSON(&sts, "api", fmt.Sprintf("repos/%s/deployments/%d/statuses?per_page=1", repo, d.ID)) != nil || len(sts) == 0 || sts[0].State != "success" {
			continue
		}
		var cmp struct {
			Status string `json:"status"`
		}
		if ghJSON(&cmp, "api", fmt.Sprintf("repos/%s/compare/%s...%s", repo, sha, d.Sha)) != nil {
			continue
		}
		if cmp.Status == "ahead" || cmp.Status == "identical" {
			ls.Live, ls.Why = true, "deployed to "+d.Environment+" at "+d.CreatedAt.Local().Format("02 Jan 15:04")
			return ls, nil
		}
	}
	if !prodSeen && time.Since(merged) >= liveNoProd {
		ls.Live, ls.Why = true, "merged (this repo records no deploys)"
		return ls, nil
	}
	ls.Why = "merged, not deployed yet"
	return ls, nil
}

func prodEnv(env string) bool {
	e := strings.ToLower(env)
	return strings.Contains(e, "prod") && !strings.Contains(e, "preview")
}

// promiseSend sends the promised text (a var for tests).
var promiseSend = func(p Promise) error {
	var res Result
	var err error
	if q := findRecord(p.Chat, p.ReplyID); q != nil {
		res, err = QueueReply(p.Chat, p.Text, *q, 45*time.Second)
	} else {
		res, err = Queue(p.Chat, p.Text, 45*time.Second)
	}
	if err == nil && !res.OK {
		err = errString(res.Error)
	}
	return err
}

func findRecord(chat, id string) *Record {
	if id == "" {
		return nil
	}
	recs := ReadMessages(chat)
	for i := range recs {
		if recs[i].ID == id {
			return &recs[i]
		}
	}
	return nil
}

// typedSince: the developer wrote in the chat by hand (phone or WhatsApp
// Web) after t: they may have told them already, so cs asks instead.
func typedSince(chat string, t time.Time) bool {
	for _, r := range ReadMessages(chat) {
		if r.FromMe && !r.ByCS && r.At.After(t) {
			return true
		}
	}
	return false
}

// whenLiveTick runs from the runner's once-a-minute block.
func (r *Runner) whenLiveTick(now time.Time) {
	if !liveMu.TryLock() {
		return
	}
	defer liveMu.Unlock()
	for _, p := range Promises() {
		if p.State == "sending" && now.Sub(p.Checked) > liveStuck {
			// cs stopped between claiming and finishing the send: it may or
			// may not have gone, so the developer checks (never sent twice).
			promiseDraft(p, "cs stopped while sending this: check the chat before sending again")
			continue
		}
		if p.State != "waiting" || now.Sub(p.Checked) < liveEvery {
			continue
		}
		setPromise(p.ID, func(x *Promise) { x.Checked = now })
		ls, err := liveCheck(p.Repo, p.PR)
		if err != nil {
			if r.Log != nil {
				r.Log("whatsapp: when-live %s#%d: %v", p.Repo, p.PR, err)
			}
			continue
		}
		pr := fmt.Sprintf("%s#%d", p.Repo, p.PR)
		switch {
		case ls.Closed:
			promiseDraft(p, "PR "+pr+" was closed without merging: the promised message was not sent")
		case !ls.Live && now.Sub(p.At) > liveGiveUp:
			promiseDraft(p, pr+" still not live after 7 days ("+ls.Why+"): send it yourself, edit it or drop it")
		case !ls.Live:
			setPromise(p.ID, func(x *Promise) { x.Note = ls.Why })
		case !p.Auto:
			promiseDraft(p, pr+" is live ("+ls.Why+"): you said ask before sending")
		case typedSince(p.Chat, p.At):
			promiseDraft(p, pr+" is live ("+ls.Why+"), but you wrote in this chat since the promise: check before sending")
		case !replyHours(now) || !Paused().IsZero():
			setPromise(p.ID, func(x *Promise) { x.Note = "live; waiting for 7:00-22:00 / the pause to end" })
		default:
			if !claimPromise(p.ID) {
				continue
			}
			if err := promiseSend(p); err != nil {
				promiseDraft(p, "sending failed ("+err.Error()+"): not retried on its own")
				continue
			}
			setPromise(p.ID, func(x *Promise) { x.State, x.Done, x.Note = "sent", time.Now(), ls.Why })
			feed("   %s → %s is live, sent the promised message", p.Name, pr)
			appendContactLog(p.Chat, pr+" went live: sent the promised message: "+p.Text)
		}
	}
}

// promiseDraft hands the promise to the developer in the WhatsApp window.
// Only a waiting or sending one: a promise cancelled while GitHub was being
// asked stays cancelled.
func promiseDraft(p Promise, why string) {
	ok := false
	_ = changePromises(func(ps []Promise) []Promise {
		for i := range ps {
			if ps[i].ID == p.ID && (ps[i].State == "waiting" || ps[i].State == "sending") {
				ps[i].State, ps[i].Done, ps[i].Note, ok = "drafted", time.Now(), why, true
			}
		}
		return ps
	})
	if !ok {
		return
	}
	addDraft(Draft{
		ID: "promise-" + p.ID, JID: p.Chat, Key: p.Chat, Chat: p.Name, From: p.Name,
		Message: fmt.Sprintf("You promised on %s to message once %s#%d is live.", p.At.Local().Format("02 Jan 15:04"), p.Repo, p.PR),
		Reply:   p.Text, At: time.Now(), State: "ready", Kind: "PROMISE", Note: why,
	})
	feed("   %s → %s (draft in the WhatsApp window)", p.Name, why)
}

// CheckNow makes the next runner pass (within a minute) ask GitHub for
// every waiting promise; returns how many wait.
func CheckNow() int {
	n := 0
	_ = changePromises(func(ps []Promise) []Promise {
		for i := range ps {
			if ps[i].State == "waiting" {
				ps[i].Checked, n = time.Time{}, n+1
			}
		}
		return ps
	})
	return n
}

// EditPromise changes a waiting promise's text.
func EditPromise(id, text string) error {
	found := false
	err := changePromises(func(ps []Promise) []Promise {
		for i := range ps {
			if ps[i].ID == id && ps[i].State == "waiting" {
				ps[i].Text, found = text, true
			}
		}
		return ps
	})
	if err == nil && !found {
		err = fmt.Errorf("no waiting promise %q (cs whatsapp when-live lists them)", id)
	}
	return err
}

// PromisesLine is the WhatsApp window's one line ("" when none wait).
func PromisesLine() string {
	var names []string
	for _, p := range Promises() {
		if p.State == "waiting" {
			s := fmt.Sprintf("%s after #%d", p.Name, p.PR)
			if p.Note != "" {
				s += " (" + p.Note + ")"
			}
			names = append(names, s)
		}
	}
	if len(names) == 0 {
		return ""
	}
	return fmt.Sprintf("When live: %d waiting · %s · cs whatsapp when-live", len(names), strings.Join(names, "; "))
}
