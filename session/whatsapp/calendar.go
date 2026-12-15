package whatsapp

// Call tasks (user, 2026-12-15: "never commit a call or a meeting; ask them,
// guide them; only if that was the last option, a call. Give an option to
// connect my Google Calendar so you can directly create a task for me").
//
// Replies never promise a call (callPromise holds them as drafts). Only when
// Sonnet labels a chat CALL (they tried the guide and are still stuck) does
// cs book one: a 30-minute "Call <name>" event at the developer's next free
// slot in working hours, in their Google Calendar once `cs calendar connect`
// ran, and always an "Add to Google Calendar" link on their own WhatsApp too,
// so it works before connecting and they see it on the phone either way.
// The customer is never told a time.

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	calScope    = "https://www.googleapis.com/auth/calendar.events https://www.googleapis.com/auth/calendar.freebusy https://www.googleapis.com/auth/calendar.readonly"
	calSlot     = 30 * time.Minute
	calPerChat  = 24 * time.Hour // one call task per chat a day
	calLookDays = 3
)

// Endpoints and clock, swapped in tests.
var (
	calAuthURL  = "https://accounts.google.com/o/oauth2/v2/auth"
	calTokenURL = "https://oauth2.googleapis.com/token"
	calAPI      = "https://www.googleapis.com/calendar/v3"
	calNow      = time.Now
	calHTTP     = &http.Client{Timeout: 30 * time.Second}
	calSelf     = func(text string) error { // the developer's own WhatsApp ("message yourself")
		me := ReadStatus().Phone
		if me == "" {
			return fmt.Errorf("WhatsApp not linked")
		}
		res, err := Queue(campPhone(me)+"@s.whatsapp.net", text, 45*time.Second)
		if err == nil && !res.OK {
			err = fmt.Errorf("%s", res.Error)
		}
		return err
	}
)

var calMu sync.Mutex

// callTask: CallTask for a chat key ("<phone>@s.whatsapp.net"); swapped in tests.
var callTask = func(name, key, what string) (string, error) {
	phone := ""
	if strings.HasSuffix(key, "@s.whatsapp.net") {
		phone = strings.Split(key, "@")[0]
	} else if strings.HasSuffix(key, "@g.us") {
		phone = key // a group: CallTask books a demo or meeting, one a day per group
	}
	return CallTask(name, phone, what)
}

// CalClientPath: the OAuth client file downloaded from Google Cloud
// (Desktop app). CalTokenPath: what `cs calendar connect` stores.
func CalClientPath() string { return filepath.Join(filepath.Dir(Dir()), "google-calendar-client.json") }
func calTokenPath() string  { return filepath.Join(Dir(), "calendar.json") }

type calToken struct {
	Refresh  string    `json:"refresh_token"`
	Access   string    `json:"access_token,omitempty"`
	Expiry   time.Time `json:"expiry,omitempty"`
	Calendar string    `json:"calendar,omitempty"` // the primary calendar's id (their email)
	Tasks    []stamp   `json:"tasks,omitempty"`    // call tasks booked, kept 7 days
}

type calClient struct{ ID, Secret string }

func readCalClient() (calClient, error) {
	b, err := os.ReadFile(CalClientPath())
	if err != nil {
		return calClient{}, fmt.Errorf("no Google OAuth client at %s (see cs calendar help)", CalClientPath())
	}
	var f map[string]struct {
		ID     string `json:"client_id"`
		Secret string `json:"client_secret"`
	}
	if json.Unmarshal(b, &f) != nil {
		return calClient{}, fmt.Errorf("%s is not a Google OAuth client file", CalClientPath())
	}
	for _, k := range []string{"installed", "web"} {
		if c, ok := f[k]; ok && c.ID != "" {
			return calClient{c.ID, c.Secret}, nil
		}
	}
	return calClient{}, fmt.Errorf("%s has no client_id", CalClientPath())
}

func readCal() calToken {
	var t calToken
	if b, err := os.ReadFile(calTokenPath()); err == nil {
		_ = json.Unmarshal(b, &t)
	}
	return t
}

func writeCal(t calToken) error {
	b, _ := json.MarshalIndent(t, "", "  ")
	_ = os.MkdirAll(Dir(), 0o700)
	return os.WriteFile(calTokenPath(), b, 0o600)
}

// CalendarConnected says whether cs can add events itself, and to which calendar.
func CalendarConnected() (bool, string) {
	t := readCal()
	return t.Refresh != "", t.Calendar
}

