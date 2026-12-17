package whatsapp

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

const signupAlertText = "Hello Admin, new library just registered on Abhyasika platform. Details below for your review.\n\n" +
	"Owner Name: Sharangdhar\nLibrary Name: PINAKPANI ABHYASIKA\nOwner Phone: +919404722882\nOwner Email: Not provided\n" +
	"Selected Plan: STANDARD\nLibrary Subdomain: pinakpani-abhyasika.myabhyasika.in\nRegistered At: 15 Dec 2026, 11:45 am (Phone sign-up)\n\n" +
	"Tap below to open this library in the admin panel."

func alertEvt(msg *waE2E.Message) *events.Message { return alertFrom("919000000999", msg) }

func alertFrom(num string, msg *waE2E.Message) *events.Message {
	from := types.NewJID(num, types.DefaultUserServer)
	return &events.Message{Info: types.MessageInfo{MessageSource: types.MessageSource{Chat: from, Sender: from}, ID: "A1", Timestamp: time.Now()}, Message: msg}
}

func templateAlert(text string) *waE2E.Message {
	return &waE2E.Message{TemplateMessage: &waE2E.TemplateMessage{
		HydratedTemplate: &waE2E.TemplateMessage_HydratedFourRowTemplate{HydratedContentText: proto.String(text)},
	}}
}

func TestParseCampMultiLine(t *testing.T) {
	ok, text, _ := parseCamp("SEND\nREPLY: PINAKPANI join kelyabaddal dhanyavad sir\n1. admission\n2. seats\nvideo: https://youtu.be/EY4uN1joaGY\nkiti seats ahet?")
	if !ok || strings.Count(text, "\n") != 4 || !strings.HasSuffix(text, "kiti seats ahet?") {
		t.Fatalf("%v %q", ok, text)
	}
	if ok, _, why := parseCamp("SKIP\nWHY: already a customer"); ok || why != "already a customer" {
		t.Fatal("skip")
	}
}

func TestParseSignup(t *testing.T) {
	phone, name, note, ok := parseSignup(signupAlertText)
	if !ok || phone != "919404722882" || name != "Sharangdhar" || !strings.Contains(note, "PINAKPANI ABHYASIKA") ||
		!strings.Contains(note, "STANDARD") || strings.Contains(note, "Email") {
		t.Fatalf("%q %q %q %v", phone, name, note, ok)
	}
	if _, _, _, ok := parseSignup("Owner Name: x\nLibrary Name: y"); ok {
		t.Error("no phone accepted")
	}
}

