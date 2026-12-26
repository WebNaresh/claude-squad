package whatsapp

// Messages that aren't text: voice notes, photos, videos, documents. Each is
// stored as a "[voice note 1:06]" style line (plus its caption) so a session
// knows it exists, and a voice note is turned into text on this Mac with
// whisper.cpp (whisper-cli + ffmpeg). Two things leave the Mac: with a
// Cloudflare login saved, the text of an English note goes there to be
// cleaned up (else a local Ollama model does it), and a mostly-Hindi note is
// uploaded to Sarvam (paid) when a key is set (SARVAM_API_KEY or sarvam-key here);
// without a key, or with CS_SARVAM=off, no audio goes to an outside service.
// The audio is deleted once transcribed.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
)

// transcribeMaxAge: older voice notes from history are only labelled.
const transcribeMaxAge = 7 * 24 * time.Hour

// turboModel: whisper large-v3-turbo, 5-bit (~550 MB). Accurate on Hindi,
// Marathi and Hinglish; about 5 s for a 1-minute note on Apple silicon.
const (
	turboModel = "ggml-large-v3-turbo-q5_0.bin"
	turboURL   = "https://huggingface.co/ggerganov/whisper.cpp/resolve/main/" + turboModel
)

// whisperPrompt steers mixed notes to keep English words in English
// instead of translating or transliterating them, and names the words our
// clients (CA/CS firms) use, so "ITR filing" isn't heard as "IT archiving".
// The Hindi part is in Devanagari on purpose: an all-Latin hint made whisper
// write Hindi notes in Urdu script, even with -l hi.
const whisperPrompt = "हिंदी और English mix बातचीत, CA firm का client. Task assign, compliance, GST return, ITR filing, TDS, invoice, payment, PracticeStacks, portal, login, WhatsApp."

// one transcription at a time: whisper uses the whole GPU.
var transcribeSlot = make(chan struct{}, 1)

func clock(sec uint32) string { return fmt.Sprintf("%d:%02d", sec/60, sec%60) }

// mediaText is the stored line for a non-text message ("" for anything
// else), and the voice note or audio to transcribe, if any.
func mediaText(m *waE2E.Message) (string, *waE2E.AudioMessage) {
	label := func(kind, caption string) string {
		s := "[" + kind + "]"
		if c := strings.TrimSpace(caption); c != "" {
			s += " " + c
		}
		return s
	}
	switch {
	case m.GetAudioMessage() != nil:
		a := m.GetAudioMessage()
		kind := "audio"
		// a forwarded voice note loses the PTT flag but stays ogg/opus
		if a.GetPTT() || strings.Contains(a.GetMimetype(), "ogg") || strings.Contains(a.GetMimetype(), "opus") {
			kind = "voice note"
		}
		return label(kind+" "+clock(a.GetSeconds()), ""), a
	case m.GetImageMessage() != nil:
		return label("photo", m.GetImageMessage().GetCaption()), nil
	case m.GetVideoMessage() != nil:
		v := m.GetVideoMessage()
		return label("video "+clock(v.GetSeconds()), v.GetCaption()), nil
	case m.GetDocumentMessage() != nil:
		d := m.GetDocumentMessage()
		return label("document "+d.GetFileName(), d.GetCaption()), nil
	case m.GetDocumentWithCaptionMessage().GetMessage().GetDocumentMessage() != nil:
		d := m.GetDocumentWithCaptionMessage().GetMessage().GetDocumentMessage()
		return label("document "+d.GetFileName(), d.GetCaption()), nil
	case m.GetStickerMessage() != nil:
		return "[sticker]", nil
	case m.GetContactMessage() != nil:
		return label("contact", m.GetContactMessage().GetDisplayName()), nil
	case m.GetLocationMessage() != nil:
		return label("location", m.GetLocationMessage().GetName()), nil
	}
	return "", nil
}

