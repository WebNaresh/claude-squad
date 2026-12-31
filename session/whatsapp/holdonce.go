package whatsapp

import (
	"regexp"
	"strings"
	"time"
)

// "Will check" once: an unsure reply still goes out in an auto chat, and for
// money or account questions it can only say "check karto sir". Afroz got it
// six times in one day, twice right after the developer had typed there
// (user, 2026-12-31: "not a good way treating user … it is look like AI").
// Now cs says it once; after that the developer has to answer.

// willCheckRe: "I'll check" in Marathi, Hindi or English. Not "check kara"
// (asking them to check) and not "check kela / kiya" (a result).
var willCheckRe = regexp.MustCompile(`(?i)\bcheck\s*(karto|karte|karta|karti|karun|karke|kar ke|karunga|karenge|krto|krta)\b|` +
	`\b(baghto|baghun|pahto|pahun|tapasto|tapasun|dekhta hun?|dekh ke|dekhke|dekhkar)\b|` +
	`\b(let me|i'?ll|will) (check|look)\b|\bchecking\b|` +
	`(चेक|तपास)\s*(करतो|करते|करून|करके|करता)|बघतो|बघून|पाहतो|पाहून|तपासतो|तपासून|देखता ह|देखकर`)

// willCheckMax: a longer reply answers something too ("1. … 2. … the rest
// check karke batata hun") and is not held.
const willCheckMax = 12 // words

// willCheckLine: the reply says little more than "I'll check".
func willCheckLine(text string) bool {
	return len(strings.Fields(text)) <= willCheckMax && willCheckRe.MatchString(text)
}

// workClaimRe: "it is being worked on". In an unsure (DRAFT) reply nothing
// shows that it is, so it is made up. The same for "I saw your photo": the
// reply writer can't open photos.
var workClaimRe = regexp.MustCompile(`(?i)\b(ka+m|work) (chalu|suru|chal|in progress)|\bworking on\b|\b(zala|zhala|jhala) ki sangt|` +
	`\bho(te hi| jaye(ga)? to| gaya to) (batata|bataunga|batayenge|update)|काम (चालू|सुरू|चल)|` +
	`\b(photo|screenshot)s? (mi )?(baghitl[aei]|baghit?la|pahil[aei]|dekh ?l[iy]a|dekha)\b`)

// askRe: the line asks them ("kaam chalu ahe ka?"), it claims nothing.
var askRe = regexp.MustCompile(`(?i)\?|\b(ka|kya)( sir| ma'?am)?\s*$`)

func madeUpClaim(text string) bool { return workClaimRe.MatchString(text) && !askRe.MatchString(text) }

const (
	willCheckAgain = 12 * time.Hour   // one "will check" per chat in this time, unless you answered since
	willCheckTalk  = 10 * time.Minute // you typed here this recently: you are on it yourself
)

// willCheckHeld says why a "will check" line must not go out on its own (""
// if it may). waiting: nobody but cs has answered them, so tell the developer.
// from: who asked; in a group each person's question is their own.
func willCheckHeld(key, from, text string, now time.Time) (why string, waiting bool) {
	if !willCheckLine(text) {
		return "", false
	}
	recs := ReadMessages(key)
	bySent := map[string]Draft{}
	for _, d := range ReadDrafts() {
		if d.SentID != "" {
			bySent[d.SentID] = d
		}
	}
	for i := len(recs) - 1; i >= 0; i-- {
		m := recs[i]
		if !m.FromMe {
			continue
		}
		age := now.Sub(m.At)
		you := !m.ByCS || m.Tile != "" // the developer, or one of their sessions
		if you && age < willCheckTalk {
			return "you are talking in this chat: \"will check\" adds nothing", false
		}
		asked := bySent[m.ID]
		if strings.HasSuffix(key, "@g.us") && asked.From != "" && from != "" && asked.From != from {
			continue // that one answered someone else in the group
		}
		if strings.HasSuffix(asked.ID, "-check") {
			return "", false // the code check answered: this is a new question
		}
		if age < willCheckAgain && willCheckLine(m.Text) {
			return "already told them we'll check: they need your answer", true
		}
		if you {
			return "", false // answered: this is a new question
		}
	}
	return "", false
}

// willCheckRule: the same in words, for the reply writer.
const willCheckRule = "Saying you'll check: at most once in a conversation, and it always names their problem in their own words, so they see it was read " +
	"(\"payment ka hot nahi te baghto sir\", \"biometric cha check karun sangto\", \"face ka check karke batata hun\"), never a bare \"check karto sir\". " +
	"For a can-it / is-it-possible question use \"check karun sangto\" (Marathi) or \"check karke batata hun\" (Hindi), never \"baghto\": those words start a look in the code. " +
	"This also holds where a rule here gives \"check karke batata hun sir\" as the reply: put their problem in it. " +
	"If our earlier messages already say we'll check, do not say it again in any wording: DRAFT, with a REPLY that asks the one thing still needed from them. " +
	"Nothing needed from them: DRAFT with REPLY \"check karto sir\" (cs holds it and calls the developer). " +
	"Never say you saw the problem, are working on it or will tell them when it is done unless the conversation or the work for this chat shows it. " +
	"Ask for a screenshot only if they have not sent one. Never say a payment was received or their account is on unless the developer said so in the conversation.\n"

// remindAfter: a held customer hears nothing until you answer, so a missed
// notification comes once more.
const remindAfter = 15 * time.Minute

// alertWaiting tells the developer that this customer waits for them.
func (r *Runner) alertWaiting(d Draft, lead string) {
	if r.Alert != nil {
		r.Alert(d.Chat + lead + " on WhatsApp (Ctrl+Space B): " + clip(oneLine(d.Message), 80))
	}
}

// remindWaiting repeats the notification once per chat whose held reply is
// still unanswered. Your own reply drops the draft, so it stops there.
func (r *Runner) remindWaiting(now time.Time) {
	told := map[string]bool{} // by chat
	for _, d := range ReadDrafts() {
		if d.State != "ready" || d.Waiting.IsZero() || d.Reminded || now.Sub(d.Waiting) < remindAfter {
			continue
		}
		_ = UpdateDraft(d.ID, func(x *Draft) { x.Reminded = true })
		if !told[d.JID] {
			told[d.JID] = true
			feed("   %s → still waiting for your answer", d.Chat)
			r.alertWaiting(d, " still waits for your answer")
		}
	}
}

// moneyRe: a payment that fails or was made. The code can't show it, so no
// code check: it is the developer's to answer.
var moneyRe = regexp.MustCompile(`(?i)\b(payments?|paid|auto ?pay|refund|wallet|paise|upi|razorpay)\b|पेमेंट|पैसे`)

// codeCanTell: the reply promised a check that reading the code can settle.
func codeCanTell(d Draft, reply string) bool {
	return holdingReply(reply) && !moneyRe.MatchString(d.Message)
}
