package whatsapp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Answering again after a Claude usage limit (user, 2026-12-15 19:37):
// Ayush Shendage answered "Register" at 18:38 while every saved account was
// on its limit. writeDraft retried for ~15 min, then gave up ("failed:
// You've hit your 5-hour limit"), and after the user logged in to another
// account nothing answered him. Now a draft that failed on a limit is
// answered again, through the normal path, as soon as Claude can work: the
// signed-in account changed (/login, cs's account switch), the limit's reset
// time passed, or, failing both, every 20 minutes. A chat the developer
// answered meanwhile is left alone; only failures from the last 24 h count.

// "Failed to authenticate" / "not logged in": the account was being
// switched (/login) when the reply was written (user, 2026-12-15 22:33).
var limitFailRe = regexp.MustCompile(`(?i)hit your [a-z0-9 -]*limit|usage limit|out of usage|rate.?limit|overloaded|failed to authenticate|session expired|could not be refreshed|not logged in|invalid (api key|bearer)|oauth token|please run /login|\b401\b`)

// resetRe reads "resets 10:10pm" / "resets 8pm".
var resetRe = regexp.MustCompile(`(?i)resets (\d{1,2})(?::(\d{2}))?\s*([ap]m)`)

const (
	limitRetryMaxAge = 24 * time.Hour
	limitRetryEvery  = 20 * time.Minute
)

// limitFailReset: when the limit in a failure note resets (today, or
// tomorrow if that time already passed when the draft failed).
func limitFailReset(note string, failedAt time.Time) (time.Time, bool) {
	m := resetRe.FindStringSubmatch(note)
	if m == nil {
		return time.Time{}, false
	}
	h, _ := strconv.Atoi(m[1])
	min := 0
	if m[2] != "" {
		min, _ = strconv.Atoi(m[2])
	}
	if strings.EqualFold(m[3], "pm") && h != 12 {
		h += 12
	}
	if strings.EqualFold(m[3], "am") && h == 12 {
		h = 0
	}
	t := time.Date(failedAt.Year(), failedAt.Month(), failedAt.Day(), h, min, 0, 0, failedAt.Location())
	if t.Before(failedAt.Add(-time.Hour)) {
		t = t.AddDate(0, 0, 1)
	}
	return t, true
}

// claudeAccount: who `claude` is signed in as (~/.claude.json).
var claudeAccount = func() string {
	home, _ := os.UserHomeDir()
	b, err := os.ReadFile(filepath.Join(home, ".claude.json"))
	if err != nil {
		return ""
	}
	var c struct {
		OAuth struct {
			Account string `json:"accountUuid"`
			Org     string `json:"organizationUuid"`
		} `json:"oauthAccount"`
	}
	_ = json.Unmarshal(b, &c)
	return c.OAuth.Account + "/" + c.OAuth.Org
}

var limitRetrying atomic.Bool

// limitRetry is the runner's memory between looks.
type limitRetry struct {
	account string               // last signed-in account seen
	tried   map[string]time.Time // chat → when it was last answered again
}

// retryLimitFailed answers again the chats whose draft failed on a limit,
// once Claude can work. Called by the runner about once a minute.
func (r *Runner) retryLimitFailed(now time.Time) {
	if !limitRetrying.CompareAndSwap(false, true) {
		return
	}
	defer limitRetrying.Store(false)
	if r.limitRetry.tried == nil {
		r.limitRetry.tried = map[string]time.Time{}
	}
	acct := claudeAccount()
	switched := r.limitRetry.account != "" && acct != "" && acct != r.limitRetry.account
	r.limitRetry.account = acct
	done := map[string]bool{} // one answer per chat
	drafts := ReadDrafts()
	for i := len(drafts) - 1; i >= 0; i-- {
		d := drafts[i]
		key := d.Key
		if key == "" {
			key = d.JID
		}
		if d.State == "checking" && !r.connectedAt.IsZero() && d.At.Before(r.connectedAt) && now.Sub(d.At) < limitRetryMaxAge {
			// a code check that died with the old runner: run it again
			_ = UpdateDraft(d.ID, func(x *Draft) { x.State = "dropped" })
			orig := d
			orig.ID = strings.TrimSuffix(d.ID, "-checking")
			feed("   %s → the code check stopped when cs restarted: checking again", d.Chat)
			go r.codeCheck(orig, key, d.At)
			continue
		}
		// a writer that died with an older runner (a self-update restarted
		// cs while it slept between Claude retries) leaves "writing"
		// forever: Ayush's "70" at 22:27, 2026-12-15
		orphan := d.State == "writing" && !r.connectedAt.IsZero() && d.At.Before(r.connectedAt) && now.Sub(d.At) > 2*time.Minute
		if !(orphan || d.State == "failed" && limitFailRe.MatchString(d.Note)) || now.Sub(d.At) > limitRetryMaxAge || done[key] {
			continue
		}
		last := r.limitRetry.tried[key]
		why := ""
		switch reset, ok := limitFailReset(d.Note, d.At); {
		case orphan:
			why = "cs restarted while it waited for Claude"
		case switched:
			why = "Claude account changed"
		case ok && !now.Before(reset.Add(time.Minute)) && last.Before(reset):
			why = "the limit reset"
		case now.Sub(last) >= limitRetryEvery:
			// the reset can be hours off while another account (or a
			// restarted cs that never saw the switch) already has room
			why = "retrying after a Claude limit"
		}
		if why == "" {
			continue
		}
		done[key] = true
		r.limitRetry.tried[key] = now
		if userRepliedSince(key, d.At) {
			_ = UpdateDraft(d.ID, func(x *Draft) { x.State, x.Note = "dropped", "you answered yourself after the limit" })
			continue
		}
		_ = UpdateDraft(d.ID, func(x *Draft) { x.State, x.Note = "dropped", "answered again ("+why+"); was: "+clip(x.Note, 120) })
		feed("   %s → missed on a Claude limit; %s, answering it now", d.Chat, why)
		r.answerAgain(key)
	}
}

// answerAgainFn re-runs a chat's waiting messages through the normal path
// (a var so tests stay offline).
var answerAgainFn = func(r *Runner, key string) { r.answerChat(key, limitRetryMaxAge, true) }

func (r *Runner) answerAgain(key string) { answerAgainFn(r, key) }
