package whatsapp

// Lead status in the project's admin (user, 2026-12-16: "Abhyasika is merged,
// so MCP is also live, update this status"; then "yes, build it": cs keeps
// every lead's status there by itself). The playbook names the route
// (`lead-status: <url>`), the key is the owner-status key of the same host
// (owner-status.json). The app owns signed_up and paid; cs writes
// talking / interested (+hot) / later (+date) / not_interested, and reads the
// row before each follow-up so a hand edit in the admin wins.
// Contract: abhyaiska docs/sales-leads.md.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"
)

type LeadStatus struct {
	Found     bool   `json:"found"`
	Name      string `json:"name,omitempty"`
	Status    string `json:"status,omitempty"`
	NextAt    string `json:"next_follow_up_at,omitempty"`
	Priority  string `json:"priority,omitempty"`
	Note      string `json:"note,omitempty"`
	UpdatedBy string `json:"updated_by,omitempty"`
}

// leadPush is one status cs writes for a lead.
type leadPush struct {
	Key, Project, Name string
	Status, Priority   string
	At                 time.Time // later: the follow-up date
	Note               string
	Mark               string // the CampLead.Pushed it set (pushOnce)
}

// hotRe: they asked about price, plan or signing up: interested, hot.
var hotRe = regexp.MustCompile(`(?i)\b(price|pricing|cost|charges?|rate|kitna|kitne|kitni|fees?|plan|plans|subscription|sign ?up|register|registration|kimat|किंमत|कितना|पैसे)\b`)

// leadStatusRoute is the project's lead-status URL and its key, "" when the
// project has none.
func leadStatusRoute(project string) (string, string) {
	u := playbookRaw(project, "lead-status")
	if u == "" {
		return "", ""
	}
	keys := ownerStatusKeys()
	if k := keys[u]; k != "" {
		return u, k
	}
	pu, err := url.Parse(u)
	if err != nil || pu.Scheme != "https" {
		return "", "" // the key never goes out in clear text
	}
	// The same admin's key: an owner-status route registered with it, on the
	// same https host and in the same folder (…/mcp/owner-status ↔
	// …/mcp/lead-status). Host alone would hand the key to any path there.
	for ou, k := range keys {
		x, err := url.Parse(ou)
		if err == nil && k != "" && x.Scheme == "https" && x.Host == pu.Host && path.Dir(x.Path) == path.Dir(pu.Path) {
			return u, k
		}
	}
	return "", ""
}

func leadPhone(key string) string { return strings.TrimSuffix(key, "@s.whatsapp.net") }

// leadStatusGet reads the admin's row for phone. Zero value, nil error when
// the project has no route.
var leadStatusGet = func(project, phone string) (LeadStatus, error) {
	var st LeadStatus
	u, k := leadStatusRoute(project)
	if u == "" || phone == "" {
		return st, nil
	}
	req, err := http.NewRequest("GET", u+"?phone="+url.QueryEscape(phone), nil)
	if err != nil {
		return st, err
	}
	req.Header.Set("x-mcp-secret", k)
	resp, err := ownerStatusHTTP.Do(req)
	if err != nil {
		return st, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return st, fmt.Errorf("lead-status: %s", resp.Status)
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&st)
	return st, err
}

// leadStatusSet writes one status. No route: nothing, nil.
var leadStatusSet = func(p leadPush) error {
	u, k := leadStatusRoute(p.Project)
	if u == "" {
		return nil
	}
	body := map[string]any{"phone": leadPhone(p.Key), "name": p.Name, "status": p.Status}
	if p.Priority != "" {
		body["priority"] = p.Priority
	}
	if !p.At.IsZero() {
		body["next_follow_up_at"] = p.At.Format(time.RFC3339)
	}
	if p.Note != "" {
		body["note"] = clip(p.Note, 400)
	}
	b, _ := json.Marshal(body)
	req, err := http.NewRequest("POST", u, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("x-mcp-secret", k)
	req.Header.Set("Content-Type", "application/json")
	resp, err := ownerStatusHTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("lead-status: %s", resp.Status)
	}
	return nil
}

// leadPushRun runs the writes off the caller's goroutine (sync in tests).
var leadPushRun = func(f func()) { go f() }

