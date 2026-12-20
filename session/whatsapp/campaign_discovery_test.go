package whatsapp

import (
	"strings"
	"testing"
)

// Sales replies learn the library (size, who runs it) before any feature
// question (user, 2026-12-18: "first get context ... ask how many students").
func TestLeadMeaningAsksSizeBeforeFeatures(t *testing.T) {
	size := strings.Index(leadMeaning, "kitne students")
	if size < 0 {
		t.Fatal("no size question in the sales order")
	}
	if rec := strings.Index(leadMeaning, "(4) only now RECOMMEND"); rec < size {
		t.Fatal("size question must come before the recommend step")
	}
	for _, want := range []string{"easy hai", "koi staff rakha hai", "No question about a feature", "never a cue for the price", "money-back"} {
		if !strings.Contains(leadMeaning, want) {
			t.Errorf("sales order lacks %q", want)
		}
	}
}

// A sign-up who never replied gets a hook, not a set-up quiz (user,
// 2026-12-18: "he don't even see our message").
func TestSilentSignupFollowUpIsHook(t *testing.T) {
	for _, want := range []string{"NEVER replied", "HOOK", "14 free days", "Never a set-up quiz"} {
		if !strings.Contains(signupHookRule, want) {
			t.Errorf("follow-up rule lacks %q", want)
		}
	}
}
