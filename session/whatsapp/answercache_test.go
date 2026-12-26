package whatsapp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNormalizeQuestion(t *testing.T) {
	tests := []struct{ in, want string }{
		{"How to file GST return?", "how to file gst return"},
		{"GST return kaise file kare??!", "gst return kaise file kare"},
		{"  spaces   everywhere  ", "spaces everywhere"},
	}
	for _, tt := range tests {
		got := normalizeQuestion(tt.in)
		if got != tt.want {
			t.Errorf("normalizeQuestion(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestExtractWords(t *testing.T) {
	words := extractWords("How to file GST return?")
	has := map[string]bool{}
	for _, w := range words {
		has[w] = true
	}
	if !has["gst"] || !has["return"] || !has["file"] {
		t.Errorf("extractWords missing key words: %v", words)
	}
}

func TestWordOverlap(t *testing.T) {
	a := extractWords("How to file GST return")
	b := extractWords("GST return kaise file kare")
	score := wordOverlap(a, b)
	if score < 0.5 {
		t.Errorf("wordOverlap(%v, %v) = %f, want >= 0.5", a, b, score)
	}

	c := extractWords("How to add a new client")
	score2 := wordOverlap(a, c)
	if score2 > 0.3 {
		t.Errorf("wordOverlap(%v, %v) = %f, want < 0.3 (different topics)", a, c, score2)
	}
}

func TestCacheSaveAndLookup(t *testing.T) {
	tmp := t.TempDir()
	orig := answerCachePath
	answerCachePath = func(project string) string {
		return filepath.Join(tmp, "cache.json")
	}
	defer func() { answerCachePath = orig }()

	project := filepath.Join(tmp, "testproject")
	os.MkdirAll(project, 0755)

	// save an ANSWER
	CacheSave(project, "How do I file GST return in PracticeStacks?",
		"sir Settings > GST Filing mein jaake file kar sakte ho", "ANSWER", true)

	// exact match
	reply, kind := CacheLookup(project, "How do I file GST return in PracticeStacks?")
	if kind != "ANSWER" || reply == "" {
		t.Fatalf("exact match: got kind=%q reply=%q, want ANSWER with reply", kind, reply)
	}

	// fuzzy match: same question different wording
	reply2, kind2 := CacheLookup(project, "GST return file kaise kare PracticeStacks mein?")
	if kind2 != "ANSWER" || reply2 == "" {
		t.Fatalf("fuzzy match: got kind=%q reply=%q, want ANSWER with reply", kind2, reply2)
	}

	// no match: completely different question
	reply3, _ := CacheLookup(project, "How to add a new employee and assign compliance work?")
	if reply3 != "" {
		t.Fatalf("different question matched: got reply=%q, want empty", reply3)
	}

	// WORK is not cached
	CacheSave(project, "Fix the invoice button please", "check karke batata hun sir", "WORK", true)
	reply4, _ := CacheLookup(project, "Fix the invoice button please")
	if reply4 != "" {
		t.Fatalf("WORK was cached: got reply=%q, want empty", reply4)
	}
}

func TestCacheShortQuestionsNotCached(t *testing.T) {
	tmp := t.TempDir()
	orig := answerCachePath
	answerCachePath = func(project string) string {
		return filepath.Join(tmp, "cache2.json")
	}
	defer func() { answerCachePath = orig }()

	project := filepath.Join(tmp, "testproject2")
	os.MkdirAll(project, 0755)

	// very short question: not cached
	CacheSave(project, "hi sir", "haan bolo sir", "ANSWER", true)
	reply, _ := CacheLookup(project, "hi sir")
	if reply != "" {
		t.Fatalf("short question was cached: got reply=%q, want empty", reply)
	}
}

func TestSonnetExamples(t *testing.T) {
	tmp := t.TempDir()
	orig := answerCachePath
	answerCachePath = func(project string) string {
		return filepath.Join(tmp, "cache3.json")
	}
	defer func() { answerCachePath = orig }()

	project := filepath.Join(tmp, "testproject3")
	os.MkdirAll(project, 0755)

	// empty cache: no examples
	ex := SonnetExamples(project, "", 5)
	if ex != "" {
		t.Fatalf("empty cache should return empty, got %q", ex)
	}

	// save a couple Sonnet replies
	CacheSave(project, "How to add student in PracticeStacks?",
		"sir Dashboard > Students > Add Student se add karo", "ANSWER", true)
	CacheSave(project, "Invoice kaise banaye PracticeStacks mein?",
		"Sidebar > Invoices > + Create Invoice se banao", "ANSWER", true)

	ex = SonnetExamples(project, "", 5)
	if ex == "" {
		t.Fatal("expected examples, got empty")
	}
	if !strings.Contains(ex, "Add Student") || !strings.Contains(ex, "Create Invoice") {
		t.Errorf("examples missing expected content:\n%s", ex)
	}
	if !strings.Contains(ex, "Example 1") || !strings.Contains(ex, "Example 2") {
		t.Errorf("examples missing numbering:\n%s", ex)
	}
}

// What Sonnet answers is what the free model learns from: the closest
// question first, playbook videos kept, one customer's links never, and the
// weekly pitch numbers don't wipe it.
func TestExamplesLearnByThemselves(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	os.MkdirAll(Dir(), 0o700)
	project := t.TempDir()
	doc := filepath.Join(project, SupportDoc)
	os.MkdirAll(filepath.Dir(doc), 0o755)
	book := "Add Room under Branches. Video: https://youtu.be/abc\n## Pitch results (cs updates weekly)\nsent "
	os.WriteFile(doc, []byte(book+"1"), 0o644)
	CacheSave(project, "naya room kaise banau branch mein", "Branches → Add Room https://youtu.be/abc.", "ANSWER", true)
	CacheSave(project, "student admission form kaha milega", "New Admission", "ANSWER", true)
	CacheSave(project, "meri receipt download kaise karu", "https://app.example/r/8841", "ANSWER", true)
	os.WriteFile(doc, []byte(book+"2"), 0o644)
	ex := SonnetExamples(project, "room kaise add karu branch mein", 1)
	if !strings.Contains(ex, "Add Room https://youtu.be/abc") || strings.Contains(ex, "Admission") {
		t.Errorf("closest example not picked: %q", ex)
	}
	if all := SonnetExamples(project, "", 9); strings.Contains(all, "8841") {
		t.Errorf("a customer's own link was kept: %q", all)
	}
	os.WriteFile(doc, []byte("Rooms moved. "+book+"2"), 0o644)
	if ex := SonnetExamples(project, "", 9); ex != "" {
		t.Errorf("answers from an old playbook were kept: %q", ex)
	}
}
