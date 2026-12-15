package session

import (
	"testing"
	"time"
)

// ps's elapsed time, so a live feed older than the cs build restarts.
func TestParseEtime(t *testing.T) {
	for in, want := range map[string]time.Duration{
		"05:07":      5*time.Minute + 7*time.Second,
		"01:02:03":   time.Hour + 2*time.Minute + 3*time.Second,
		"1-19:35:30": 24*time.Hour + 19*time.Hour + 35*time.Minute + 30*time.Second,
	} {
		if got, ok := parseEtime(in); !ok || got != want {
			t.Errorf("%q: %v %v, want %v", in, got, ok, want)
		}
	}
	if _, ok := parseEtime("x"); ok {
		t.Error("garbage parsed")
	}
}