// pushLeads writes each status to the admin; a failure is a feed line, never
// a stop (the campaign goes by its own state).
func pushLeads(ps []leadPush) {
	if len(ps) == 0 {
		return
	}
	leadPushRun(func() {
		// A batch (the first listing of every lead) is one summary line, not
		// a line per lead (user, 2026-12-16: "what is this happening").
		quiet := len(ps) > 3
		ok, failed := map[string]int{}, 0
		for _, p := range ps {
			if err := leadStatusSet(p); err != nil {
				failed++
				_ = changeCamp(func(s *campState) { // not written: try again on the next look
					if x := s.Leads[p.Key]; x != nil && x.Pushed == p.Mark {
						x.Pushed = ""
					}
				})
				if !quiet {
					feed("📣 campaign: couldn't update %s in the admin (%v)", p.Name, err)
				}
				continue
			}
			if quiet {
				ok[p.Status]++
				continue
			}
			what := p.Status
			if p.Priority != "" {
				what += ", " + p.Priority
			}
			if !p.At.IsZero() {
				what += ", follow up " + p.At.In(ist).Format("2 Jan 2006")
			}
			feed("📣 campaign: %s → %s in the admin", p.Name, what)
		}
		if quiet {
			var parts []string
			for st, n := range ok {
				parts = append(parts, fmt.Sprintf("%d %s", n, st))
			}
			sort.Strings(parts)
			line := "📣 campaign: lead list in the admin updated: " + strings.Join(parts, ", ")
			if failed > 0 {
				line += fmt.Sprintf(" (%d failed, retried on the next look)", failed)
			}
			feed("%s", line)
		}
	})
}

// adminSays applies the admin's row before a follow-up: a hand edit there
// wins. "stop" = drop the lead (not interested / paid), "wait" = a later date
// still ahead (NextAt moved to it), "" = go on.
func adminSays(l *CampLead) (string, string) {
	st, err := leadStatusGet(l.Project, leadPhone(l.Key))
	if err != nil || !st.Found {
		return "", ""
	}
	switch st.Status {
	case "not_interested":
		StopCampaign(l.Key, "not interested (admin)")
		return "stop", "marked not interested in the admin"
	case "paid":
		StopCampaign(l.Key, "paid")
		return "stop", "paid (admin)"
	case "later":
		at, err := time.Parse(time.RFC3339, st.NextAt)
		if err != nil || !at.After(campNow()) {
			return "", ""
		}
		_ = changeCamp(func(s *campState) {
			if x := s.Leads[l.Key]; x != nil {
				x.NextAt, x.LaterAt = at, at
				if x.LaterSet.IsZero() {
					x.LaterSet = campNow()
				}
			}
		})
		return "wait", "later in the admin: follow up " + at.In(ist).Format("2 Jan 2006")
	}
	return "", ""
}

// pushOnce: p for lead l unless mark was the last thing written for it.
// Called inside changeCamp (it sets l.Pushed); the write happens after.
func pushOnce(l *CampLead, p leadPush, mark string) []leadPush {
	if l.Pushed == mark {
		return nil
	}
	if _, k := leadStatusRoute(l.Project); k == "" {
		return nil // no admin for this project: nothing to remember either
	}
	l.Pushed = mark
	p.Key, p.Project, p.Name, p.Mark = l.Key, l.Project, l.Name, mark
	return []leadPush{p}
}

// leadHot: they asked about price, plan or signing up in the last 2 days
// (the admin's "hot", effectivePriority in abhyaiska). Read from the last
// "interested:<day>" cs wrote.
func leadHot(l *CampLead, now time.Time) bool {
	day, ok := strings.CutPrefix(l.Pushed, "interested:")
	if !ok {
		return false
	}
	t, err := time.ParseInLocation("2006-01-02", day, ist)
	return err == nil && now.Sub(t) < 3*24*time.Hour // that day plus the next 2
}

// anyUnlisted: a running lead has no row in its admin yet (and the project
// has one), so settleCampaign has a "new" to write.
func anyUnlisted() bool {
	for _, l := range readCamp().Leads {
		if l.Stopped == "" && l.Pushed == "" {
			if _, k := leadStatusRoute(l.Project); k != "" {
				return true
			}
		}
	}
	return false
}