// transcribeLater downloads a voice note and replaces its stored line with
// "[voice note 1:06] <what was said>". Runs in the background.
func (r *Runner) transcribeLater(cli *whatsmeow.Client, chat, id, line string, a *waE2E.AudioMessage) {
	go func() {
		transcribeSlot <- struct{}{}
		defer func() { <-transcribeSlot }()
		if r.Log != nil {
			transcribeLog = r.Log // one transcription at a time, so no race
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		var raw string
		text, err := func() (string, error) {
			data, err := cli.Download(ctx, a)
			if err != nil {
				return "", fmt.Errorf("download: %w", err)
			}
			dir := filepath.Join(Dir(), "media")
			_ = os.MkdirAll(dir, 0o700)
			f := filepath.Join(dir, strings.NewReplacer("/", "_", ":", "_").Replace(id)+".ogg")
			if err := os.WriteFile(f, data, 0o600); err != nil {
				return "", err
			}
			// Kept audioKeep, so `cs whatsapp transcribe` can redo it.
			cleanOldAudio()
			t, rw, err := TranscribeBoth(ctx, f)
			raw = rw
			return t, err
		}()
		if err != nil {
			updateRecord(chat, id, line+" (not transcribed: "+err.Error()+")")
			r.Log("whatsapp: voice note not transcribed: %v", err)
			r.voiceTranscribed(cli, id, "") // forget it: nothing to answer from
			return
		}
		updateRecord(chat, id, line+" "+text)
		setRecordRaw(chat, id, line+" "+raw, AudioFile(id))
		r.Log("whatsapp: transcribed a voice note (%d chars)", len([]rune(text)))
		r.voiceTranscribed(cli, id, text) // a linked chat: answer it now
	}()
}

func updateRecord(chat, id, text string) {
	msgMu.Lock()
	defer msgMu.Unlock()
	all := ReadMessages(chat)
	for i := range all {
		if all[i].ID == id {
			all[i].Text = text
			_ = writeJSON(messagesFile(chat), all)
			return
		}
	}
}

// whisperModel finds a multilingual whisper.cpp model, best first. Hindi,
// Marathi and English mixed in one note need large-v3-turbo: "small" gets
// Hindi words wrong and loops on long notes (docs/issue-log.md).
func whisperModel() string {
	home, _ := os.UserHomeDir()
	for _, p := range []string{
		os.Getenv("CS_WHISPER_MODEL"),
		filepath.Join(Dir(), turboModel),
		filepath.Join(Dir(), "ggml-large-v3-turbo.bin"),
		filepath.Join(Dir(), "ggml-small.bin"),
		filepath.Join(home, "Library/Application Support/GlitchRecord-dev/whisper/ggml-small.bin"),
		filepath.Join(home, "Library/Application Support/Recordly/whisper/ggml-small.bin"),
	} {
		if p == "" {
			continue
		}
		if st, err := os.Stat(p); err == nil && st.Size() > 0 {
			return p
		}
	}
	return ""
}

func tool(name string) string {
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	for _, d := range []string{"/opt/homebrew/bin", "/usr/local/bin"} {
		if p := filepath.Join(d, name); fileExists(p) {
			return p
		}
	}
	return ""
}

// localOnly marks a context whose text must not go to Cloudflare.
type localOnly struct{}

// Transcribe turns an audio file (WhatsApp .ogg/.opus, .m4a, .mp3, …) into
// text on this Mac. The language is detected per note. It takes any recording
// (cs transcribe), so its clean-up stays local: the user said yes to sending
// WhatsApp text to Cloudflare, not everything they record.
func Transcribe(ctx context.Context, audio string) (string, error) {
	text, _, err := TranscribeBoth(context.WithValue(ctx, localOnly{}, true), audio)
	return text, err
}

// TranscribeBoth returns the text to show and whisper's raw text before any
// clean-up. The raw text keeps slips and repeats the clean-up smooths away
// (glitchgrab #1053: a tester reading scripts aloud to find where she
// stumbles; two different readings came out word for word the same).
func TranscribeBoth(ctx context.Context, audio string) (string, string, error) {
	text, raw, err := transcribe(ctx, audio)
	return text, raw, err
}

func transcribe(ctx context.Context, audio string) (string, string, error) {
	ffmpeg, whisper, model := tool("ffmpeg"), tool("whisper-cli"), whisperModel()
	switch {
	case ffmpeg == "":
		return "", "", fmt.Errorf("ffmpeg missing (brew install ffmpeg)")
	case whisper == "":
		return "", "", fmt.Errorf("whisper-cli missing (brew install whisper-cpp)")
	case model == "":
		return "", "", fmt.Errorf("no whisper model: put %s (%s) in %s", turboModel, turboURL, Dir())
	}
	wav, err := os.CreateTemp("", "cs-voice-*.wav")
	if err != nil {
		return "", "", err
	}
	wav.Close()
	defer os.Remove(wav.Name())
	if out, err := exec.CommandContext(ctx, ffmpeg, "-y", "-loglevel", "error", "-i", audio, "-ar", "16000", "-ac", "1", wav.Name()).CombinedOutput(); err != nil {
		return "", "", fmt.Errorf("ffmpeg: %v %s", err, strings.TrimSpace(string(out)))
	}
	run := func(lang string) (string, error) {
		out, err := exec.CommandContext(ctx, whisper, "-m", model, "-l", lang, "--prompt", whisperPrompt, "-nt", "-np", "-f", wav.Name()).Output()
		if err != nil {
			return "", fmt.Errorf("whisper: %v", err)
		}
		return strings.Join(strings.Fields(string(out)), " "), nil
	}
	text, err := run("auto")
	if err != nil {
		return "", "", err
	}
	// Hindi and Urdu sound the same: whisper sometimes writes a Hindi note
	// in Urdu script. Our clients write Hindi, so ask again as Hindi.
	if mostlyUrdu(text) {
		if hi, err := run("hi"); err == nil && hi != "" {
			text = hi
		}
	}
	if text == "" {
		return "", "", fmt.Errorf("no speech heard")
	}
	// Forced (cs transcribe --sarvam): any language goes to Sarvam, the more
	// accurate text when whisper's is not good enough (user, 2026-12-15: a
	// Hindi/Marathi call recording). No key or a failure is an error, never
	// whisper's text passed off as Sarvam's.
	if os.Getenv("CS_SARVAM") == "force" {
		key := sarvamKey()
		if key == "" {
			return "", "", fmt.Errorf("--sarvam needs a Sarvam key: save it with  cs sarvam YOUR_KEY  (dashboard.sarvam.ai → API keys)")
		}
		s, err := sarvamTranscribe(ctx, ffmpeg, wav.Name(), key)
		if err != nil {
			return "", "", err
		}
		transcribeLog("whatsapp: transcribed by Sarvam on request (%s of audio, paid)", wavLength(wav.Name()))
		return s, text, nil
	}
	// Hindi: Sarvam's text (user's choice, paid); on any failure whisper's.
	if mostlyDevanagari(text) && os.Getenv("CS_SARVAM") != "off" {
		if key := sarvamKey(); key != "" {
			if s, err := sarvamTranscribe(ctx, ffmpeg, wav.Name(), key); err == nil {
				transcribeLog("whatsapp: Hindi voice note transcribed by Sarvam (%s of audio, paid)", wavLength(wav.Name()))
				return s, text, nil
			} else {
				transcribeLog("whatsapp: Sarvam failed, kept whisper's text: %v", err)
			}
		}
	}
	return cleanTranscript(ctx, text), text, nil
}

// transcribeLog goes to activity.log when the runner set it (Runner.Log).
var transcribeLog = func(format string, args ...any) {}

// cleanTranscript fixes words whisper misheard, e.g. "my tax is showing to
// them" in a note about tasks. With a Cloudflare login saved the text goes
// there and the local model stays unloaded; otherwise a local Ollama model
// does it. localOnly text never leaves this Mac. No model, a failure, or an
// answer that isn't a light correction → whisper's text as it was.
// Mostly-Devanagari notes are left alone: on 8 Hindi notes qwen2.5:7b broke
// correct words ("बंद" → "बनदर") and 14b fixed 4 words but broke 3
// ("देता है" → "देता हूँ", "common email" → "कमन इमेल").
func cleanTranscript(ctx context.Context, text string) string {
	if mostlyDevanagari(text) || os.Getenv("CS_TRANSCRIPT_CLEANUP") == "off" {
		return text
	}
	if CloudflareSet() && ctx.Value(localOnly{}) == nil {
		r, err := cloudflareChat(ctx, cleanupPrompt(text), 200+len([]rune(text)))
		if err != nil {
			transcribeLog("whatsapp: Cloudflare clean-up failed, kept whisper's text: %v", err)
			return text
		}
		return acceptCleanup(text, r.Text)
	}
	model := cleanupModel()
	if model == "" {
		return text
	}
	return cleanWith(ctx, model, text)
}

// cleanupModels, best first. On Rajan's 1:23 note 14b fixed all 6 "tax" →
// "task" (17s), 7b fixed 5 (12s). Runs in the background, so 14b's extra
// time costs nothing.
var cleanupModels = []string{"qwen2.5:14b", "qwen2.5:7b", "llama3.1:8b", "gemma2:9b"}

// cleanupModel: CS_CLEANUP_MODEL picks one (if Ollama has it), like
// CS_WHISPER_MODEL does for whisper; else the best of cleanupModels.
var cleanupModel = func() string {
	if m := os.Getenv("CS_CLEANUP_MODEL"); m != "" {
		if installedModel([]string{m}) != "" {
			return m
		}
	}
	return installedModel(cleanupModels)
}

func cleanupPrompt(text string) string {
	return "Below is an automatic transcript of a WhatsApp voice note from a client of PracticeStacks, " +
		"software for CA/CS/tax firms (tasks, assigning work to staff, compliance, GST, ITR, TDS, invoices, client portal). " +
		"It may be Hindi, English or both mixed, in Devanagari and Latin letters.\n" +
		"Fix only words the speech recogniser clearly misheard, using the meaning of the sentence " +
		"(for example \"tax\" where the speaker means \"task\", or a misspelled Hindi word). " +
		"Keep every sentence, the same language and script for each word, and the speaker's own grammar. " +
		"Do not translate, summarise, add or answer anything. Reply with the corrected transcript only.\n\n" +
		"Transcript:\n" + text + "\n\nCorrected transcript:"
}

// cleanWith runs one clean-up with the given Ollama model.
func cleanWith(ctx context.Context, model, text string) string {
	prompt := cleanupPrompt(text)
	body, _ := json.Marshal(map[string]any{"model": model, "prompt": prompt, "stream": false,
		"keep_alive": "10s", // 9 GB: give the memory back soon
		"options": map[string]any{"temperature": 0, "num_predict": 2 * len([]rune(text))}})
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ollamaURL, bytes.NewReader(body))
	if err != nil {
		return text
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return text
	}
	defer resp.Body.Close()
	var out struct {
		Response string `json:"response"`
	}
	if json.NewDecoder(resp.Body).Decode(&out) != nil {
		return text
	}
	return acceptCleanup(text, out.Response)
}

