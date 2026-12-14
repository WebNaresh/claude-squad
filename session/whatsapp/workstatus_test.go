package whatsapp

import (
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestClientWords(t *testing.T) {
	cases := map[string][]string{
		"Kolte Group X Practicestack ERP":   {"kolte"},
		"Cs Adv Rajan Kumar Practice Stack": {"rajan", "kumar"},
		"PracticeStacks Marketing":          nil,
	}
	for chat, want := range cases {
		if got := clientWords(chat, "/x/practice-stack"); !reflect.DeepEqual(got, want) {
			t.Errorf("clientWords(%q) = %v, want %v", chat, got, want)
		}
	}
}

// "whats the status" in the Kolte group: the prompt must carry the issues
// the sessions worked on for that chat and their state.
func TestWorkStatusForChat(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	_ = os.MkdirAll(Dir(), 0o700)
	key := "120363432092515014@g.us"
	now := time.Now()
	logSent(SentEntry{At: now.Add(-8 * time.Hour), Chat: key, Kind: "message", Text: "in-charge options ready", Tile: "cc_practice-stack_i3923"})
	logSent(SentEntry{At: now.Add(-8 * time.Hour), Chat: key, Kind: "message", Text: "location fixed", Tile: "cc_practice-stack_i3924"})
	logSent(SentEntry{At: now, Chat: "other@g.us", Kind: "message", Text: "x", Tile: "cc_practice-stack_i9999"})
	addDraft(Draft{ID: "w1", Key: key, JID: key, Message: "receipts on account", At: now, State: "auto", Issue: 3950})

	oldStates, oldTiles := issueStates, projectTiles
	defer func() { issueStates, projectTiles = oldStates, oldTiles }()
	var gotNums []int
	var gotWords []string
	issueStates = func(_ string, nums []int, words []string) []issueState {
		gotNums, gotWords = nums, words
		return []issueState{
			{Number: 3923, Title: "In-charge roles", State: "CLOSED", ClosedAt: now, UpdatedAt: now},
			{Number: 3924, Title: "Attendance location", State: "OPEN", UpdatedAt: now},
			{Number: 3950, Title: "On-account receipts", State: "OPEN", UpdatedAt: now},
			{Number: 3949, Title: "[Follow-up] message Rohit Kolte", State: "OPEN", UpdatedAt: now},
			{Number: 3951, Title: "Dark mode", State: "CLOSED", Reason: "NOT_PLANNED", ClosedAt: now, UpdatedAt: now},
			{Number: 100, Title: "old Kolte thing", State: "CLOSED", UpdatedAt: now.Add(-90 * 24 * time.Hour)},
		}
	}
	projectTiles = func(string) map[string]string { return map[string]string{"cc_practice-stack_i3924": "fixing"} }

	out := workStatus(key, "Kolte Group X Practicestack ERP", "/x/practice-stack", "")
	if !reflect.DeepEqual(gotNums, []int{3950, 3924, 3923}) || !reflect.DeepEqual(gotWords, []string{"kolte"}) {
		t.Fatalf("looked up %v %v", gotNums, gotWords)
	}
	for _, want := range []string{
		"#3923 In-charge roles — DONE",
		"#3924 Attendance location — open, a session is working on it now",
		"#3950 On-account receipts — open, not done yet — filed from this chat",
		"#3949 [Follow-up] message Rohit Kolte — open, not done yet — names this client",
		"#3951 Dark mode — closed WITHOUT being done",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "#9999") || strings.Contains(out, "#100 ") {
		t.Errorf("other chat's or stale issue listed:\n%s", out)
	}
}
