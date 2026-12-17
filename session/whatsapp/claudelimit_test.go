package whatsapp

import (
	"os"
	"testing"
	"time"
)

func TestNoteClaudeLimit(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir()) // the feed line goes here, not to the real feed
	_ = os.MkdirAll(Dir(), 0o700)
	TakeClaudeLimits()
	limitFed = time.Time{}
	now := time.Date(2026, 12, 17, 10, 45, 0, 0, time.Local)
	msg := "You've hit your 5-hour limit · resets 12:40pm (Asia/Calcutta) · out of usage credits"
	noteClaudeLimit(msg, now)
	noteClaudeLimit(msg, now.Add(time.Minute)) // same limit: once
	noteClaudeLimit("Error: network down", now)
	got := TakeClaudeLimits()
	if len(got) != 1 || got[0].At.Hour() != 12 || got[0].At.Minute() != 40 {
		t.Fatalf("got %+v", got)
	}
	if n := len(FeedTail(10)); n != 1 {
		t.Fatalf("feed lines = %d, want 1", n)
	}
	if len(TakeClaudeLimits()) != 0 {
		t.Fatal("not forgotten after take")
	}
}
