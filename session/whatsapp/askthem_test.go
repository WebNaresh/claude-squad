package whatsapp

import (
	"strings"
	"testing"
)

// A session on a customer's ask asks the customer what they want, not the
// developer (user, 2026-12-17: "if user is saying on whatsapp ask them directly").
func TestWorkNoteSaysAskThem(t *testing.T) {
	if n := workTellNote("Kolte", 0); !strings.Contains(n, askThemRule) {
		t.Fatalf("tell note lacks the ask-them rule: %s", n)
	}
}
