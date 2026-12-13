package whatsapp

import (
	"testing"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
)

func TestMediaText(t *testing.T) {
	cases := []struct {
		m     *waE2E.Message
		want  string
		audio bool
	}{
		{&waE2E.Message{AudioMessage: &waE2E.AudioMessage{PTT: proto.Bool(true), Seconds: proto.Uint32(66)}}, "[voice note 1:06]", true},
		{&waE2E.Message{AudioMessage: &waE2E.AudioMessage{Mimetype: proto.String("audio/ogg; codecs=opus"), Seconds: proto.Uint32(83)}}, "[voice note 1:23]", true},
		{&waE2E.Message{AudioMessage: &waE2E.AudioMessage{Mimetype: proto.String("audio/mpeg"), Seconds: proto.Uint32(5)}}, "[audio 0:05]", true},
		{&waE2E.Message{ImageMessage: &waE2E.ImageMessage{Caption: proto.String("bill")}}, "[photo] bill", false},
		{&waE2E.Message{VideoMessage: &waE2E.VideoMessage{Seconds: proto.Uint32(5)}}, "[video 0:05]", false},
		{&waE2E.Message{DocumentMessage: &waE2E.DocumentMessage{FileName: proto.String("GST.pdf")}}, "[document GST.pdf]", false},
		{&waE2E.Message{Conversation: proto.String("hi")}, "", false},
	}
	for _, c := range cases {
		got, a := mediaText(c.m)
		if got != c.want || (a != nil) != c.audio {
			t.Errorf("mediaText = %q (audio %v), want %q (audio %v)", got, a != nil, c.want, c.audio)
		}
	}
}

func TestAcceptCleanup(t *testing.T) {
	orig := "So my tax is why showing to them that what the tax is having with me. Even I have not assigned him."
	cases := []struct {
		name, fixed, want string
	}{
		{"word fixes kept", "So my task is why showing to them that what the task is having with me. Even I have not assigned him.",
			"So my task is why showing to them that what the task is having with me. Even I have not assigned him."},
		{"quotes and spaces trimmed", "  \"So my task is why showing to them that what the task is having with me. Even I have not assigned him.\" ",
			"So my task is why showing to them that what the task is having with me. Even I have not assigned him."},
		{"empty", "", orig},
		{"summary", "The client says his tasks are visible to staff.", orig},
		{"translation", "तो मेरा टास्क उन्हें क्यों दिख रहा है जो टास्क मेरे पास है। मैंने उसे असाइन भी नहीं किया है।", orig},
		{"chat reply added", "Sure! Here is the corrected transcript: So my task is why showing to them that what the task is having with me. Even I have not assigned him. Let me know if you need anything else.", orig},
	}
	for _, c := range cases {
		if got := acceptCleanup(orig, c.fixed); got != c.want {
			t.Errorf("%s: got %q", c.name, got)
		}
	}
}

func TestMostlyDevanagari(t *testing.T) {
	for s, want := range map[string]bool{
		"अगर client data देता है, तो कैसे बंद होगा":     true,
		"उसका common email नहीं आ रहा है सभी पोटल में.": true,
		"So my tax is why showing to them":                   false,
		"Sir please check, GST return file karna hai aaj hi": false,
		"": false,
	} {
		if got := mostlyDevanagari(s); got != want {
			t.Errorf("mostlyDevanagari(%q) = %v, want %v", s, got, want)
		}
	}
}

func TestMostlyUrdu(t *testing.T) {
	for s, want := range map[string]bool{
		"Business owners, leads لانے کے لیے پیسہ بھی آپ خرچ کر رہے ہو": true,
		"अगर client data देता है":                                      false,
		"So my task is showing": false,
	} {
		if got := mostlyUrdu(s); got != want {
			t.Errorf("mostlyUrdu(%q) = %v, want %v", s, got, want)
		}
	}
}
