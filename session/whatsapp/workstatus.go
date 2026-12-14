package whatsapp

// What has been done for this chat, so "whats the status" gets a real answer
// (user, 2026-12-14: "they are asking because you know the status. You have
// to check which team and what we are working on. You also have all session
// access."). cs replied "sir kis kaam ka status chahiye?" in the Kolte group
// because Sonnet saw only the last 14 messages. Now it also gets: every issue
// a session or cs worked on for this chat (from sent.jsonl tiles and the
// issues cs filed or commented from it), issues naming the client, their
// state on GitHub, whether a session is open on them, and each session's
// latest report.

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// statusWindow: how far back a chat's work still counts.
const statusWindow = 30 * 24 * time.Hour

var issueTileRe = regexp.MustCompile(`_i(\d+)$`)

type issueState struct {
	Number    int       `json:"number"`
	Title     string    `json:"title"`
	State     string    `json:"state"`
	Reason    string    `json:"stateReason"` // COMPLETED | NOT_PLANNED | ...
	ClosedAt  time.Time `json:"closedAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// issueStates looks up the given issues and searches the project's issues
// for the words (state open or closed), in parallel, 15 s at most.
var issueStates = func(project string, nums []int, words []string) []issueState {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	fields := "number,title,state,stateReason,closedAt,updatedAt"
	var mu sync.Mutex
	var out []issueState
	var wg sync.WaitGroup
	run := func(args ...string) {
		defer wg.Done()
		cmd := exec.CommandContext(ctx, "gh", args...)
		cmd.Dir = project
		b, err := cmd.Output()
		if err != nil {
			return
		}
		var list []issueState
		if strings.HasPrefix(strings.TrimSpace(string(b)), "{") {
			var one issueState
			if json.Unmarshal(b, &one) == nil {
				list = append(list, one)
			}
		} else {
			_ = json.Unmarshal(b, &list)
		}
		mu.Lock()
		out = append(out, list...)
		mu.Unlock()
	}
	for _, n := range nums {
		wg.Add(1)
		go run("issue", "view", strconv.Itoa(n), "--json", fields)
	}
	if len(words) > 0 {
		wg.Add(1)
		go run("issue", "list", "--state", "all", "--limit", "8", "--search", strings.Join(words, " ")+" in:title", "--json", fields)
	}
	wg.Wait()
	return out
}

// genericWords never name a client.
var genericWords = map[string]bool{
	"group": true, "team": true, "official": true, "support": true, "client": true, "clients": true,
	"chat": true, "with": true, "and": true, "the": true, "for": true, "erp": true, "app": true,
	"practice": true, "stack": true, "stacks": true, "practicestack": true, "practicestacks": true,
	"abhyasika": true, "myabhyasika": true, "associates": true, "company": true, "pvt": true, "ltd": true,
	"sir": true, "madam": true, "adv": true, "office": true, "new": true, "marketing": true,
}

// clientWords: the words of a chat's name that name the client ("Kolte
// Group X Practicestack ERP" → kolte), at most two.
func clientWords(chat, project string) []string {
	skip := map[string]bool{}
	for _, w := range strings.FieldsFunc(strings.ToLower(filepath.Base(project)), func(r rune) bool { return !unicode.IsLetter(r) }) {
		skip[w] = true
	}
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(chat), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if len([]rune(w)) < 4 || genericWords[w] || skip[w] {
			continue
		}
		out = append(out, w)
		if len(out) == 2 {
			break
		}
	}
	return out
}

// workStatus is the "work for this chat" block of the reply prompt. shown is
// the session block already in the prompt (its sessions are not repeated).
func workStatus(key, chat, project, shown string) string {
	now := time.Now()
	from := map[int]string{} // issue → how it is tied to this chat
	tie := func(n int, why string) {
		if n > 0 && from[n] == "" {
			from[n] = why
		}
	}
	// Sessions that wrote in the chat, newest first.
	log := SentLog(key)
	var digests []string
	seen := map[string]bool{}
	for i := len(log) - 1; i >= 0; i-- {
		e := log[i]
		if e.Kind == "reaction" || e.Tile == "" || now.Sub(e.At) > statusWindow {
			continue
		}
		if m := issueTileRe.FindStringSubmatch(e.Tile); m != nil {
			n, _ := strconv.Atoi(m[1])
			tie(n, fmt.Sprintf("session %s wrote in this chat on %s", e.Tile, e.At.Format("02 Jan")))
		}
		if e.Session == "" || seen[e.Session] || len(digests) == 4 {
			continue
		}
		seen[e.Session] = true
		if strings.Contains(shown, "Session "+e.Tile+" ") {
			continue
		}
		if d := sessionDigest(e); d != "" {
			digests = append(digests, d)
		}
	}
	// Issues cs filed or commented on from this chat.
	for _, d := range ReadDrafts() {
		if (d.Key != key && d.JID != key) || now.Sub(d.At) > statusWindow {
			continue
		}
		tie(d.Issue, fmt.Sprintf("filed from this chat on %s: %q", d.At.Format("02 Jan"), clip(oneLine(d.Message), 120)))
		tie(d.Comment, fmt.Sprintf("their ask of %s was added to it", d.At.Format("02 Jan")))
	}
	var nums []int
	for n := range from {
		nums = append(nums, n)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(nums)))
	if len(nums) > 8 {
		nums = nums[:8]
	}
	words := clientWords(chat, project)
	var states []issueState
	if len(nums) > 0 || len(words) > 0 {
		states = issueStates(project, nums, words)
	}
	open := map[int]bool{}
	for name := range projectTiles(project) {
		if m := issueTileRe.FindStringSubmatch(name); m != nil {
			n, _ := strconv.Atoi(m[1])
			open[n] = true
		}
	}
	byNum := map[int]issueState{}
	for _, s := range states {
		if s.Number == 0 {
			continue
		}
		// a name search hit counts only when it moved lately
		if from[s.Number] == "" && now.Sub(s.UpdatedAt) > statusWindow {
			continue
		}
		byNum[s.Number] = s
	}
	var lines []string
	var all []int
	for n := range byNum {
		all = append(all, n)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(all)))
	for _, n := range all {
		s := byNum[n]
		st := "open, not done yet"
		if strings.EqualFold(s.State, "closed") && strings.EqualFold(s.Reason, "NOT_PLANNED") {
			st = "closed WITHOUT being done (not planned)"
		} else if strings.EqualFold(s.State, "closed") {
			st = "DONE (closed " + s.ClosedAt.Local().Format("02 Jan") + "; reaches customers with the next update unless a session said it is live)"
		} else if open[n] {
			st = "open, a session is working on it now"
		}
		why := from[n]
		if why == "" {
			why = "names this client"
		}
		lines = append(lines, fmt.Sprintf("#%d %s — %s — %s", n, clip(s.Title, 110), st, why))
	}
	for _, n := range nums { // tied but gh did not answer
		if _, ok := byNum[n]; !ok {
			lines = append(lines, fmt.Sprintf("#%d — state unknown — %s", n, from[n]))
		}
	}
	var b strings.Builder
	if len(lines) > 0 {
		b.WriteString("Issues for this chat:\n" + strings.Join(lines, "\n") + "\n")
	}
	if len(digests) > 0 {
		b.WriteString("\nOther sessions that worked for this chat:\n" + strings.Join(digests, "\n"))
	}
	if b.Len() == 0 {
		return "(nothing recorded for this chat)"
	}
	return strings.TrimSpace(b.String())
}
