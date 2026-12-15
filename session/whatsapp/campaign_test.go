package whatsapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// campSetup: a temp cs home, a project with a campaign playbook, a fixed
// clock inside sending hours, and a recorded fake send.
func campSetup(t *testing.T) (project string, sent *[]string, now *time.Time) {
	t.Helper()
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
	project = t.TempDir()
	_ = os.MkdirAll(filepath.Join(project, "docs"), 0o700)
	_ = os.WriteFile(filepath.Join(project, SupportDoc), []byte("# playbook\ncontacts: abhyasika\nenquiry: I want to know more about my abhyasika, abhyasika software demo\nnever-say: QR, WhatsApp Web, ban\n\n## Campaign\nvideo: https://youtu.be/6jxbWAH6gcE\n"), 0o600)
	n := time.Date(2026, 12, 15, 11, 0, 0, 0, ist)
	now = &n
	oldNow, oldQueue, oldWrite := campNow, campQueue, campaignWrite
	campNow = func() time.Time { return *now }
	var out []string
	sent = &out
	campQueue = func(to, text string) error {
		out = append(out, to+": "+text)
		storeMessages(to, Record{ID: "c" + time.Now().Format("150405.000000"), At: *now, FromMe: true, Text: text})
		return nil
	}
	campaignWrite = func(claude, project string, l *CampLead, examples string) (string, error) {
		return "SEND\nREPLY: Namaskar sir, tumchi abhyasika kiti seats chi ahe?", nil
	}
	t.Cleanup(func() { campNow, campQueue, campaignWrite = oldNow, oldQueue, oldWrite })
	_ = SetCampaign(true)
	return project, sent, now
}

func TestCampPhone(t *testing.T) {
	for in, want := range map[string]string{"98900 02846": "919890002846", "+91-98900-02846": "919890002846", "abc": "", "12345": ""} {
		if got := campPhone(in); got != want {
			t.Errorf("%q: got %q want %q", in, got, want)
		}
	}
}

func TestCampHoursAndGaps(t *testing.T) {
	day := time.Date(2026, 12, 15, 0, 0, 0, 0, ist)
	for h, want := range map[int]bool{9: false, 10: true, 14: true, 19: true, 20: false, 22: false} {
		if got := campInHours(day.Add(time.Duration(h) * time.Hour)); got != want {
			t.Errorf("%d:00 in hours = %v", h, got)
		}
	}
	for step := 1; step <= 3; step++ {
		for i := 0; i < 50; i++ {
			n := campNextAt(day.Add(11*time.Hour), step)
			if !campInHours(n) {
				t.Fatalf("step %d: next %v outside hours", step, n)
			}
			g := campGaps[step-1]
			d := int(n.Sub(day).Hours() / 24)
			if d < g[0] || d > g[1] {
				t.Fatalf("step %d: %d days, want %d-%d", step, d, g[0], g[1])
			}
		}
	}
}

func TestStopWords(t *testing.T) {
	for _, s := range []string{"STOP", "not interested", "nako sir", "please don't message", "नको", "nahi chahiye bhai"} {
		if !stopRe.MatchString(s) {
			t.Errorf("not caught: %q", s)
		}
	}
	for _, s := range []string{"40 seats ahe", "demo pathva", "kiti price ahe?"} {
		if stopRe.MatchString(s) {
			t.Errorf("caught: %q", s)
		}
	}
}

func TestCampGuardLinks(t *testing.T) {
	project, _, _ := campSetup(t)
	if g := campGuard("video bagha: https://youtu.be/6jxbWAH6gcE", project); g != "" {
		t.Errorf("playbook link held: %s", g)
	}
	if g := campGuard("bagha https://evil.example/x", project); !strings.Contains(g, "not in the playbook") {
		t.Errorf("unknown link passed: %q", g)
	}
	if g := campGuard("scan the qr code sir", project); !strings.Contains(g, "never-say") {
		t.Errorf("never-say word passed: %q", g)
	}
	if g := campGuard("bank details sathi banner bagha", project); g != "" {
		t.Errorf("whole words only: %q", g)
	}
	if g := campGuard("ho gaya, #3951 madhe", project); g == "" {
		t.Error("issue number passed")
	}
}

