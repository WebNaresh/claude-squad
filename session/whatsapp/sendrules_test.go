package whatsapp

import (
	"os"
	"testing"
)

func TestSendBlocked(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	cust, mate, other, grp := "91111@s.whatsapp.net", "92222@s.whatsapp.net", "93333@s.whatsapp.net", "120363@g.us"
	_ = os.MkdirAll(Dir(), 0o755)
	if err := writeJSON(linksPath(), []Link{{JID: cust, Project: "/p", Mode: "auto"}, {JID: mate, Project: "/p", Mate: true}, {JID: grp, Project: "/p", Group: true}}); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		jid, text string
		block     bool
	}{
		{cust, "sir main aapko call karta hun 4 baje", true},
		{cust, "please share your Zoho login and password", true},
		{cust, "OTP bhej dijiye sir", true},
		{cust, "anydesk install kar lijiye", true},
		{cust, "login page pe number daaliye, 'Send OTP' dabaiye, fir OTP daaliye", false},
		{cust, "OTP aayega, wo OTP daal dijiye", false},
		{cust, "aapka login ID aur password share kar dijiye", true},
		{cust, "Zoho ka login bhej do", true},
		{cust, "login karke Send button dabaiye", false},
		{cust, "apna password kabhi kisi ko mat bataiye", false},
		{cust, "Settings → Branches → Edit Layout me seats bana lijiye", false},
		{mate, "call karta hun 5 min me", false},
		{other, "call karta hun", false},
		{grp, "ok sir, 4 PM demo call karte hain", false},
		{grp, "group me apna password share kar dijiye", true},
	} {
		if got := SendBlocked(c.jid, c.text) != ""; got != c.block {
			t.Errorf("%q to %s: blocked=%v, want %v", c.text, c.jid, got, c.block)
		}
	}
}
