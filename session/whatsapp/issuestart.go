package whatsapp

// A client's work ask gets a Claude session at once (user, 2026-12-14:
// "start a session at once"). Xlrate's MGT-7 count became issue #3991 and a
// holding reply "will update you", but no session started: the issue waited
// in the normal queue for a free slot and an Enter in the issue picker.
//
// The runner can't open tiles (the cs screen owns the issue queue), so it
// leaves a request file; the screen picks it up within 5 s (app/autoissues.go
// stepAuto) and queues the issue like the picker does, past the session limit.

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
}

func issueStartDir() string { return filepath.Join(Dir(), "issue-starts") }

// RequestIssueSession leaves the request; one file per issue, so a second
// ask on the same issue changes nothing.
var RequestIssueSession = func(project string, n int, chat string) {
	if project == "" || n <= 0 {
		return
	}
	_ = os.MkdirAll(issueStartDir(), 0o700)
	b, _ := json.Marshal(IssueStart{Project: project, Number: n, Chat: chat, At: time.Now()})
	_ = os.WriteFile(filepath.Join(issueStartDir(), fmt.Sprintf("%s-%d.json", filepath.Base(project), n)), b, 0o600)
	feed("   %s → a session starts on issue #%d (%s)", chat, n, filepath.Base(project))
}

// TakeIssueStarts returns the waiting requests, oldest first, and removes
// them. A request older than a day is dropped (cs was closed all that time).
func TakeIssueStarts() []IssueStart {
	files, _ := filepath.Glob(filepath.Join(issueStartDir(), "*.json"))
	var out []IssueStart
	for _, f := range files {
		b, err := os.ReadFile(f)
		_ = os.Remove(f)
		var s IssueStart
		if err != nil || json.Unmarshal(b, &s) != nil || time.Since(s.At) > 24*time.Hour {
			continue
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out
}