// An enquiry chat is enrolled, linked in auto mode and messaged once; it is
// not messaged again until its gap passed; a reply makes it a conversation
// (follow-ups only after it goes quiet, TestTalkingFollowUps).
func TestCampaignSendsOnceThenStopsOnReply(t *testing.T) {
	project, sent, now := campSetup(t)
	key := "919890002846@s.whatsapp.net"
	storeMessages(key, Record{ID: "e1", At: now.Add(-90 * 24 * time.Hour), Text: "I want to know more about my abhyasika Software!"})
	r := &Runner{Projects: func() []string { return []string{project} }}

	r.campaignTick(nil)
	if len(*sent) != 1 || !strings.HasPrefix((*sent)[0], key) {
		t.Fatalf("sent %v", *sent)
	}
	l := readCamp().Leads[key]
	if l == nil || l.Step != 1 || l.Sending || !l.NextAt.After(*now) {
		t.Fatalf("lead after send: %+v", l)
	}
	linked := false
	for _, x := range ReadLinks() {
		if x.JID == key && x.Mode == "auto" && x.Project == project {
			linked = true
		}
	}
	if !linked {
		t.Error("chat not linked in auto mode: their reply would get no answer")
	}
	if !inCampaign(key) {
		t.Error("leads.go would nudge a campaign chat too")
	}

	*now = now.Add(time.Hour) // past the 5-20 min gap, but the lead's next is days away
	r.campaignTick(nil)
	if len(*sent) != 1 {
		t.Fatalf("messaged again too soon: %v", *sent)
	}

	storeMessages(key, Record{ID: "r1", At: now.Add(time.Minute), Text: "40 seats ahe sir"})
	*now = now.Add(24 * time.Hour) // a reply turns it into a conversation: no follow-up while it is fresh
	r.campaignTick(nil)
	if len(*sent) != 1 {
		t.Fatalf("messaged a day after they replied: %v", *sent)
	}
	l = readCamp().Leads[key]
	if l.Stopped != "" || !l.Talking || !l.Sent[0].Reply {
		t.Errorf("reply not recorded: %+v", l)
	}
	if !strings.Contains(campExamples(readCamp(), project), "kiti seats") {
		t.Error("a message that got a reply is not shown as what works")
	}
}

func TestCampaignStopWordAndNightAndOff(t *testing.T) {
	project, sent, now := campSetup(t)
	key := "919800000201@s.whatsapp.net"
	storeMessages(key, Record{ID: "e1", At: now.Add(-24 * time.Hour), Text: "abhyasika software demo please"})
	r := &Runner{Projects: func() []string { return []string{project} }}

	night := time.Date(2026, 12, 14, 22, 30, 0, 0, ist)
	saved := *now
	*now = night
	r.campaignTick(nil)
	if len(*sent) != 0 {
		t.Fatal("sent at night")
	}
	*now = saved
	_ = SetCampaign(false)
	r.campaignTick(nil)
	if len(*sent) != 0 {
		t.Fatal("sent while off")
	}
	_ = SetCampaign(true)
	r.campaignTick(nil)
	if len(*sent) != 0 {
		t.Fatal("messaged a chat that was talking yesterday")
	}
	*now = now.Add(2 * 24 * time.Hour)
	r.campaignTick(nil)
	if len(*sent) != 1 {
		t.Fatalf("not sent in hours: %v", *sent)
	}
	storeMessages(key, Record{ID: "s1", At: now.Add(time.Minute), Text: "nako sir"})
	*now = now.Add(5 * 24 * time.Hour)
	r.campaignTick(nil)
	if l := readCamp().Leads[key]; l.Stopped != "stop asked" || len(*sent) != 1 {
		t.Errorf("stop word: %+v, sent %v", l, *sent)
	}
}

// A crash between "sending" and the result counts as sent: never twice.
func TestCampaignCrashMidSendNeverDoubles(t *testing.T) {
	project, _, now := campSetup(t)
	key := "919800000301@s.whatsapp.net"
	_ = changeCamp(func(s *campState) {
		s.Leads[key] = &CampLead{Key: key, Project: project, Source: "import", Added: *now, NextAt: *now, Sending: true}
	})
	settleCampaign()
	l := readCamp().Leads[key]
	if l.Sending || l.Step != 1 || !l.NextAt.After(*now) {
		t.Errorf("after crash: %+v", l)
	}
}

