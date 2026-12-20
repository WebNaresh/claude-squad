package whatsapp

import (
	"strings"
	"testing"
)

// The 17 Dec chat: three stock lines sent again and again to one lead.
func TestPitchesIn(t *testing.T) {
	ours := []string{
		"sir abhyasika mein har student ko fee reminder whatsapp pe apne aap jaata hai\n14 din free hai, try karoge? setup mein main saath rahunga 🙂",
		"sir 120 seats ka ₹449 mahina, 1 saal ka ₹4,000\nek baar le liya to 80-90% kaam apne aap ho jayega",
		"samajh sakta hun sir, library chief aapko kitne mein pada?",
	}
	got := pitchesIn(ours)
	for _, want := range []string{"80-90%", "14-day free trial", "the help offer", "samajh sakta", "the price"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	if strings.Contains(got, "regret") {
		t.Errorf("regret was never said: %q", got)
	}
	if pitchesIn([]string{"sir aapki library mein kitni seats hai?"}) != "" {
		t.Error("a plain question is no pitch")
	}
}
