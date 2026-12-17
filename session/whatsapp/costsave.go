package whatsapp

// Cost-saving: skip a Sonnet call when Go can decide on its own (user,
// 2026-12-17: "usage is going very fast"). A message that is always NONE
// or REACT (single emoji, bare "ok", "thanks") is handled without Claude.
// Also handles batched messages where every line is individually trivial
// ("ok\nthanks" batched at autoQuiet).

import (
	"regexp"
	"strings"
)

// emojiOnlyRe: nothing but emoji, variation selectors, ZWJ, skin-tone
// modifiers and whitespace.
var emojiOnlyRe = regexp.MustCompile(`^[\s\p{So}\p{Sk}\x{200D}\x{FE00}-\x{FE0F}\x{1F3FB}-\x{1F3FF}\x{1F600}-\x{1F64F}\x{1F680}-\x{1F6FF}\x{1F900}-\x{1F9FF}\x{1FA00}-\x{1FAFF}\x{2600}-\x{27BF}\x{2300}-\x{23FF}\x{2B50}\x{2764}\x{200D}\x{E0020}-\x{E007F}\x{1F1E0}-\x{1F1FF}]+$`)

// trivialWords: single-word or very short messages that need no Sonnet.
// REACT for acknowledgements that get a 👍; NONE for noise. Only bare
// words match: "ok sir" or "thanks a lot" go to Sonnet because they may
// carry a question before or after.
var trivialWords = map[string]string{
	"ok":        "REACT",
	"okay":      "REACT",
	"k":         "REACT",
	"yes":       "REACT",
	"no":        "REACT",
	"ha":        "REACT",
	"haa":       "REACT",
	"haan":      "REACT",
	"nahi":      "REACT",
	"ji":        "REACT",
	"ji ha":     "REACT",
	"hmm":       "REACT",
	"hm":        "REACT",
	"accha":     "REACT",
	"achha":     "REACT",
	"acha":      "REACT",
	"theek":     "REACT",
	"thik":      "REACT",
	"theek hai": "REACT",
	"thik hai":  "REACT",
	"sahi":      "REACT",
	"sahi hai":  "REACT",
	"bilkul":    "REACT",
	"done":      "REACT",
	"noted":     "REACT",
	"thanks":    "REACT",
	"thank you": "REACT",
	"thankyou":  "REACT",
	"dhanyawad": "REACT",
	"shukriya":  "REACT",
	"ho gaya":   "REACT",
	"ho gya":    "REACT",
	"👍":         "REACT",
	"🙏":         "REACT",
	"👌":         "REACT",
	"✅":         "REACT",
	"🤝":         "REACT",
}

// trivialKind returns "REACT" or "NONE" when the message needs no Sonnet
// call, "" when it should go to Claude. Only handles messages that are
// ALWAYS trivial regardless of context. For batched messages (joined with
// \n by collect), every line must be trivial for the whole to be trivial.
func trivialKind(msg string) string {
	text := strings.TrimSpace(msg)
	if text == "" {
		return "NONE"
	}
	// strip "(replying to: …)" prefix: reply context doesn't change
	// whether "ok" or "👍" is trivial
	if strings.HasPrefix(text, "(replying to:") {
		if i := strings.Index(text, ")\n"); i >= 0 {
			text = strings.TrimSpace(text[i+2:])
		}
	}
	// batched messages: "ok\nthanks" from two messages within autoQuiet
	if strings.Contains(text, "\n") {
		lines := strings.Split(text, "\n")
		best := "NONE"
		for _, line := range lines {
			k := trivialOne(line)
			if k == "" {
				return "" // one real line → whole batch goes to Sonnet
			}
			if k == "REACT" {
				best = "REACT"
			}
		}
		return best
	}
	return trivialOne(text)
}

// trivialOne classifies a single line (no newlines).
func trivialOne(text string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return "NONE"
	}
	low := strings.ToLower(text)
	low = strings.TrimRight(low, ".!?,;:")
	low = strings.TrimSpace(low)
	if k, ok := trivialWords[low]; ok {
		return k
	}
	if emojiOnlyRe.MatchString(text) {
		return "REACT"
	}
	return ""
}
