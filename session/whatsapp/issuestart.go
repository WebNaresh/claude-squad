package whatsapp

// A client's work ask gets a Claude session at once (user, 2026-12-14:
// "start a session at once"). Xlrate's MGT-7 count became issue #3991 and a
// holding reply "will update you", but no session started: the issue waited
// in the normal queue for a free slot and an Enter in the issue picker.
//
// The runner can't open tiles (the cs screen owns the issue queue), so it
// leaves a request file; the screen picks it up within 5 s (app/autoissues.go
// stepAuto) and queues the issue like the picker does, past the session limit.
//
// The weekly review's own issue uses the same request, but no client waits on
// it, so it stays on disk until the project is under its session limit
// (WhenFree; user, 2026-12-28: 7 sessions with a limit of 6).

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// IssueStart asks the cs screen to start a session on an issue.
type IssueStart struct {
	Project string    `json:"project"`
	Number  int       `json:"number"`
	Chat    string    `json:"chat"` // the WhatsApp chat that asked (for the log)
	At      time.Time `json:"at"`
	// WhenFree: nobody waits on it; it starts only within the session limit.
	WhenFree bool `json:"when_free,omitempty"`
	// Again: the issue had a session before (new findings on last week's
	// review), so being on a PR already doesn't mean this request is done.
	Again bool `json:"again,omitempty"`
}

// maxAge: a request older than this is dropped. One that waits for a slot
// lasts until the next weekly review.
func (s IssueStart) maxAge() time.Duration {
	if s.WhenFree {
		return reviewWindow
	}
	return 24 * time.Hour
}

func issueStartDir() string { return filepath.Join(Dir(), "issue-starts") }

// RequestIssueSession leaves the request; one file per issue, so a second
// ask on the same issue changes nothing.
var RequestIssueSession = func(project string, n int, chat string) {
	if project == "" || n <= 0 {
		return
	}
	SaveIssueStart(IssueStart{Project: project, Number: n, Chat: chat, At: time.Now()})
	feed("   %s → a session starts on issue #%d (%s)", chat, n, filepath.Base(project))
}

// RequestIssueSessionWhenFree is RequestIssueSession for an issue no client
// waits on: its session starts once the project is under its session limit.
// again: the issue had a session before.
var RequestIssueSessionWhenFree = func(project string, n int, why string, again bool) {
	if project == "" || n <= 0 {
		return
	}
	SaveIssueStart(IssueStart{Project: project, Number: n, Chat: why, At: time.Now(), WhenFree: true, Again: again})
	feed("   %s → a session starts on issue #%d (%s) when a slot is free", why, n, filepath.Base(project))
}

// SaveIssueStart writes the request; also puts back one that was taken but
// can't start yet.
func SaveIssueStart(s IssueStart) {
	_ = os.MkdirAll(issueStartDir(), 0o700)
	b, _ := json.Marshal(s)
	_ = os.WriteFile(filepath.Join(issueStartDir(), fmt.Sprintf("%s-%d.json", filepath.Base(s.Project), s.Number)), b, 0o600)
}

// WaitingForSlot returns project's issues whose request waits for a free
// session slot. It only looks: the requests stay.
func WaitingForSlot(project string) map[int]bool {
	files, _ := filepath.Glob(filepath.Join(issueStartDir(), "*.json"))
	out := map[int]bool{}
	for _, f := range files {
		var s IssueStart
		b, err := os.ReadFile(f)
		if err == nil && json.Unmarshal(b, &s) == nil && s.WhenFree && s.Project == project && time.Since(s.At) <= s.maxAge() {
			out[s.Number] = true
		}
	}
	return out
}

// TakeIssueStarts returns the waiting requests, oldest first, and removes
// them. Too old ones are dropped (maxAge). A WhenFree request that hold
// reports true for stays where it is.
func TakeIssueStarts(hold func(IssueStart) bool) []IssueStart {
	files, _ := filepath.Glob(filepath.Join(issueStartDir(), "*.json"))
	var out []IssueStart
	for _, f := range files {
		b, err := os.ReadFile(f)
		var s IssueStart
		bad := err != nil || json.Unmarshal(b, &s) != nil || time.Since(s.At) > s.maxAge()
		if !bad && s.WhenFree && hold != nil && hold(s) {
			continue
		}
		_ = os.Remove(f)
		if bad {
			continue
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out
}
