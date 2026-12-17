package whatsapp

import (
	"strings"
	"sync"
	"time"
)

// Switching accounts on WhatsApp's own limit (user, 2026-12-17 11:15):
// the campaign hit "You've hit your 5-hour limit · resets 12:40pm" at 10:45
// and Olivia's group message failed on the same limit at 11:04, but cs only
// switched to the next saved account at 11:06, when a tile showed the limit.
// Every reply in between failed. Now a limit in any of the runner's own
// Claude calls is handed to the issue daemon (app/limitresume.go), which
// switches accounts the same way it does for a tile; limitretry.go then
// answers the failed drafts again on the new account.

// ClaudeLimit is one limit the runner's Claude call hit: when it resets and
// which account was signed in when it was hit.
type ClaudeLimit struct {
	At      time.Time
	Account string // accountUuid of the account signed in then
}

var (
	limitMu   sync.Mutex
	limitSeen []ClaudeLimit
	limitFed  time.Time // reset time last told in the live feed
)

// noteClaudeLimit records a limit from Claude's output, once per reset time.
func noteClaudeLimit(msg string, now time.Time) {
	if !limitFailRe.MatchString(msg) {
		return
	}
	at, ok := limitFailReset(msg, now)
	if !ok || !at.After(now) {
		return
	}
	limitMu.Lock()
	defer limitMu.Unlock()
	for _, l := range limitSeen {
		if l.At.Equal(at) {
			return
		}
	}
	if !limitFed.Equal(at) {
		limitFed = at
		feed("Claude hit its usage limit (resets %s): cs moves to the next saved account and answers the failed messages again", at.Format("15:04"))
	}
	acct, _, _ := strings.Cut(claudeAccount(), "/")
	limitSeen = append(limitSeen, ClaudeLimit{At: at, Account: acct})
}

// TakeClaudeLimits returns the limits seen since the last call and forgets
// them. The issue daemon calls it on its 15 s limit check.
func TakeClaudeLimits() []ClaudeLimit {
	limitMu.Lock()
	defer limitMu.Unlock()
	out := limitSeen
	limitSeen = nil
	return out
}
