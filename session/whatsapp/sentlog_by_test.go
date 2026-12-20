package whatsapp

import (
	"os"
	"strings"
	"testing"
	"time"
)

// The sender comes before the text, so a narrow feed window still shows it.
func TestFeedNamesSenderFirst(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o755)
	logSent(SentEntry{At: time.Now(), Chat: "g", Name: "Income N Filing", Kind: "reply", Text: strings.Repeat("long text ", 30), Tile: "cc_practice-stack_3"})
	logSent(SentEntry{At: time.Now(), Chat: "g", Name: "Income N Filing", Kind: "message", Text: "ok sir"})
	b, _ := os.ReadFile(feedPath())
	got := string(b)
	if !strings.Contains(got, "→ [cc_practice-stack_3] Income N Filing: long text") || !strings.Contains(got, "→ [cs] Income N Filing: ok sir") {
		t.Fatalf("sender not first:\n%s", got)
	}
}
