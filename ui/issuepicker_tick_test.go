package ui

import (
	"testing"

	"claude-squad/session"
)

// The picker ticks as many issues as there are free session slots: limit 6
// with 3 running ticks 3, none free ticks nothing (not the default 5).
func TestTickLimitFreeSlots(t *testing.T) {
	var issues []session.Issue
	for i := 1; i <= 10; i++ {
		issues = append(issues, session.Issue{Number: i})
	}
	for _, c := range []struct{ tick, want int }{{3, 3}, {-1, 0}, {0, IssuePickDefault}} {
		p := NewIssuePicker("p", "p")
		p.TickLimit = c.tick
		p.SetIssues(issues, nil, nil)
		if got := len(p.Selected()); got != c.want {
			t.Errorf("TickLimit %d ticked %d, want %d", c.tick, got, c.want)
		}
	}
	// + in the picker: limit 6 → 7 with 3 running ticks 4.
	p := NewIssuePicker("p", "p")
	p.TickLimit = 3
	p.SetIssues(issues, nil, nil)
	p.Retick(4)
	if got := len(p.Selected()); got != 4 {
		t.Errorf("after Retick(4) ticked %d, want 4", got)
	}
}
