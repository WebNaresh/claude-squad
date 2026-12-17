package whatsapp

import "testing"

func TestTrivialKind(t *testing.T) {
	tests := []struct {
		msg  string
		want string
	}{
		// REACT: bare acknowledgements
		{"ok", "REACT"},
		{"Ok", "REACT"},
		{"OK", "REACT"},
		{"ok.", "REACT"},
		{"thanks", "REACT"},
		{"thanks!", "REACT"},
		{"Thank you", "REACT"},
		{"done", "REACT"},
		{"noted", "REACT"},
		{"ji", "REACT"},
		{"ha", "REACT"},
		{"accha", "REACT"},
		{"hmm", "REACT"},
		{"👍", "REACT"},
		{"🙏", "REACT"},
		{"👌", "REACT"},
		{"✅", "REACT"},
		{"yes", "REACT"},

		// REACT: Hindi/Marathi acks
		{"haan", "REACT"},
		{"nahi", "REACT"},
		{"sahi", "REACT"},
		{"sahi hai", "REACT"},
		{"theek hai", "REACT"},
		{"bilkul", "REACT"},
		{"ho gaya", "REACT"},
		{"ho gya", "REACT"},
		{"ji ha", "REACT"},
		{"acha", "REACT"},

		// REACT: emoji-only
		{"😊", "REACT"},
		{"😊👍", "REACT"},
		{"🎉🎊", "REACT"},

		// REACT with reply-to prefix
		{"(replying to: \"how is it going?\")\nok", "REACT"},
		{"(replying to: \"done yet?\")\nthanks", "REACT"},

		// REACT: batched trivial messages (joined by \n in collect)
		{"ok\nthanks", "REACT"},
		{"👍\n🙏", "REACT"},
		{"done\nnoted", "REACT"},
		{"ok\nok\nok", "REACT"},
		{"haan\ntheek hai", "REACT"},

		// NONE: empty
		{"", "NONE"},
		{"   ", "NONE"},
		{"\n\n", "NONE"},

		// Not trivial: real messages go to Sonnet
		{"ok sir", ""},
		{"thanks a lot sir", ""},
		{"ok but what about the invoice?", ""},
		{"please check the services", ""},
		{"hi", ""},
		{"hello", ""},
		{"kya status hai?", ""},
		{"GST return file kar dijiye", ""},
		{"can you help me?", ""},
		{"where is the payment option?", ""},

		// Not trivial: batched with one real message
		{"ok\nwhat about the invoice?", ""},
		{"thanks\nplease check status", ""},
		{"👍\nand one more thing", ""},
	}
	for _, tt := range tests {
		got := trivialKind(tt.msg)
		if got != tt.want {
			t.Errorf("trivialKind(%q) = %q, want %q", tt.msg, got, tt.want)
		}
	}
}

func TestNormalizeOllamaOutput(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			"clean format",
			"ANSWER\nREPLY: sir Dashboard > Students mein jaake add kariye",
			"ANSWER\nREPLY: sir Dashboard > Students mein jaake add kariye",
		},
		{
			"label = text on one line",
			"ANSWER = Fee reminders automatically go via WhatsApp",
			"ANSWER\nREPLY: Fee reminders automatically go via WhatsApp",
		},
		{
			"label: REPLY: on one line",
			"ANSWER: REPLY: sir Dashboard se add kariye",
			"ANSWER\nREPLY: sir Dashboard se add kariye",
		},
		{
			"label: text without REPLY prefix",
			"ANSWER: sir add student wala option Dashboard mein hai",
			"ANSWER\nREPLY: sir add student wala option Dashboard mein hai",
		},
		{
			"REACT alone",
			"REACT",
			"REACT",
		},
		{
			"NONE alone",
			"NONE",
			"NONE",
		},
		{
			"WORK with REPLY on next line",
			"WORK\nREPLY: check karke batata hun sir\nTITLE: Fix student add button",
			"WORK\nREPLY: check karke batata hun sir\nTITLE: Fix student add button",
		},
		{
			"DRAFT: text",
			"DRAFT: sir aapka payment pending hai",
			"DRAFT\nREPLY: sir aapka payment pending hai",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := normalizeOllamaOutput(tt.in)
			if got != tt.want {
				t.Errorf("normalizeOllamaOutput(%q)\n  got  %q\n  want %q", tt.in, got, tt.want)
			}
		})
	}
}
