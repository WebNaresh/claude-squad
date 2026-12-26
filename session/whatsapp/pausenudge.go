package whatsapp

import (
	"strings"
	"time"
)

// Pause nudge (user, 2026-12-15 21:44, Abhishek Jagtap went quiet after
// the price): in a live sales chat a person who stops mid-conversation gets
// what the developer would send, a plain "?". Only for campaign leads who
// were talking in the last half hour, once per silence (after our one
// reply), never late at night, never in a chat that is paused or not on auto.

const (
	nudgeAfter = 6 * time.Minute  // their silence before the "?"
	nudgeUpTo  = 30 * time.Minute // older silence: the campaign follow-ups take it
	nudgeLive  = 30 * time.Minute // they wrote within this before our reply
)

// nudgeSend sends the nudge (a var for tests).
var nudgeSend = func(key, text string) error {
	res, err := Queue(key, text, 45*time.Second)
	if err == nil && !res.OK {
		err = errString(res.Error)
	}
	return err
}

type errString string

func (e errString) Error() string { return string(e) }

// nudgeDue says whether a chat's messages call for a "?" now.
func nudgeDue(recs []Record, now time.Time) bool {
	if len(recs) < 2 {
		return false
	}
	last := recs[len(recs)-1]
	if !last.FromMe || now.Sub(last.At) < nudgeAfter || now.Sub(last.At) > nudgeUpTo {
		return false
	}
	// exactly one message of ours after their last one: the nudge goes once
	ours := 0
	var theirs Record
	for i := len(recs) - 1; i >= 0; i-- {
		if !recs[i].FromMe {
			theirs = recs[i]
			break
		}
		ours++
	}
	if ours != 1 || theirs.ID == "" || last.At.Sub(theirs.At) > nudgeLive {
		return false
	}
	// a question mark already sent, or our reply was a reaction-like emoji
	t := strings.TrimSpace(last.Text)
	return t != "?" && len([]rune(t)) > 3
}

// nudgeHours: the same 10:00-22:00 as every automatic message.
func nudgeHours(t time.Time) bool { return replyHours(t) }

// pauseNudges looks at campaign leads once a minute.
func (r *Runner) pauseNudges(now time.Time) {
	if !nudgeHours(now) || !Paused().IsZero() {
		return
	}
	for key, l := range readCamp().Leads {
		if l.Stopped != "" || !answering(key) || chatHeld(key) || batchPending(key) {
			continue
		}
		if !nudgeDue(ReadMessages(key), now) {
			continue
		}
		if err := nudgeSend(key, "?"); err != nil {
			feed("   %s → \"?\" nudge failed: %s", chatName(key, nil), err)
			continue
		}
		feed("   %s → went quiet mid-chat, sent \"?\"", chatName(key, nil))
		appendContactLog(key, "went quiet mid-chat: sent \"?\"")
	}
}