func TestSignupWelcomedAtOnce(t *testing.T) {
	project, sent, now := campSetup(t)
	pb := filepath.Join(project, SupportDoc)
	b, _ := os.ReadFile(pb)
	_ = os.WriteFile(pb, append(b, []byte("signup-alert: new library just registered\nsignup-alert-from: +91 90000 00999\n")...), 0o600)
	_ = SetCampaignMode("signups")
	r := &Runner{Log: t.Logf, Projects: func() []string { return []string{project} }}

	// A typed copy of the alert is plain text: never trusted.
	if r.signupAlert(alertEvt(&waE2E.Message{Conversation: proto.String(signupAlertText)})) {
		t.Fatal("plain text alert enrolled")
	}
	// The same template from any other number is a forgery.
	if r.signupAlert(alertFrom("919111111111", templateAlert(signupAlertText))) {
		t.Fatal("alert from an unknown number enrolled")
	}
	// Caps used up and the pacing gap not over: a sign-up still goes now.
	_ = changeCamp(func(s *campState) {
		s.NextSend = now.Add(time.Hour)
		for i := 0; i < campSendsPerDay; i++ {
			s.Sends = append(s.Sends, stamp{Chat: "x", At: *now, Issue: 1})
		}
		s.Leads["919800000001@s.whatsapp.net"] = &CampLead{Key: "919800000001@s.whatsapp.net", Project: project, Source: "import", Added: *now, NextAt: *now}
	})
	if !r.signupAlert(alertEvt(templateAlert(signupAlertText))) {
		t.Fatal("alert not enrolled")
	}
	if !fileExists(campRequest()) {
		t.Error("runner not asked to look now")
	}
	r.campaignTick(func(string) (bool, error) { return true, nil })
	if len(*sent) != 1 || !strings.HasPrefix((*sent)[0], "919404722882@") {
		t.Fatalf("welcome not sent at once: %v", *sent)
	}
	l := readCamp().Leads["919404722882@s.whatsapp.net"]
	if l.Step != 1 || l.Source != "signup" || l.Name != "Sharangdhar" {
		t.Fatalf("lead: %+v", l)
	}
	// signups mode: the imported lead still waits for "on".
	*now = now.Add(2 * time.Hour)
	_ = changeCamp(func(s *campState) { s.NextSend, s.Sends = time.Time{}, nil })
	r.campaignTick(func(string) (bool, error) { return true, nil })
	if len(*sent) != 1 {
		t.Fatalf("signups mode sent to an import: %v", *sent)
	}
	// The same alert again does not restart them.
	r.signupAlert(alertEvt(templateAlert(signupAlertText)))
	if readCamp().Leads["919404722882@s.whatsapp.net"].Step != 1 {
		t.Fatal("re-enrolled")
	}
	// The DB export later marks them "in-app follow-up": the welcome sequence goes on.
	_, _ = ImportCampaign(strings.NewReader("919404722882,Sharangdhar,skip: in-app follow-up,\n"), project)
	if l := readCamp().Leads["919404722882@s.whatsapp.net"]; l.Stopped != "" {
		t.Fatalf("import skip stopped a sign-up: %+v", l)
	}
}

func TestSignupAtNightWaitsForMorning(t *testing.T) {
	project, sent, now := campSetup(t)
	pb := filepath.Join(project, SupportDoc)
	b, _ := os.ReadFile(pb)
	_ = os.WriteFile(pb, append(b, []byte("signup-alert: new library just registered\nsignup-alert-from: +91 90000 00999\n")...), 0o600)
	*now = time.Date(2026, 12, 15, 23, 10, 0, 0, ist)
	r := &Runner{Log: t.Logf, Projects: func() []string { return []string{project} }}
	r.signupAlert(alertEvt(templateAlert(signupAlertText)))
	r.campaignTick(func(string) (bool, error) { return true, nil })
	if len(*sent) != 0 {
		t.Fatal("sent at night")
	}
	*now = time.Date(2026, 12, 16, 10, 1, 0, 0, ist)
	r.campaignTick(func(string) (bool, error) { return true, nil })
	if len(*sent) != 1 {
		t.Fatal("not sent in the morning")
	}
}

func TestTheyWrote(t *testing.T) {
	project, _, now := campSetup(t)
	k := "919800000077@s.whatsapp.net"
	if theyWrote(k, project) {
		t.Fatal("empty chat")
	}
	storeMessages(k, Record{ID: "b1", At: *now, Text: "I want to know more about my abhyasika Software!"})
	storeMessages(k, Record{ID: "b2", At: *now, FromMe: true, Text: "namaskar"})
	if theyWrote(k, project) {
		t.Fatal("button text counted as their language")
	}
	storeMessages(k, Record{ID: "b3", At: *now, Text: "mala fees cha option pahije"})
	if !theyWrote(k, project) {
		t.Fatal("their own message not counted")
	}
}