// DisconnectCalendar forgets the token (call tasks fall back to the link).
func DisconnectCalendar() error {
	calMu.Lock()
	defer calMu.Unlock()
	t := readCal()
	if t.Refresh != "" {
		_, _ = calHTTP.PostForm("https://oauth2.googleapis.com/revoke", url.Values{"token": {t.Refresh}})
	}
	t.Refresh, t.Access, t.Expiry, t.Calendar = "", "", time.Time{}, ""
	return writeCal(t)
}

// ConnectCalendar runs the Google sign-in in the browser (loopback
// redirect) and stores the refresh token.
func ConnectCalendar(ctx context.Context, say func(string)) error {
	c, err := readCalClient()
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer ln.Close()
	redirect := "http://" + ln.Addr().String()
	sb := make([]byte, 16)
	_, _ = rand.Read(sb)
	state := hex.EncodeToString(sb)
	u := calAuthURL + "?" + url.Values{
		"client_id": {c.ID}, "redirect_uri": {redirect}, "response_type": {"code"}, "scope": {calScope},
		"access_type": {"offline"}, "prompt": {"consent"}, "state": {state},
	}.Encode()
	got := make(chan url.Values, 1)
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("state") != state {
			http.Error(w, "wrong state", 400)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, "<h3>cs: Google Calendar connected. You can close this tab.</h3>")
		select {
		case got <- r.URL.Query():
		default:
		}
	})}
	go srv.Serve(ln)
	defer srv.Close()
	say("Opening Google sign-in in your browser. If it does not open, visit:\n" + u)
	_ = exec.Command("open", u).Start()
	var q url.Values
	select {
	case q = <-got:
	case <-time.After(5 * time.Minute):
		return fmt.Errorf("no answer from Google in 5 minutes")
	case <-ctx.Done():
		return ctx.Err()
	}
	if e := q.Get("error"); e != "" {
		return fmt.Errorf("Google said: %s", e)
	}
	tok, err := calTokenCall(url.Values{"code": {q.Get("code")}, "client_id": {c.ID}, "client_secret": {c.Secret},
		"redirect_uri": {redirect}, "grant_type": {"authorization_code"}})
	if err != nil {
		return err
	}
	if tok.Refresh == "" {
		return fmt.Errorf("Google gave no refresh token: remove cs's access at myaccount.google.com/permissions and connect again")
	}
	calMu.Lock()
	t := readCal()
	t.Refresh, t.Access, t.Expiry = tok.Refresh, tok.Access, tok.Expiry
	_ = writeCal(t)
	calMu.Unlock()
	var cal struct {
		ID string `json:"id"`
	}
	if err := calDo("GET", "/calendars/primary", nil, &cal); err != nil {
		return err
	}
	calMu.Lock()
	defer calMu.Unlock()
	t = readCal()
	t.Calendar = cal.ID
	return writeCal(t)
}

