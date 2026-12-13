package session

import (
	"testing"
	"time"
)

func TestBackToPrimary(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	// No primary set: never.
	if _, ok := BackToPrimary(time.Now(), time.Minute); ok {
		t.Fatal("no primary, but switching")
	}
	if err := SetPrimaryAccount("nope"); err == nil {
		t.Fatal("unknown account accepted")
	}
}
