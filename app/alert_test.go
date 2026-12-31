package app

import (
	"strings"
	"testing"
)

// The text must never be part of the script (joiners, quotes).
func TestAlertTextIsAnArgument(t *testing.T) {
	text := "नक्\u200dकी \"quoted\" 👨\u200d💻"
	args := alertCmd(text).Args
	if args[len(args)-1] != text {
		t.Fatalf("text not passed whole: %q", args)
	}
	for _, a := range args[:len(args)-1] {
		if strings.Contains(a, "quoted") {
			t.Errorf("text inside the script: %q", a)
		}
	}
}
