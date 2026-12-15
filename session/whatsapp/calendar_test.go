package whatsapp

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func TestCallPromise(t *testing.T) {
	held := []string{"sure sir, what time suits you?", "ok sir call karta hun", "I'll call you in 5 min", "google meet link bhejta hun",
		"sir zoom pe aa jao", "kal call karenge sir", "sir kab free ho?", "let me call you", "मैं कॉल करता हूँ"}
	for _, s := range held {
		if !callPromise(s) {
			t.Errorf("not held: %q", s)
		}
	}
	ok := []string{"sir yahi pe voice note ya screenshot bhej dijiye, abhi guide karta hun",
		"1. Incoming calls: your number is set up, but Call-backs are off", "call log me dikhega sir", "missed call ka option settings me hai"}
	for _, s := range ok {
		if callPromise(s) {
			t.Errorf("held: %q", s)
		}
	}
	if !callTimeRe.MatchString("4 baje call karta hun") || !callTimeRe.MatchString("udya call karto") || callTimeRe.MatchString("ok sir free hote hi call karta hun") {
		t.Error("call time")
	}
}

func TestCalFreeSlot(t *testing.T) {
	now := time.Date(2026, 12, 15, 11, 2, 0, 0, ist)
	if got := calFreeSlot(now, nil); got.Format("15:04") != "11:45" {
		t.Errorf("free: %s", got)
	}
	busy := [][2]time.Time{{now.Add(40 * time.Minute), now.Add(3 * time.Hour)}} // 11:42–14:02
	if got := calFreeSlot(now, busy); got.Format("15:04") != "14:15" {
		t.Errorf("after busy: %s", got)
	}
	night := time.Date(2026, 12, 15, 21, 0, 0, 0, ist)
	if got := calFreeSlot(night, nil); got.Format("2 15:04") != "16 10:00" {
		t.Errorf("night: %s", got)
	}
}

func TestCallTaskLinkThenCalendar(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
	now := time.Date(2026, 12, 15, 11, 2, 0, 0, ist)
	calNow = func() time.Time { return now }
	var self []string
	calSelf = func(s string) error { self = append(self, s); return nil }
	defer func() { calNow, calSelf = time.Now, nil }()

	// Not connected: an add-to-calendar link on the developer's WhatsApp.
	done, err := CallTask("Income N Filing", "+91 78905 94600", "DSC status check fails")
	if err != nil || !strings.Contains(done, "link") || len(self) != 1 || !strings.Contains(self[0], "calendar.google.com/calendar/render") ||
		!strings.Contains(self[0], "Call Income N Filing (+917890594600)") {
		t.Fatalf("link: %q %v %v", done, err, self)
	}
	// Once a day per chat.
	if done, _ := CallTask("Income N Filing", "917890594600", "again"); !strings.Contains(done, "already booked") || len(self) != 1 {
		t.Fatalf("twice: %q", done)
	}

	// A client group's demo: named for the group, no number or chat link,
	// once a day per group (user, 2026-12-15, Kolte).
	if done, _ := CallTask("Kolte X PracticeStacks", "120363432092515014@g.us", "team training"); strings.Contains(done, "already") || len(self) != 2 ||
		!strings.Contains(self[1], "Demo") || strings.Contains(self[1], "wa.me") || strings.Contains(self[1], "%2B120363") {
		t.Fatalf("group: %q %v", done, self)
	}
	if done, _ := CallTask("Kolte X PracticeStacks", "120363432092515014@g.us", "again"); !strings.Contains(done, "already booked") {
		t.Fatalf("group twice: %q", done)
	}

	// Two customers on private ids (no number) are two tasks, not one.
	if done, _ := CallTask("Asha", "", "a"); strings.Contains(done, "already") {
		t.Fatal("lid 1")
	}
	if done, _ := CallTask("Ravi", "", "b"); strings.Contains(done, "already") || len(self) != 4 {
		t.Fatalf("lid 2: %q", done)
	}

	// Connected: token refreshed, free slot read, event added.
	var event map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			b, _ := io.ReadAll(r.Body)
			v, _ := url.ParseQuery(string(b))
			if v.Get("refresh_token") != "R1" {
				http.Error(w, `{"error":"bad"}`, 400)
				return
			}
			_, _ = w.Write([]byte(`{"access_token":"A1","expires_in":3600}`))
		case "/freeBusy":
			_, _ = w.Write([]byte(`{"calendars":{"primary":{"busy":[{"start":"2026-12-15T06:10:00Z","end":"2026-12-15T08:00:00Z"}]}}}`))
		case "/calendars/primary/events":
			if r.Header.Get("Authorization") != "Bearer A1" {
				http.Error(w, "auth", 401)
				return
			}
			_ = json.NewDecoder(r.Body).Decode(&event)
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()
	calTokenURL, calAPI = srv.URL+"/token", srv.URL
	_ = os.WriteFile(CalClientPath(), []byte(`{"installed":{"client_id":"C","client_secret":"S"}}`), 0o600)
	cal := readCal()
	cal.Refresh, cal.Calendar = "R1", "me@example.com"
	_ = writeCal(cal)
	done, err = CallTask("Ratan", "919900000001", "seat layout still wrong")
	start, _ := event["start"].(map[string]any)
	if err != nil || !strings.Contains(done, "Google Calendar at Tue 15 Dec 13:30") || event["summary"] != "Call Ratan (+919900000001)" ||
		start["dateTime"] != "2026-12-15T13:30:00+05:30" || len(self) != 5 || !strings.Contains(self[4], "Booked") {
		t.Fatalf("calendar: %q %v %v %v", done, err, event, self)
	}
	if ok, c := CalendarConnected(); !ok || c != "me@example.com" {
		t.Fatal("connected")
	}
}

// A group's own time ("Sir 4 PM for team Gst") is when the demo is booked.
func TestTheirTime(t *testing.T) {
	now := time.Date(2026, 12, 15, 11, 52, 0, 0, ist)
	for in, want := range map[string]string{
		"demo\nTheir message: Sir 4 PM for team Gst": "15 Dec 16:00",
		"x\nTheir message: kal 11 am":                "16 Dec 11:00",
		"x\nTheir message: 10 am":                    "16 Dec 10:00", // passed today
		"x\nTheir message: 4 baje":                   "15 Dec 16:00",
		"x\nTheir message: 3:30 pm":                  "15 Dec 15:30",
	} {
		got, ok := theirTime(in, now)
		if !ok || got.Format("02 Jan 15:04") != want {
			t.Errorf("%q: %v %v, want %s", in, got, ok, want)
		}
	}
	if _, ok := theirTime("Summary at 4 PM", now); ok {
		t.Error("a time outside their message counted")
	}
}
