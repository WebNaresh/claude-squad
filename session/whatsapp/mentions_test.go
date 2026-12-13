package whatsapp

import (
	"reflect"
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

func TestDisplayMentions(t *testing.T) {
	got := DisplayMentions("hi @15058356715755 and @999999999", map[string]string{"15058356715755": "Siddhi Bhosale"})
	if got != "hi @Siddhi Bhosale and @999999999" {
		t.Errorf("DisplayMentions = %q", got)
	}
}
