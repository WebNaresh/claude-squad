package whatsapp

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func leadSetup(t *testing.T) (string, *time.Time, *[]leadPush) {
	project, _, now := campSetup(t)
	pb := filepath.Join(project, SupportDoc)
	b, _ := os.ReadFile(pb)
	_ = os.WriteFile(pb, append(b, []byte("\nowner-status: https://admin.test/api/mcp/owner-status\nlead-status: https://admin.test/api/mcp/lead-status\n")...), 0o600)
	_ = writeJSON(filepath.Join(Dir(), "owner-status.json"), map[string]string{"https://admin.test/api/mcp/owner-status": "k"})
	var got []leadPush
	oldSet, oldRun := leadStatusSet, leadPushRun
	leadStatusSet = func(p leadPush) error { got = append(got, p); return nil }
	leadPushRun = func(f func()) { f() }
	t.Cleanup(func() { leadStatusSet, leadPushRun = oldSet, oldRun })
	return project, now, &got
}

// A reply writes talking once; a price question writes interested, hot;
// "later" writes the date; "stop" writes not interested.
func TestLeadStatusPushes(t *testing.T) {
	project, now, got := leadSetup(t)
	key := "919000000001@s.whatsapp.net"
	sent := now.Add(-3 * time.Hour)
	_ = changeCamp(func(s *campState) {
		s.Leads[key] = &CampLead{Key: key, Name: "Ravi", Project: project, Step: 1, NextAt: now.Add(48 * time.Hour),
			Sent: []CampMsg{{Step: 1, At: sent, Text: "kitni seats hain sir"}}}
	})
	storeMessages(key, Record{ID: "1", At: sent.Add(time.Minute), Text: "40 seats hain"})
	settleCampaign()
	settleCampaign()
	// first its row ("new"), then talking once
	if len(*got) != 2 || (*got)[0].Status != "new" || (*got)[1].Status != "talking" || (*got)[1].Name != "Ravi" {
		t.Fatalf("after a reply: %+v", *got)
	}
	storeMessages(key, Record{ID: "2", At: sent.Add(2 * time.Minute), Text: "price kitna hai?"})
	settleCampaign()
	settleCampaign()
	if len(*got) != 3 || (*got)[2].Status != "interested" || (*got)[2].Priority != "hot" {
		t.Fatalf("after a price ask: %+v", *got)
	}
	later := time.Date(2027, 6, 1, 11, 0, 0, 0, ist)
	scheduleLater(key, later, "exams first")
	if len(*got) != 4 || (*got)[3].Status != "later" || !(*got)[3].At.Equal(later) {
		t.Fatalf("after later: %+v", *got)
	}
	k2 := "919000000002@s.whatsapp.net"
	_ = changeCamp(func(s *campState) {
		s.Leads[k2] = &CampLead{Key: k2, Name: "Sona", Project: project, Step: 1, Sent: []CampMsg{{Step: 1, At: sent}}}
	})
	storeMessages(k2, Record{ID: "3", At: sent.Add(time.Minute), Text: "stop sending messages"})
	settleCampaign()
	last := (*got)[len(*got)-1]
	if last.Status != "not_interested" || last.Key != k2 {
		t.Fatalf("after stop: %+v", *got)
	}
}

// A hand edit in the admin wins before a follow-up.
func TestAdminSays(t *testing.T) {
	project, now, _ := leadSetup(t)
	key := "919000000003@s.whatsapp.net"
	_ = changeCamp(func(s *campState) {
		s.Leads[key] = &CampLead{Key: key, Name: "Amit", Project: project, Step: 1, NextAt: *now}
	})
	old := leadStatusGet
	t.Cleanup(func() { leadStatusGet = old })
	at := now.AddDate(0, 3, 0)
	leadStatusGet = func(_, _ string) (LeadStatus, error) {
		return LeadStatus{Found: true, Status: "later", NextAt: at.Format(time.RFC3339)}, nil
	}
	l := readCamp().Leads[key]
	if act, _ := adminSays(l); act != "wait" {
		t.Fatalf("later: %q", act)
	}
	if x := readCamp().Leads[key]; !x.NextAt.Equal(at) || !x.LaterAt.Equal(at) {
		t.Errorf("next %v later %v", x.NextAt, x.LaterAt)
	}
	leadStatusGet = func(_, _ string) (LeadStatus, error) {
		return LeadStatus{Found: true, Status: "not_interested"}, nil
	}
	if act, _ := adminSays(l); act != "stop" || readCamp().Leads[key].Stopped == "" {
		t.Errorf("not interested must stop the lead")
	}
	leadStatusGet = func(_, _ string) (LeadStatus, error) { return LeadStatus{Found: true, Status: "talking"}, nil }
	if act, _ := adminSays(l); act != "" {
		t.Errorf("talking must not hold a follow-up")
	}
}

