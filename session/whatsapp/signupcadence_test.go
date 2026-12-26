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
	// Old leads: the next day at the earliest, in the 10:00-12:00 slot
	// (user, 2026-12-17: first gap 1-2 days, follow-ups in the morning).
	if n := old.nextAt(*now, 1); n.Sub(*now) < 20*time.Hour || n.In(ist).Hour() < 10 || n.In(ist).Hour() >= 12 {
		t.Errorf("old lead's next message at %v: must be a later morning", n.In(ist))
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

// Nothing goes before 10:00; then a night sign-up is welcomed first (user,
// 2026-12-26: "not at morning 7", it was 08:00).
func TestNightSignupWelcomedAtTen(t *testing.T) {
	project, now, _ := leadSetup(t)
	*now = time.Date(2026, 12, 16, 8, 24, 0, 0, ist)
	sent := []string{}
	campQueue = func(to, text string) error { sent = append(sent, to); return nil }
	_ = changeCamp(func(s *campState) {
		s.Leads["919980540821@s.whatsapp.net"] = &CampLead{Key: "919980540821@s.whatsapp.net", Name: "Prashant", Project: project, Source: "signup",
			Added: now.Add(-7 * time.Hour), NextAt: now.Add(-7 * time.Hour)}
		s.Leads["919000000030@s.whatsapp.net"] = &CampLead{Key: "919000000030@s.whatsapp.net", Project: project, Source: "import", NextAt: now.Add(-time.Hour)}
	})
	r := &Runner{Log: t.Logf, Projects: func() []string { return []string{project} }}
	r.campaignTick(func(string) (bool, error) { return true, nil })
	if len(sent) != 0 {
		t.Fatalf("at 08:24 sent %v, want nothing", sent)
	}
	*now = time.Date(2026, 12, 16, 10, 1, 0, 0, ist)
	r.campaignTick(func(string) (bool, error) { return true, nil })
	if len(sent) != 1 || sent[0] != "919980540821@s.whatsapp.net" {
		t.Fatalf("at 10:01 sent %v, want the sign-up's welcome first", sent)
	}
}
