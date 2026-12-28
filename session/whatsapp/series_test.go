package whatsapp

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestTypingGap(t *testing.T) {
	short, long := typingGap("ok", 0), typingGap(strings.Repeat("a", 400), 0)
	if short < 3*time.Second || long <= short {
		t.Errorf("short %s, long %s", short, long)
	}
	if most := typingGap(strings.Repeat("a", 450), 2999*1000); most > 12*time.Second {
		t.Errorf("longest pause %s", most)
	}
	if typingGap("ok", 1000*1000) == short {
		t.Error("every pause is the same length")
	}
}

// The pause is per chat, and only for messages.
func TestTooSoon(t *testing.T) {
	old := chatSentAt
	t.Cleanup(func() { chatSentAt = old })
	now := time.Now()
	chatSentAt = map[string]time.Time{"a": now.Add(-time.Second), "b": now.Add(-time.Minute)}
	m := Outgoing{Text: "hello"}
	if !tooSoon("a", m, "1", now) {
		t.Error("a second message went out after 1 s")
	}
	if tooSoon("b", m, "1", now) || tooSoon("new", m, "1", now) {
		t.Error("another chat waits too")
	}
	if tooSoon("a", Outgoing{ReactID: "x", React: "👍"}, "1", now) || tooSoon("a", Outgoing{Action: "edit"}, "1", now) {
		t.Error("a reaction or an edit waits")
	}
}

// A short message never overtakes the long one queued before it.
func TestMustWaitKeepsOrder(t *testing.T) {
	old := chatSentAt
	t.Cleanup(func() { chatSentAt = old })
	now := time.Now()
	chatSentAt = map[string]time.Time{"a": now.Add(-5 * time.Second)}
	held := map[string]bool{}
	short := Outgoing{Text: "ok"}
	if tooSoon("a", short, "2", now) {
		t.Fatal("the short one alone could go: the test needs that")
	}
	if !mustWait(held, "a", Outgoing{Text: strings.Repeat("a", 300)}, "1", now) || !mustWait(held, "a", short, "2", now) {
		t.Error("the second message overtook the first")
	}
	if mustWait(held, "b", short, "3", now) || mustWait(held, "a", Outgoing{ReactID: "x"}, "4", now) {
		t.Error("another chat or a reaction waits")
	}
}

func TestSendSeries(t *testing.T) {
	var out []string
	send := func(_ int, s string, _ time.Duration) error { out = append(out, s); return nil }
	quiet := func() []Record { return nil }
	if n, err := SendSeries([]string{"1", "2", "3"}, send, quiet); n != 3 || err != nil || strings.Join(out, "") != "123" {
		t.Fatalf("%d %v %v", n, err, out)
	}
	// they write after the first: the rest stays
	out = nil
	n, err := SendSeries([]string{"1", "2"}, send, func() []Record { return []Record{{Text: "wait"}} })
	if n != 1 || err == nil || !strings.Contains(err.Error(), "wait") || len(out) != 1 {
		t.Fatalf("%d %v %v", n, err, out)
	}
	n, err = SendSeries([]string{"1", "2", "3"}, func(i int, _ string, wait time.Duration) error {
		if wait <= 0 || wait > SendWait {
			t.Errorf("wait %s", wait)
		}
		if i == 1 {
			return errors.New("offline")
		}
		return nil
	}, quiet)
	if n != 1 || err == nil {
		t.Fatalf("after a failure: %d %v", n, err)
	}
}

func TestSpamBlocked(t *testing.T) {
	watchHome(t)
	now := time.Now()
	for i := 0; i < maxUnanswered-1; i++ {
		storeMessages(sagar, Record{ID: string(rune('a' + i)), At: now.Add(time.Duration(i-20) * time.Second), FromMe: true, ByCS: true, Text: "x"})
	}
	if why := SpamBlocked(sagar, 1); why != "" {
		t.Errorf("message %d refused: %s", maxUnanswered, why)
	}
	if SpamBlocked(sagar, 2) == "" {
		t.Error("too many in a row went through")
	}
	storeMessages(sagar, Record{ID: "z", At: now, From: "Sagar", Text: "ok"})
	if why := SpamBlocked(sagar, MaxSeries); why != "" {
		t.Errorf("after their answer: %s", why)
	}
}