func TestCampaignReplyRule(t *testing.T) {
	project, _, now := campSetup(t)
	k := "919800000088@s.whatsapp.net"
	if campaignReplyRule(k) != "" {
		t.Fatal("not a lead")
	}
	_ = changeCamp(func(s *campState) {
		s.Leads[k] = &CampLead{Key: k, Project: project, Source: "signup", Note: "just signed up", Talking: true,
			Sent: []CampMsg{{Step: 1, At: *now, Text: "kitni seats?"}}}
	})
	if r := campaignReplyRule(k); !strings.Contains(r, "objection") || !strings.Contains(r, "Never assume they use Abhyasika") {
		t.Fatalf("rule: %q", r)
	}
	_ = changeCamp(func(s *campState) { s.Leads[k].Stopped = "stop asked" })
	if campaignReplyRule(k) != "" {
		t.Fatal("chatting up someone who said stop")
	}
	_ = changeCamp(func(s *campState) { s.Leads[k].Stopped = "" })
	*now = now.Add(15 * 24 * time.Hour)
	if campaignReplyRule(k) != "" {
		t.Fatal("old campaign message still treated as live")
	}
}

func TestTalkingFollowUps(t *testing.T) {
	project, sent, now := campSetup(t)
	n := 0
	campaignWrite = func(claude, project string, l *CampLead, examples string) (string, error) {
		n++
		return fmt.Sprintf("SEND\nREPLY: message number %d for this owner today sir", n), nil
	}
	k := "919800000099@s.whatsapp.net"
	_ = changeCamp(func(s *campState) {
		s.Leads[k] = &CampLead{Key: k, Name: "Sharangdhar", Project: project, Source: "whatsapp", Added: *now, NextAt: now.Add(time.Hour)} // an old lead: a sign-up is nudged faster (TestSignupCadence)
	})
	r := &Runner{Log: t.Logf, Projects: func() []string { return []string{project} }}
	_ = changeCamp(func(s *campState) { s.Leads[k].NextAt = *now })
	r.campaignTick(func(string) (bool, error) { return true, nil }) // welcome
	if len(*sent) != 1 {
		t.Fatalf("welcome: %v", *sent)
	}
	// They answer "126" an hour later; the auto-reply answers them.
	*now = now.Add(time.Hour)
	storeMessages(k, Record{ID: "t1", At: *now, Text: "126"})
	storeMessages(k, Record{ID: "t2", At: now.Add(time.Minute), FromMe: true, Text: "126 seats, badiya sir"})
	settleCampaign()
	l := readCamp().Leads[k]
	// Next follow-up: the next morning, 10:00-12:00 IST (user, 2026-12-17).
	day := func(t time.Time) time.Time { y, m, d := t.In(ist).Date(); return time.Date(y, m, d, 0, 0, 0, 0, ist) }
	if l.Stopped != "" || !l.Talking || l.Nudges != 0 || !day(l.NextAt).Equal(day(now.AddDate(0, 0, 1))) || l.NextAt.In(ist).Hour() < 10 || l.NextAt.In(ist).Hour() >= 12 {
		t.Fatalf("after reply: %+v", l)
	}
	// Before that morning: nothing. After it: follow-up 1.
	*now = day(now.AddDate(0, 0, 1)).Add(9*time.Hour + 30*time.Minute)
	_ = changeCamp(func(s *campState) { s.NextSend = time.Time{} })
	r.campaignTick(func(string) (bool, error) { return true, nil })
	if len(*sent) != 1 {
		t.Fatal("followed up before the morning slot")
	}
	*now = now.Add(3 * time.Hour)
	r.campaignTick(func(string) (bool, error) { return true, nil })
	if len(*sent) != 2 || readCamp().Leads[k].Nudges != 1 {
		t.Fatalf("follow-up 1: %v %+v", *sent, readCamp().Leads[k])
	}
	// Next one waits 2 days, not 1.
	*now = now.Add(24 * time.Hour)
	_ = changeCamp(func(s *campState) { s.NextSend = time.Time{} })
	settleCampaign()
	r.campaignTick(func(string) (bool, error) { return true, nil })
	if len(*sent) != 2 {
		t.Fatal("second follow-up after 1 day")
	}
	// They reply: count resets; "stop" ends it.
	storeMessages(k, Record{ID: "t3", At: *now, Text: "seat layout ho gaya"})
	settleCampaign()
	if readCamp().Leads[k].Nudges != 0 {
		t.Fatal("reply did not reset follow-ups")
	}
	storeMessages(k, Record{ID: "t4", At: now.Add(time.Hour), Text: "ab message mat bhejo"})
	settleCampaign()
	if readCamp().Leads[k].Stopped != "stop asked" {
		t.Fatalf("stop: %+v", readCamp().Leads[k])
	}
}

