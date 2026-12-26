package whatsapp

// Teaching: the developer says once, in plain words, how replies should be
// ("always ask the library name first"), and every AI that writes or checks
// one follows it (user, 2026-12-26: "i want easy to train all of them do in
// that way i want"). The rules go on top of the support playbook, which
// Gemma, Claude, the answer check, follow-ups and the campaign all read.

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Rule is one thing taught. Project is a folder name, "" = every project.
type Rule struct {
	Text    string    `json:"text"`
	Project string    `json:"project,omitempty"`
	At      time.Time `json:"at"`
}

const (
	ruleMax  = 400 // characters in one rule
	rulesMax = 60  // they are sent with every message
)

func teachPath() string { return filepath.Join(Dir(), "teach.json") }

// Rules lists what was taught, oldest first.
func Rules() []Rule {
	var r []Rule
	_ = readJSON(teachPath(), &r)
	return r
}

// TeachProjects are the projects with a linked chat and a playbook.
func TeachProjects() []string {
	seen := map[string]bool{}
	var out []string
	for _, l := range ReadLinks() {
		if l.Project != "" && !seen[l.Project] && readPlaybook(l.Project).Exists {
			seen[l.Project] = true
			out = append(out, l.Project)
		}
	}
	sort.Strings(out)
	return out
}

// teachProject finds a project by its folder name.
func teachProject(name string) (string, error) {
	var names []string
	for _, p := range TeachProjects() {
		if strings.EqualFold(filepath.Base(p), name) {
			return p, nil
		}
		names = append(names, filepath.Base(p))
	}
	return "", fmt.Errorf("no project %q answers on WhatsApp; there is: %s", name, strings.Join(names, ", "))
}

// Teach saves a rule for one project, or for all when project is "".
func Teach(text, project string) error {
	text = oneLine(strings.TrimSpace(text))
	if text == "" {
		return fmt.Errorf("say the rule in plain words, e.g. cs teach \"always ask the library name first\"")
	}
	if !strings.Contains(text, " ") { // a mistyped command, not a rule
		return fmt.Errorf("%q is too short for a rule: say it in a few words (cs teach lists them, cs teach --help shows the commands)", text)
	}
	if n := len([]rune(text)); n > ruleMax {
		return fmt.Errorf("that rule is %d characters, the most is %d: split it into smaller ones", n, ruleMax)
	}
	if secretRe.MatchString(text) {
		return fmt.Errorf("that looks like it contains a key or token: rules are sent to the AI with every message")
	}
	if project != "" {
		p, err := teachProject(project)
		if err != nil {
			return err
		}
		project = filepath.Base(p)
	}
	rules := Rules()
	for _, r := range rules {
		if strings.EqualFold(r.Text, text) && r.Project == project {
			return fmt.Errorf("already taught")
		}
	}
	if len(rules) >= rulesMax {
		return fmt.Errorf("%d rules is the most: remove one first (cs teach remove <number>)", rulesMax)
	}
	return writeJSON(teachPath(), append(rules, Rule{Text: text, Project: project, At: time.Now()}))
}

// Unteach removes rule n (1 = the first in the list).
func Unteach(n int) (Rule, error) {
	rules := Rules()
	if n < 1 || n > len(rules) {
		return Rule{}, fmt.Errorf("no rule %d (cs teach lists them)", n)
	}
	gone := rules[n-1]
	return gone, writeJSON(teachPath(), append(rules[:n-1:n-1], rules[n:]...))
}

func rulesFor(project string) []Rule {
	var out []Rule
	for _, r := range Rules() {
		if r.Project == "" || strings.EqualFold(r.Project, filepath.Base(project)) {
			out = append(out, r)
		}
	}
	return out
}

// taughtText is the project's rules as the top of its playbook.
func taughtText(project string) string {
	rules := rulesFor(project)
	if len(rules) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("## The developer's own rules (follow every one; they win over everything below and over examples)\n\n")
	for _, r := range rules {
		b.WriteString("- " + r.Text + "\n")
	}
	return b.String() + "\n"
}

// lastTaught is when the project's newest rule was added: a saved answer
// from before it may break it.
func lastTaught(project string) time.Time {
	var at time.Time
	for _, r := range rulesFor(project) {
		if r.At.After(at) {
			at = r.At
		}
	}
	return at
}

// TryQuestion shows what a client asking this would get. Nothing is sent.
func TryQuestion(ctx context.Context, claude, project, question string) (label, reply, who string, err error) {
	p, err := teachProject(project)
	if err != nil {
		return "", "", "", err
	}
	d := Draft{ID: "try", JID: "try", Key: "try", Chat: "try", From: "a client", Project: p, Message: question, At: time.Now()}
	if out, ok := quickReply(d); ok {
		plan := parsePlan(out)
		return plan.Kind, plan.Text, quickName(), nil
	}
	out, err := writeReply(claude, d)
	if err != nil {
		return "", "", "", err
	}
	plan := parsePlan(out)
	return plan.Kind, plan.Text, "Claude", nil
}