func TestCampaignCapsAndImport(t *testing.T) {
	project, sent, now := campSetup(t)
	csv := "phone,name,status,note\n9800000001,A,trial expired,signed up Oct\n98000 00002,B,paid,\nbad,C,,\n+91 98000 00015,D,skip: in-app follow-up,\n"
	for i := 3; i <= 14; i++ {
		csv += "98000000" + []string{"03", "04", "05", "06", "07", "08", "09", "10", "11", "12", "13", "14"}[i-3] + ",N,unpaid,\n"
	}
	res, err := ImportCampaign(strings.NewReader(csv), project)
	if err != nil || res.Added != 13 || res.Paid != 1 || res.Skipped != 1 || res.Bad != 1 {
		t.Fatalf("import %+v %v", res, err)
	}
	r := &Runner{Projects: func() []string { return []string{project} }}
	for i := 0; i < 40; i++ {
		_ = changeCamp(func(s *campState) { s.NextSend = time.Time{} })
		r.campaignTick(func(string) (bool, error) { return true, nil })
		*now = now.Add(time.Minute)
	}
	if len(*sent) != campDBNewPerDay {
		t.Errorf("imported (cold) people messaged in a day: %d, want %d", len(*sent), campDBNewPerDay)
	}
	for _, s := range *sent {
		if strings.HasPrefix(s, "919800000002@") || strings.HasPrefix(s, "919800000015@") {
			t.Error("paid or skipped number messaged")
		}
	}
	// re-import marks a running lead paid
	_, _ = ImportCampaign(strings.NewReader("9800000014,N,paid,\n"), project)
	if l := readCamp().Leads["919800000014@s.whatsapp.net"]; l.Stopped != "paid" {
		t.Errorf("re-import paid: %+v", l)
	}
	_, _ = ImportCampaign(strings.NewReader("9800000013,N,skip: in-app follow-up,\n"), project)
	if l := readCamp().Leads["919800000013@s.whatsapp.net"]; l.Stopped != "in-app follow-up" {
		t.Errorf("re-import skip: %+v", l)
	}
	// a number not on WhatsApp is dropped, not messaged
	*now = now.Add(24 * time.Hour)
	_ = changeCamp(func(s *campState) { s.NextSend = time.Time{} })
	before := len(*sent)
	r.campaignTick(func(string) (bool, error) { return false, nil })
	if len(*sent) != before {
		t.Error("messaged a number that is not on WhatsApp")
	}
}

func TestCampaignSkipsLinkedAndResumes(t *testing.T) {
	project, _, now := campSetup(t)
	cust, lead := "919800000401@s.whatsapp.net", "919800000402@s.whatsapp.net"
	for _, k := range []string{cust, lead} {
		storeMessages(k, Record{ID: k, At: now.Add(-5 * 24 * time.Hour), Text: "I want to know more about my abhyasika"})
	}
	_ = SetLink(Link{JID: cust, Name: "customer", Project: project, Mode: "auto", Team: true})
	enrolEnquiries([]string{project})
	if readCamp().Leads[cust] != nil || readCamp().Leads[lead] == nil {
		t.Fatal("a team chat was enrolled, or the lead was not")
	}
	StopCampaign(lead, "stopped by you")
	if inCampaign(lead) || !ResumeCampaign(lead) || !inCampaign(lead) {
		t.Error("stop / resume")
	}
	if ResumeCampaign(cust) {
		t.Error("resumed a chat that was never in the campaign")
	}
}

func TestCampaignSkipsTeammatesAndUnlinked(t *testing.T) {
	project, sent, now := campSetup(t)
	mate, gone, lead := "919800000501@s.whatsapp.net", "919800000502@s.whatsapp.net", "919800000503@s.whatsapp.net"
	for _, k := range []string{mate, gone, lead} {
		storeMessages(k, Record{ID: k, At: now.Add(-5 * 24 * time.Hour), Text: "I want to know more about my abhyasika"})
	}
	_ = changeAuto(func(st *autoState) { st.Never = append(st.Never, gone) })
	old := campTeam
	campTeam = func() map[string]bool { return map[string]bool{} }
	t.Cleanup(func() { campTeam = old })
	enrolEnquiries([]string{project})
	if readCamp().Leads[gone] != nil {
		t.Error("a chat you unlinked was enrolled")
	}
	// found to be a teammate after enrolling (members read later)
	campTeam = func() map[string]bool { return map[string]bool{"919800000501": true} }
	r := &Runner{Projects: func() []string { return []string{project} }}
	for i := 0; i < 3; i++ {
		_ = changeCamp(func(s *campState) { s.NextSend = time.Time{} })
		r.campaignTick(nil)
	}
	for _, x := range *sent {
		if strings.HasPrefix(x, mate) {
			t.Fatal("messaged a teammate")
		}
	}
	if l := readCamp().Leads[mate]; l == nil || l.Stopped != "teammate" || ResumeCampaign(mate) {
		t.Errorf("teammate: %+v", l)
	}
	if len(*sent) != 1 || !strings.HasPrefix((*sent)[0], lead) {
		t.Errorf("sent %v", *sent)
	}
}