func TestTalkingStopsAfterFourUnanswered(t *testing.T) {
	project, _, now := campSetup(t)
	k := "919800000098@s.whatsapp.net"
	_ = changeCamp(func(s *campState) {
		s.Leads[k] = &CampLead{Key: k, Project: project, Source: "whatsapp", Talking: true, Nudges: campMaxNudges,
			Sent: []CampMsg{{Step: 5, At: *now}}}
	})
	storeMessages(k, Record{ID: "u1", At: now.Add(-time.Hour), Text: "126"})
	settleCampaign()
	if readCamp().Leads[k].Stopped != "no answer" {
		t.Fatalf("%+v", readCamp().Leads[k])
	}
}

func TestOwnerStatusStopsPaidAndFeedsProgress(t *testing.T) {
	project, sent, now := campSetup(t)
	paid := map[string]bool{"919800000201": true}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-mcp-secret") != "K1" {
			http.Error(w, "no", 401)
			return
		}
		ph := r.URL.Query().Get("phone")
		_, _ = w.Write([]byte(`{"found":true,"library":"PINAKPANI","paid":` + strconv.FormatBool(paid[ph]) +
			`,"trialEndsAt":"2026-12-29T00:00:00Z","seats":126,"members":0,"feeRemindersOn":false}`))
	}))
	defer srv.Close()
	pb := filepath.Join(project, SupportDoc)
	b, _ := os.ReadFile(pb)
	_ = os.WriteFile(pb, append(b, []byte("owner-status: "+srv.URL+"/api/owner-status\n")...), 0o600)
	var seen string
	campaignWrite = func(claude, project string, l *CampLead, examples string) (string, error) {
		seen = l.Note
		return "SEND\nREPLY: members add kar liye sir?", nil
	}
	r := &Runner{Log: t.Logf, Projects: func() []string { return []string{project} }}
	add := func(k string) {
		_ = changeCamp(func(s *campState) {
			s.NextSend = time.Time{}
			s.Leads[k] = &CampLead{Key: k, Name: k, Project: project, Source: "signup", Note: "just signed up", Added: *now, NextAt: *now}
		})
	}
	// No key yet: goes by the chat alone.
	add("919800000202@s.whatsapp.net")
	r.campaignTick(func(string) (bool, error) { return true, nil })
	if len(*sent) != 1 || strings.Contains(seen, "right now") {
		t.Fatalf("without a key: %v %q", *sent, seen)
	}
	_ = writeJSON(filepath.Join(Dir(), "owner-status.json"), map[string]string{srv.URL + "/api/owner-status": "K1"})
	add("919800000201@s.whatsapp.net")
	r.campaignTick(func(string) (bool, error) { return true, nil })
	if len(*sent) != 1 || readCamp().Leads["919800000201@s.whatsapp.net"].Stopped != "paid" {
		t.Fatalf("paid owner messaged: %v", *sent)
	}
	add("919800000203@s.whatsapp.net")
	r.campaignTick(func(string) (bool, error) { return true, nil })
	if len(*sent) != 2 || !strings.Contains(seen, "126 seats set up, 0 members added, fee reminders off") || !strings.Contains(seen, "trial ends 29 Dec") {
		t.Fatalf("progress not given to the writer: %q", seen)
	}
	if strings.Contains(readCamp().Leads["919800000203@s.whatsapp.net"].Note, "right now") {
		t.Error("live status saved into the lead's note")
	}
}

