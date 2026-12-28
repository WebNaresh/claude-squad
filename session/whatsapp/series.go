package whatsapp

// Several short messages in a row (user, 2026-12-28: "when we are sending
// multiple messages it is stucking… also it should not spam… adding a delay is
// okay"). `cs whatsapp send --text A --then B --then C` sends them as one set:
// checked before the first goes out, a typing pause between them, stopped when
// the person writes meanwhile. The runner keeps the same pause between any two
// messages to one chat, whoever sends them.

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	// MaxSeries: messages in one set.
	MaxSeries = 5
	// maxUnanswered messages in a row within unansweredFor, with no answer
	// from them, is where a person would stop and wait.
	maxUnanswered = 8
	unansweredFor = 10 * time.Minute
	// SendWait: how long a send waits for the runner. Longer than the pauses
	// of a few queued messages, so the last one isn't taken back unsent.
	SendWait = 90 * time.Second
	// SeriesWait: how long a whole set may take. A Claude session's command is
	// killed after 2 minutes, and the message then in the queue would still go
	// out with nobody told; stopping first says how many went.
	SeriesWait = 110 * time.Second
)

// typingGap is the pause before text goes to a chat that just got a message:
// 3 s, plus typing time for its length, plus up to 3 s that differs per
// message (seed: the queue file's number). 3 to 12 s.
func typingGap(text string, seed int64) time.Duration {
	typing := min(time.Duration(len([]rune(text)))*50*time.Millisecond, 6*time.Second)
	return 3*time.Second + typing + time.Duration(seed/1000%3000)*time.Millisecond
}

// chatSentAt: when the runner last sent a message or file to a chat.
var chatSentAt = map[string]time.Time{}

// tooSoon: m must wait, its chat got a message a moment ago. Reactions, edits
// and deletes don't add a message, so they never wait here.
func tooSoon(chat string, m Outgoing, id string, now time.Time) bool {
	if m.ReactID != "" || m.Action == "edit" || m.Action == "delete" {
		return false
	}
	last, ok := chatSentAt[chat]
	if !ok {
		return false
	}
	seed, _ := strconv.ParseInt(id, 10, 64)
	return now.Sub(last) < typingGap(m.Text, seed)
}

// mustWait: tooSoon, or an earlier message to the same chat is waiting (held).
// Without that a short message, whose pause is shorter, would overtake the long
// one queued before it.
func mustWait(held map[string]bool, chat string, m Outgoing, id string, now time.Time) bool {
	if m.ReactID != "" || m.Action == "edit" || m.Action == "delete" {
		return false
	}
	if held[chat] || tooSoon(chat, m, id, now) {
		held[chat] = true
		return true
	}
	return false
}

// SpamBlocked says why n more messages to chat would be too many, or "".
func SpamBlocked(chat string, n int) string {
	recs := ReadMessages(chat)
	row := 0
	for i := len(recs) - 1; i >= 0 && recs[i].FromMe; i-- {
		if recs[i].ByCS && time.Since(recs[i].At) < unansweredFor {
			row++
		}
	}
	if row+n > maxUnanswered {
		return fmt.Sprintf("%d messages went there in the last %d minutes with no answer; wait for them to write, or put the rest in one message",
			row, int(unansweredFor.Minutes()))
	}
	return ""
}

// SendSeries sends texts in order with send (which waits for the runner, and
// so for the pause). It stops at the first failure, and before a message when
// news reports that the chat moved on. Each send gets the time left of
// SeriesWait, SendWait at most. sent is how many went out.
func SendSeries(texts []string, send func(i int, text string, wait time.Duration) error, news func() []Record) (sent int, err error) {
	end := time.Now().Add(SeriesWait)
	for i, t := range texts {
		if i > 0 {
			if n := news(); len(n) > 0 {
				return sent, fmt.Errorf("they wrote meanwhile (%q)", clip(oneLine(n[len(n)-1].Text), 80))
			}
		}
		if err := send(i, t, min(SendWait, time.Until(end))); err != nil {
			return sent, err
		}
		sent++
	}
	return sent, nil
}

// CheckText says why text may not be sent as it is, or "".
func CheckText(text string) string {
	switch {
	case strings.TrimSpace(text) == "":
		return "empty message"
	case TooLong(text):
		return fmt.Sprintf("%d characters is more than a person types on WhatsApp (max %d). Say the one thing that matters now, split the rest into 2-3 short messages (--then), or put the detail in a file (send-file) / offer a call (--force sends it as is)", len([]rune(text)), MaxHumanLen)
	case InlineList(text):
		return "several points in one paragraph. Put each point on its own numbered line (1. 2. 3.) with real line breaks, links on their own line, then ask again (--force sends it as is)"
	}
	return ""
}