// No lead-status line: nothing is written or remembered.
func TestLeadStatusNoRoute(t *testing.T) {
	project, _, _ := campSetup(t)
	l := &CampLead{Key: "91x@s.whatsapp.net", Project: project}
	if ps := pushOnce(l, leadPush{Status: "talking"}, "talking"); ps != nil || l.Pushed != "" {
		t.Errorf("pushed %v", ps)
	}
}

// Several follow-ups due: the one who asked the price lately goes first.
func TestHotFirst(t *testing.T) {
	_, now, _ := leadSetup(t)
	today := now.In(ist).Format("2006-01-02")
	s := campState{Leads: map[string]*CampLead{
		"a": {Key: "a", Step: 2, Added: now.Add(-72 * time.Hour), NextAt: now.Add(-time.Hour)},
		"b": {Key: "b", Step: 1, Added: now.Add(-24 * time.Hour), NextAt: now.Add(-time.Hour), Pushed: "interested:" + today},
	}}
	if l, why := pickCampLead(s, *now); l == nil || l.Key != "b" {
		t.Fatalf("picked %+v (%s), want the hot lead", l, why)
	}
	if leadHot(&CampLead{Pushed: "interested:2026-12-01"}, *now) {
		t.Error("a 2-week-old price ask is not hot")
	}
}

// The owner-status key goes only to an https lead-status route in the same
// admin folder.
func TestLeadStatusRouteScope(t *testing.T) {
	project, _, _ := campSetup(t)
	_ = writeJSON(filepath.Join(Dir(), "owner-status.json"), map[string]string{"https://admin.test/api/mcp/owner-status": "k"})
	pb := filepath.Join(project, SupportDoc)
	base, _ := os.ReadFile(pb)
	for route, want := range map[string]string{
		"https://admin.test/api/mcp/lead-status": "k",
		"http://admin.test/api/mcp/lead-status":  "",
		"https://admin.test/other/lead-status":   "",
		"https://evil.test/api/mcp/lead-status":  "",
	} {
		_ = os.WriteFile(pb, append(append([]byte{}, base...), []byte("\nlead-status: "+route+"\n")...), 0o600)
		if _, k := leadStatusRoute(project); k != want {
			t.Errorf("%s: key %q, want %q", route, k, want)
		}
	}
}

// A new sign-up (Prashant, 2026-12-16) gets a row in the admin's lead list
// before any reply; a stopped lead doesn't.
func TestSignupListedInAdmin(t *testing.T) {
	project, now, _ := leadSetup(t)
	got := []leadPush{}
	leadStatusSet = func(p leadPush) error { got = append(got, p); return nil }
	_ = changeCamp(func(s *campState) {
		s.Leads["919980540821@s.whatsapp.net"] = &CampLead{Key: "919980540821@s.whatsapp.net", Name: "Prashant", Project: project, Source: "signup", Added: *now, NextAt: *now}
		s.Leads["919000000020@s.whatsapp.net"] = &CampLead{Key: "919000000020@s.whatsapp.net", Project: project, Stopped: "paid"}
	})
	settleCampaign()
	settleCampaign()
	if len(got) != 1 || got[0].Name != "Prashant" || got[0].Status != "new" {
		t.Fatalf("pushed %+v", got)
	}
}

// A write that fails is tried again; a batch is one feed line.
func TestLeadPushRetry(t *testing.T) {
	project, now, _ := leadSetup(t)
	fail := true
	var ok []string
	leadStatusSet = func(p leadPush) error {
		if fail {
			return fmt.Errorf("502")
		}
		ok = append(ok, p.Name)
		return nil
	}
	_ = changeCamp(func(s *campState) {
		s.Leads["91a@s.whatsapp.net"] = &CampLead{Key: "91a@s.whatsapp.net", Name: "A", Project: project, Added: *now, NextAt: now.Add(time.Hour)}
	})
	settleCampaign()
	if readCamp().Leads["91a@s.whatsapp.net"].Pushed != "" {
		t.Fatal("a failed write must be tried again")
	}
	fail = false
	settleCampaign()
	if len(ok) != 1 || readCamp().Leads["91a@s.whatsapp.net"].Pushed != "new" {
		t.Fatalf("retry: %v", ok)
	}
}
