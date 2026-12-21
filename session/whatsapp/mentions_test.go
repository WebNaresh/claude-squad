package whatsapp

import (
	"reflect"
	"strings"
	"testing"

	"go.mau.fi/whatsmeow/types"
)

func TestMentionText(t *testing.T) {
	lid := func(u string) types.JID { return types.NewJID(u, types.HiddenUserServer) }
	members := []member{
		{jid: lid("111"), names: []string{"Siddhi Bhosale"}},
		{jid: lid("222"), names: []string{"Rahul Shah"}},
		{jid: lid("333"), names: []string{"Rahul Mehta"}},
	}
	cases := []struct {
		in, want string
		ids      []string
	}{
		{"Good morning @Siddhi Bhosale, new blog", "Good morning @111, new blog", []string{"111@lid"}},
		{"@Siddhi please review", "@111 please review", []string{"111@lid"}},
		{"@siddhi and @Siddhi again", "@111 and @111 again", []string{"111@lid"}},
		{"@Rahul check", "@Rahul check", nil}, // two Rahuls: never guessed
		{"@Rahul Mehta check", "@333 check", []string{"333@lid"}},
		{"@Sid hi", "@Sid hi", nil}, // part of a word
		{"mail me at a@b.com", "mail me at a@b.com", nil},
	}
	for _, c := range cases {
		got, ids, _ := mentionText(c.in, members)
		if got != c.want || !reflect.DeepEqual(ids, c.ids) {
			t.Errorf("mentionText(%q) = %q %v, want %q %v", c.in, got, ids, c.want, c.ids)
		}
	}
}

// Two phones of one firm saved under one name (Kolte, 21 Dec 2026): the
// person being answered gets the tag; with no hint it stays plain text.
func TestMentionTextSharedName(t *testing.T) {
	lid := func(u string) types.JID { return types.NewJID(u, types.HiddenUserServer) }
	members := []member{
		{jid: lid("465"), names: []string{"Kolte And Associates"}, ids: []string{"465", "919028076388"}},
		{jid: lid("507"), names: []string{"Kolte And Associates"}, ids: []string{"507", "919028076385"}},
		{jid: lid("213"), names: []string{"Naresh Bhosale"}, ids: []string{"213", "919370928324"}},
	}
	cases := []struct {
		in     string
		prefer []string
		want   string
		ids    []string
	}{
		{"@Kolte And Associates sir", nil, "@Kolte And Associates sir", nil},
		{"@Kolte And Associates sir", []string{"465"}, "@465 sir", []string{"465@lid"}},
		{"@Kolte And Associates sir", []string{"919028076385"}, "@507 sir", []string{"507@lid"}},
		{"@Kolte And Associates sir", []string{"213", "465"}, "@465 sir", []string{"465@lid"}},
		{"@+91 90280 76388 sir", nil, "@465 sir", []string{"465@lid"}},
		{"@919028076385 sir", nil, "@507 sir", []string{"507@lid"}},
		{"@9028076388 sir", nil, "@465 sir", []string{"465@lid"}},
	}
	for _, c := range cases {
		got, ids, _ := mentionText(c.in, members, c.prefer...)
		if got != c.want || !reflect.DeepEqual(ids, c.ids) {
			t.Errorf("mentionText(%q, %v) = %q %v, want %q %v", c.in, c.prefer, got, ids, c.want, c.ids)
		}
	}
}

func TestDisplayMentions(t *testing.T) {
	got := DisplayMentions("hi @15058356715755 and @999999999", map[string]string{"15058356715755": "Siddhi Bhosale"})
	if got != "hi @Siddhi Bhosale and @999999999" {
		t.Errorf("DisplayMentions = %q", got)
	}
}

func TestInlineList(t *testing.T) {
	bad := "@Siddhi Bhosale checked, looks good. Cover is clear, facts are correct. 3 small fixes: a) Cover Alt Text is empty. Add something like X. b) The Book a Free Demo link goes to the homepage. c) Section titles are bold text."
	good := "@Siddhi Bhosale checked, looks good\n3 small fixes:\n\n1. cover alt text is empty\n2. demo link goes to homepage\n3. section titles should be H2"
	if !InlineList(bad) || InlineList(good) || InlineList("ok sir 1. done") {
		t.Fatalf("bad=%v good=%v", InlineList(bad), InlineList(good))
	}
}

func TestQuoteTextHidesLocalNotes(t *testing.T) {
	got := quoteText("[photo] cover (file: /Users/x/.claude-squad/whatsapp/photos/A1.jpg)")
	if got != "[photo] cover" || quoteText("[voice note 0:05] (transcribing…)") != "[voice note 0:05]" {
		t.Fatalf("got %q", got)
	}
}

func TestTooLong(t *testing.T) {
	if TooLong("ok sir done") || !TooLong(strings.Repeat("x", 500)) {
		t.Fatal("length check wrong")
	}
	if TooLong("see https://www.practicestacks.in/" + strings.Repeat("a", 600)) {
		t.Fatal("a long link counted as typing")
	}
}

func TestSecretFile(t *testing.T) {
	for _, p := range []string{"/x/.env.local", "/Users/a/.ssh/id_ed25519", "/x/api.key", "/x/google-credentials.json"} {
		if !secretFile(p) {
			t.Errorf("%s not blocked", p)
		}
	}
	for _, p := range []string{"/x/invoice.pdf", "/x/screen.png"} {
		if secretFile(p) {
			t.Errorf("%s blocked", p)
		}
	}
}