func calTokenCall(v url.Values) (calToken, error) {
	resp, err := calHTTP.PostForm(calTokenURL, v)
	if err != nil {
		return calToken{}, err
	}
	defer resp.Body.Close()
	var r struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
		Expires int    `json:"expires_in"`
		Error   string `json:"error"`
		Desc    string `json:"error_description"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&r)
	if resp.StatusCode != 200 || r.Access == "" {
		return calToken{}, fmt.Errorf("Google token: %s %s", r.Error, r.Desc)
	}
	return calToken{Access: r.Access, Refresh: r.Refresh, Expiry: calNow().Add(time.Duration(r.Expires-60) * time.Second)}, nil
}

// calAccess: a live access token, refreshed when needed.
func calAccess() (string, error) {
	calMu.Lock()
	defer calMu.Unlock()
	t := readCal()
	if t.Refresh == "" {
		return "", fmt.Errorf("Google Calendar not connected")
	}
	if t.Access != "" && calNow().Before(t.Expiry) {
		return t.Access, nil
	}
	c, err := readCalClient()
	if err != nil {
		return "", err
	}
	tok, err := calTokenCall(url.Values{"refresh_token": {t.Refresh}, "client_id": {c.ID}, "client_secret": {c.Secret}, "grant_type": {"refresh_token"}})
	if err != nil {
		return "", err
	}
	t.Access, t.Expiry = tok.Access, tok.Expiry
	return t.Access, writeCal(t)
}

func calDo(method, path string, body, out any) error {
	tok, err := calAccess()
	if err != nil {
		return err
	}
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, calAPI+path, rd)
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	resp, err := calHTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("Google Calendar %s: %s", resp.Status, clip(oneLine(string(b)), 200))
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

// calFreeSlot: the first calSlot inside campaign hours (10:00–19:30 IST),
// at least 30 min from now, that busy does not overlap.
func calFreeSlot(now time.Time, busy [][2]time.Time) time.Time {
	t := now.In(ist).Add(30 * time.Minute)
	t = t.Truncate(15 * time.Minute).Add(15 * time.Minute)
	end := now.AddDate(0, 0, calLookDays)
	for ; t.Before(end); t = t.Add(15 * time.Minute) {
		if !campInHours(t) || !campInHours(t.Add(calSlot-time.Minute)) {
			continue
		}
		free := true
		for _, b := range busy {
			if t.Before(b[1]) && b[0].Before(t.Add(calSlot)) {
				free = false
				break
			}
		}
		if free {
			return t
		}
	}
	return t
}

func calBusy(now time.Time) ([][2]time.Time, error) {
	var r struct {
		Calendars map[string]struct {
			Busy []struct{ Start, End time.Time } `json:"busy"`
		} `json:"calendars"`
	}
	err := calDo("POST", "/freeBusy", map[string]any{
		"timeMin": now.UTC().Format(time.RFC3339), "timeMax": now.AddDate(0, 0, calLookDays).UTC().Format(time.RFC3339),
		"items": []map[string]string{{"id": "primary"}},
	}, &r)
	var out [][2]time.Time
	for _, c := range r.Calendars {
		for _, b := range c.Busy {
			out = append(out, [2]time.Time{b.Start, b.End})
		}
	}
	return out, err
}

// CalendarLink: Google's "add event" page, filled in (no sign-in needed by cs).
func CalendarLink(title, details string, at time.Time) string {
	f := "20060102T150405Z"
	return "https://calendar.google.com/calendar/render?" + url.Values{
		"action": {"TEMPLATE"}, "text": {title}, "details": {details},
		"dates": {at.UTC().Format(f) + "/" + at.Add(calSlot).UTC().Format(f)},
	}.Encode()
}

// CallTask books a call with name (+phone) about what, for the developer:
// a Calendar event when connected, and a message with the add-link on their
// own WhatsApp. One per chat a day. Returns what it did.
func CallTask(name, phone, what string) (string, error) {
	group := strings.HasSuffix(phone, "@g.us") // a client group's demo or meeting: they pick the time
	if !group {
		phone = campPhone(phone)
	}
	who := phone // one task per customer a day; a private-id chat has no number
	if who == "" {
		who = "name:" + strings.ToLower(strings.TrimSpace(name))
	}
	now := calNow()
	calMu.Lock()
	t := readCal()
	var keep []stamp
	for _, s := range t.Tasks {
		if now.Sub(s.At) < 7*24*time.Hour {
			keep = append(keep, s)
		}
	}
	t.Tasks = keep
	for _, s := range keep {
		if s.Chat == who && now.Sub(s.At) < calPerChat {
			calMu.Unlock()
			return "a call with them is already booked today", nil
		}
	}
	calMu.Unlock()

	title := "Call " + name
	if phone != "" && !group && !strings.Contains(name, phone) {
		title += " (+" + phone + ")"
	}
	details := strings.TrimSpace(what) + "\n\nThey were guided on WhatsApp first and are still stuck; nobody told them a time."
	if group {
		title = "Demo / meeting: " + name
		details = strings.TrimSpace(what) + "\n\nAsked in their WhatsApp group; they were asked to pick a time. Move this event to the time they give."
	} else if phone != "" {
		details += "\nChat: https://wa.me/" + phone
	}
	connected, _ := CalendarConnected()
	var busy [][2]time.Time
	var calErr error
	if connected {
		busy, calErr = calBusy(now)
	}
	at := calFreeSlot(now, busy)
	if t, ok := theirTime(what, now); group && ok {
		at = t // the group named the time (Kolte "Sir 4 PM for team Gst")
	}
	done := ""
	if connected && calErr == nil {
		calErr = calDo("POST", "/calendars/primary/events", map[string]any{
			"summary": title, "description": details,
			"start":     map[string]string{"dateTime": at.Format(time.RFC3339), "timeZone": "Asia/Kolkata"},
			"end":       map[string]string{"dateTime": at.Add(calSlot).Format(time.RFC3339), "timeZone": "Asia/Kolkata"},
			"reminders": map[string]any{"useDefault": false, "overrides": []map[string]any{{"method": "popup", "minutes": 0}}},
		}, nil)
		if calErr == nil {
			done = "in your Google Calendar at " + at.In(ist).Format("Mon 2 Jan 15:04")
		}
	}
	msg := fmt.Sprintf("📞 cs: %s needs a call (last option, guide didn't solve it).\n%s\n", title, clip(oneLine(what), 300))
	if group {
		msg = fmt.Sprintf("📞 cs: %s: they asked for a demo or meeting; asked them to pick a time.\n%s\n", title, clip(oneLine(what), 300))
	}
	if done != "" {
		msg += "Booked " + done + "."
	} else {
		msg += "Add it to your calendar (" + at.In(ist).Format("Mon 2 Jan 15:04") + "): " + CalendarLink(title, details, at)
	}
	selfErr := calSelf(msg)
	if done == "" && selfErr != nil {
		if calErr != nil {
			return "", fmt.Errorf("calendar: %v; WhatsApp to you: %v", calErr, selfErr)
		}
		return "", fmt.Errorf("WhatsApp to you: %v", selfErr)
	}
	calMu.Lock()
	t = readCal()
	t.Tasks = append(t.Tasks, stamp{Chat: who, At: now})
	_ = writeCal(t)
	calMu.Unlock()
	if done == "" {
		done = "sent you an add-to-calendar link on WhatsApp"
		if calErr != nil {
			done += " (calendar failed: " + calErr.Error() + ")"
		}
	}
	return "call task: " + done, nil
}

// callPromiseRe: a reply that agrees to, offers or schedules a call or a
// meeting. The developer does not do calls (user, 2026-12-15), so such a
// reply is never sent on its own.
var callPromiseRe = regexp.MustCompile(`(?i)(\bcall (karta|karti|karunga|karenge|karte|kar deta|kar dunga|kar lete|karto|karen|karo|krta|krunga|kar sakte)|` +
	`\b(i ?(will|'ll|’ll)|we ?(will|'ll|’ll)|let me|can) (call|ring|phone)\b|\bcall (you|u)\b|\bgive (you )?a call\b|\bcall back\b|what time suits|which time suits|time suits you|` +
	`\bkab free\b|kitne baje|kiti vajta|google meet|\bzoom\b|video call|\bmeet (karte|kar lete|karu|karun|karuya|kar)\b|` +
	`schedule (a )?(call|meeting)|फोन करता|फोन करूँ|कॉल करता|कॉल करतो|कॉल करू)`)

// callTimeRe: a time or day in a CALL reply (the customer is never promised one).
var callTimeRe = regexp.MustCompile(`(?i)(\b\d{1,2}(:\d{2})?\s*(am|pm|baje|vajta)\b|\b(tomorrow|kal|udya|udyaa|parso)\b|बजे|वाजता)`)

func callPromise(text string) bool { return callPromiseRe.MatchString(text) }

// theirTimeRe: "Their message: … 4 PM …" (added by the auto-reply for a group).
var theirTimeRe = regexp.MustCompile(`(?i)Their message:.*?\b(\d{1,2})(?:[:.](\d{2}))?\s*(am|pm|baje|vajta)\b`)

// theirTime: the time a group's client gave, today in IST (tomorrow when it
// has passed or they said kal / tomorrow / udya). "4 baje" means 4 PM (1-7
// baje is office afternoon).
func theirTime(what string, now time.Time) (time.Time, bool) {
	m := theirTimeRe.FindStringSubmatch(what)
	if m == nil {
		return time.Time{}, false
	}
	h, _ := strconv.Atoi(m[1])
	min, _ := strconv.Atoi(m[2])
	ampm := strings.ToLower(m[3])
	if h > 23 || min > 59 {
		return time.Time{}, false
	}
	if (ampm == "pm" || ((ampm == "baje" || ampm == "vajta") && h >= 1 && h <= 7)) && h < 12 {
		h += 12
	}
	if ampm == "am" && h == 12 {
		h = 0
	}
	n := now.In(ist)
	t := time.Date(n.Year(), n.Month(), n.Day(), h, min, 0, 0, ist)
	msg := strings.ToLower(what[strings.Index(what, "Their message:"):])
	if t.Before(n) || strings.Contains(msg, "tomorrow") || strings.Contains(msg, " kal") || strings.Contains(msg, "udya") {
		t = t.AddDate(0, 0, 1)
	}
	return t, true
}
