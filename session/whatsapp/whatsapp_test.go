package whatsapp

import (
	"strings"
	"testing"
)

var testChats = []Chat{
	{JID: "111@s.whatsapp.net", Name: "Rajan Patil"},
	{JID: "222@s.whatsapp.net", Name: "Rajan Kumar"},
	{JID: "333@g.us", Name: "PracticeStack Team", Group: true},
	{JID: "444@g.us", Name: "practicestack team", Group: true},
	{JID: "555@g.us", Name: "Abhyasika Owners", Group: true},
}

func TestResolve(t *testing.T) {
	cases := []struct {
		to, want, err string
	}{
		{"Abhyasika Owners", "555@g.us", ""},
		{"abhyasika", "555@g.us", ""},                          // one partial match
		{"+91 98765 43210", "919876543210@s.whatsapp.net", ""}, // phone number
		{"Rajan", "", "matches 2 chats"},                       // never guesses
		{"PracticeStack Team", "", "matches 2 chats"},          // same name twice (any case)
		{"Nobody", "", "no contact or group"},
		{"333@g.us", "333@g.us", ""},
	}
	for _, c := range cases {
		jid, _, _, err := resolve(testChats, c.to)
		if c.err != "" {
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("%q: want error %q, got %v (%s)", c.to, c.err, err, jid)
			}
			continue
		}
		if err != nil || jid.String() != c.want {
			t.Errorf("%q: got %s, %v; want %s", c.to, jid, err, c.want)
		}
	}
}

func TestResolveJIDKeepsName(t *testing.T) {
	// Reply alerts pass the chat's JID to allow --to; the grant should show its name.
	if _, name, _, err := resolve(testChats, "555@g.us"); err != nil || name != "Abhyasika Owners" {
		t.Errorf("got %q, %v; want Abhyasika Owners", name, err)
	}
	if _, name, _, _ := resolve(testChats, "999@g.us"); name != "999@g.us" {
		t.Errorf("unknown JID should keep the JID as name, got %q", name)
	}
}

func TestFindChatsExactFirst(t *testing.T) {
	got := FindChats(append(testChats, Chat{JID: "666@g.us", Name: "Abhyasika Owners 2", Group: true}), "abhyasika owners")
	if len(got) != 1 || got[0].JID != "555@g.us" {
		t.Errorf("exact name should win over longer names: %v", got)
	}
}