// mostlyUrdu: over a fifth of the letters are Arabic/Urdu script.
func mostlyUrdu(s string) bool {
	ur, all := 0, 0
	for _, r := range s {
		switch {
		case r >= 0x0600 && r <= 0x06FF:
			ur++
			all++
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= 0x0900 && r <= 0x097F:
			all++
		}
	}
	return all > 0 && ur*5 > all
}

// mostlyDevanagari: over a fifth of the letters are Hindi/Marathi script.
func mostlyDevanagari(s string) bool {
	dev, all := 0, 0
	for _, r := range s {
		switch {
		case r >= 0x0900 && r <= 0x097F:
			dev++
			all++
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z':
			all++
		}
	}
	return all > 0 && dev*5 > all
}

// acceptCleanup keeps the model's version only when it looks like the same
// transcript with a few words fixed: not empty, about the same length, and
// sharing most of its words. A summary, translation or chat reply fails it.
func acceptCleanup(orig, fixed string) string {
	fixed = strings.TrimSpace(fixed)
	fixed = strings.Trim(fixed, "\"“”")
	fixed = strings.Join(strings.Fields(fixed), " ")
	if fixed == "" {
		return orig
	}
	a, b := len([]rune(orig)), len([]rune(fixed))
	if b < a*8/10 || b > a*12/10+10 {
		return orig
	}
	words := map[string]bool{}
	for _, w := range strings.Fields(strings.ToLower(orig)) {
		words[strings.Trim(w, ".,?!।")] = true
	}
	same, all := 0, 0
	for _, w := range strings.Fields(strings.ToLower(fixed)) {
		all++
		if words[strings.Trim(w, ".,?!।")] {
			same++
		}
	}
	if all == 0 || same*10 < all*7 {
		return orig
	}
	return fixed
}

