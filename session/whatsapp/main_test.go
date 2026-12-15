package whatsapp

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	humanPauseOff = true // replies go at once in tests
	alwaysDay = true     // and at any hour
	os.Exit(m.Run())
}
