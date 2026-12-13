package whatsapp

import (
	"os"
	"testing"
)

func TestDisplayFromNames(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
	addNames(map[string]string{"135540645081092": "Siddhi Bhosale"}, false)
	addNames(map[string]string{"135540645081092": "Siddhi"}, false) // push name doesn't replace
	names := ReadNames()
	if got := DisplayFrom("+135540645081092", names); got != "Siddhi Bhosale" {
		t.Fatalf("got %q", got)
	}
	if got := DisplayFrom("+999", names); got != "+999" {
		t.Fatalf("unknown id changed: %q", got)
	}
	if got := DisplayFrom("me", names); got != "me" {
		t.Fatalf("me changed: %q", got)
	}
}