// hasTranscript: a history copy of a note already transcribed live keeps
// its text instead of being transcribed again.
func hasTranscript(chat, id string) bool {
	for _, x := range ReadMessages(chat) {
		if x.ID == id {
			return !strings.HasSuffix(x.Text, "(transcribing…)") && !strings.Contains(x.Text, "(not transcribed")
		}
	}
	return false
}

// wavLength is a 16 kHz mono 16-bit wav's length as "1:06".
func wavLength(path string) string {
	st, err := os.Stat(path)
	if err != nil {
		return "?"
	}
	return clock(uint32((st.Size() - 44) / 32000))
}

// VoiceSetup says how voice notes are turned into text right now, for
// `cs whatsapp status`.
func VoiceSetup() string {
	m := whisperModel()
	if m == "" || tool("whisper-cli") == "" || tool("ffmpeg") == "" {
		return "voice notes: not transcribed (needs ffmpeg, whisper-cpp and " + turboModel + " in " + Dir() + ")"
	}
	s := "voice notes: whisper " + strings.TrimSuffix(strings.TrimPrefix(filepath.Base(m), "ggml-"), ".bin")
	if os.Getenv("CS_TRANSCRIPT_CLEANUP") != "off" {
		if CloudflareSet() {
			s += " · English cleaned by Cloudflare (free, the text leaves this Mac)"
		} else if c := cleanupModel(); c != "" {
			s += " · English cleaned by " + c + " (local)"
		}
	}
	switch {
	case os.Getenv("CS_SARVAM") == "off":
		s += " · Sarvam off (CS_SARVAM=off)"
	case sarvamKey() != "":
		s += " · Hindi by Sarvam (paid, audio leaves this Mac)"
	default:
		s += " · Sarvam off: no key (cs sarvam <key>)"
	}
	return s
}

// audioKeep: how long voice-note audio stays on this Mac.
const audioKeep = 3 * 24 * time.Hour

// AudioFile is where a voice note's audio is kept ("" when it's gone).
func AudioFile(id string) string {
	f := filepath.Join(Dir(), "media", strings.NewReplacer("/", "_", ":", "_").Replace(id)+".ogg")
	if _, err := os.Stat(f); err != nil {
		return ""
	}
	return f
}

func cleanOldAudio() {
	dir := filepath.Join(Dir(), "media")
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > audioKeep {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

func setRecordRaw(chat, id, raw, audio string) {
	msgMu.Lock()
	defer msgMu.Unlock()
	all := ReadMessages(chat)
	for i := range all {
		if all[i].ID == id {
			all[i].RawText, all[i].Audio = raw, audio
			_ = writeJSON(messagesFile(chat), all)
			return
		}
	}
}
