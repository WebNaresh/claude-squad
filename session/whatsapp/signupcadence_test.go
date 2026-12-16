package whatsapp

import (
	"testing"
	"time"
)

// A new sign-up hears from us through the 14-day trial (days 1, 2, 4, 7, 10,
// 13 after the welcome), ahead of old leads; an old lead keeps the slow
// schedule.
func TestSignupCadence(t *testing.T) {
	_, now, _ := leadSetup(t)
	su := &CampLead{Key: "s", Source: "signup"}
	old := &CampLead{Key: "o", Source: "import"}
	day0 := now.In(ist)
	want := []int{1, 2, 4, 7, 10, 13}
	at := day0
	for step := 1; step <= 6; step++ {
		at = su.nextAt(at, step)
		if d := int(at.Sub(time.Date(day0.Year(), day0.Month(), day0.Day(), 0, 0, 0, 0, ist)).Hours() / 24); d != want[step-1] {
			t.Errorf("message %d on day %d, want %d", step+1, d, want[step-1])
		}
	}
	if su.maxSteps() != 7 || old.maxSteps() != campMaxSteps || su.nudgeGap(0) != 24*time.Hour {
		t.Errorf("sign-up steps %d, old %d, first nudge %v", su.maxSteps(), old.maxSteps(), su.nudgeGap(0))
	}
	if g := old.nextAt(*now, 1).Sub(*now); g < 24*time.Hour {
		t.Errorf("old lead's next message in %v: must stay days apart", g)
	}
	// a sign-up's follow-up is picked ahead of the pacing, once a day at most
	s := campState{Leads: map[string]*CampLead{
		"919000000010@s.whatsapp.net": {Key: "919000000010@s.whatsapp.net", Source: "signup", Step: 2, NextAt: now.Add(-time.Minute),
			Sent: []CampMsg{{Step: 1, At: now.Add(-50 * time.Hour)}, {Step: 2, At: now.Add(-26 * time.Hour)}}},
	}}
	if l, _ := pickSignup(s, *now); l == nil {
		t.Fatal("a due sign-up follow-up was not picked")
	}
	s.Leads["919000000010@s.whatsapp.net"].Sent[1].At = now.Add(-2 * time.Hour)
	if l, _ := pickSignup(s, *now); l != nil {
		t.Error("two messages in one day")
	}
}
