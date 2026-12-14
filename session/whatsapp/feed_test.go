package whatsapp

import (
	"bytes"
	"os"
	"strings"
	"testing"
	"time"
)

func TestLiveFeed(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
	feed("← %s: %s", "Rajan", "line one\nline two")
	if got := FeedTail(5); len(got) != 1 || !strings.Contains(got[0], "← Rajan: line one / line two") {
		t.Fatalf("tail %q", got)
	}
	var out bytes.Buffer
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() { FollowFeed(&out, stop); close(done) }()
	time.Sleep(200 * time.Millisecond)
	logSent(SentEntry{Name: "Rajan", Kind: "message", Text: "haan sir", Tile: "cc_ps_3"})
	time.Sleep(1500 * time.Millisecond)
	close(stop)
	<-done
	if !strings.Contains(out.String(), "→ Rajan: haan sir  (sent by session cc_ps_3)") {
		t.Errorf("followed %q", out.String())
	}
}
