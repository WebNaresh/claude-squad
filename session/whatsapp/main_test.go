package whatsapp

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	humanPauseOff = true // replies go at once in tests
	alwaysDay = true     // and at any hour
	// No test may reach a real model: a run used to load the local one (5-9 GB
	// of this Mac's memory), and would now spend the free Cloudflare allowance.
	ollamaURL = "http://127.0.0.1:1/api/generate"
	cloudflareURL = "http://127.0.0.1:1/%s"
	os.Exit(m.Run())
}