func TestLastOursAsked(t *testing.T) {
	_, _, now := campSetup(t)
	k := "919800000066@s.whatsapp.net"
	storeMessages(k, Record{ID: "q1", At: *now, FromMe: true, Text: "kitni seats hain sir?"}, Record{ID: "q2", At: now.Add(time.Minute), Text: "126"})
	if !lastOursAsked(k) {
		t.Fatal("question missed")
	}
	storeMessages(k, Record{ID: "q3", At: now.Add(2 * time.Minute), FromMe: true, Text: "badiya sir, pehla student admit karke dekhiye"})
	if lastOursAsked(k) {
		t.Fatal("statement taken as a question")
	}
}

func TestRepeatedLineHeld(t *testing.T) {
	project, _, now := campSetup(t)
	k := "919800000055@s.whatsapp.net"
	storeMessages(k, Record{ID: "p1", At: *now, FromMe: true, Text: "badiya sir\nkoi bhi sawal ho to kabhi bhi yahin message kar dijiye"})
	if g := campGuard("acha sir\nKoi bhi sawal ho, to kabhi bhi yahin message kar dijiye!", project, k); !strings.Contains(g, "repeats") {
		t.Fatalf("repeat not held: %q", g)
	}
	if g := campGuard("badiya sir\nusme fee reminder WhatsApp pe jaata hai?", project, k); g != "" {
		t.Fatalf("short common line held: %q", g)
	}
}

func TestPauseAllAndChat(t *testing.T) {
	project, sent, now := campSetup(t)
	_ = SetAutoMode("on")
	_ = SetCampaignMode("on")
	if err := PauseAll(); err != nil {
		t.Fatal(err)
	}
	if readAuto().Mode != "off" || CampaignMode() != "off" || Paused().IsZero() || !strings.Contains(CampaignSummary(), "paused") {
		t.Fatalf("pause: %s %s %s", readAuto().Mode, CampaignMode(), CampaignSummary())
	}
	if err := ResumeAll(); err != nil || readAuto().Mode != "on" || CampaignMode() != "on" || !Paused().IsZero() {
		t.Fatalf("resume: %v %s %s", err, readAuto().Mode, CampaignMode())
	}
	// One chat: drafts only, and the campaign leaves it alone.
	k := "919800000044@s.whatsapp.net"
	_ = writeJSON(filepath.Join(Dir(), "chats.json"), []Chat{{JID: k, Name: "Abhishek Test", Saved: true}})
	_ = changeCamp(func(s *campState) {
		s.Leads[k] = &CampLead{Key: k, Name: "Abhishek Test", Project: project, Source: "import", Added: *now, NextAt: *now}
	})
	if _, err := PauseChat("Abhishek Test"); err != nil {
		t.Fatal(err)
	}
	if contactMode(k) != "draft" || readCamp().Leads[k].Stopped != "paused by you" {
		t.Fatalf("chat pause: %q %+v", contactMode(k), readCamp().Leads[k])
	}
	r := &Runner{Log: t.Logf, Projects: func() []string { return []string{project} }}
	r.campaignTick(func(string) (bool, error) { return true, nil })
	if len(*sent) != 0 {
		t.Fatal("paused chat messaged")
	}
	if _, err := ResumeChat("Abhishek Test"); err != nil || contactMode(k) != "auto" || readCamp().Leads[k].Stopped != "" {
		t.Fatalf("chat resume: %v %q %+v", err, contactMode(k), readCamp().Leads[k])
	}
	_ = changeCamp(func(s *campState) { s.NextSend = time.Time{} })
	r.campaignTick(func(string) (bool, error) { return true, nil })
	if len(*sent) != 1 {
		t.Fatal("resumed chat not messaged")
	}
}

func TestPauseEndsWhenSwitchedOnElsewhere(t *testing.T) {
	campSetup(t)
	_ = SetAutoMode("on")
	_ = PauseAll()
	_ = writeJSON(pausePath(), pauseState{Auto: "on", Campaign: "on", At: time.Now().Add(-time.Minute)})
	_ = SetAutoMode("dry") // the user turned auto-reply back on by command
	if !Paused().IsZero() {
		t.Fatal("still shown as paused")
	}
	if err := ResumeAll(); err == nil {
		t.Fatal("resume restored stale modes")
	}
}
