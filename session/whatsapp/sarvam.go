package whatsapp

// Hindi voice notes go to Sarvam (saarika:v2.5) for their text: on real
// notes it got every Hindi word right where whisper and the local clean-up
// models misheard or broke words (docs/issue-log.md). The user chose this
// for Hindi only: it is paid per minute and the audio leaves the Mac, so
// English notes stay on whisper + the local clean-up.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

var sarvamURL = "https://api.sarvam.ai/speech-to-text"

// sarvamChunk: Sarvam's REST call takes about 30s of audio at most.
const sarvamChunk = "25"

// sarvamKey is SARVAM_API_KEY, else the key saved in sarvam-key next to
// the WhatsApp data (never in the repo). "" = Sarvam off.
func sarvamKey() string {
	if k := strings.TrimSpace(os.Getenv("SARVAM_API_KEY")); k != "" {
		return k
	}
	b, err := os.ReadFile(filepath.Join(Dir(), "sarvam-key"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// sarvamTranscribe sends a 16 kHz mono wav to Sarvam in 25s pieces and
// joins the text. Any failure returns an error, and the caller keeps
// whisper's text.
func sarvamTranscribe(ctx context.Context, ffmpeg, wav, key string) (string, error) {
	dir, err := os.MkdirTemp("", "cs-sarvam-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	if out, err := exec.CommandContext(ctx, ffmpeg, "-loglevel", "error", "-i", wav, "-f", "segment",
		"-segment_time", sarvamChunk, "-c", "copy", filepath.Join(dir, "c%03d.wav")).CombinedOutput(); err != nil {
		return "", fmt.Errorf("ffmpeg split: %v %s", err, strings.TrimSpace(string(out)))
	}
	parts, _ := filepath.Glob(filepath.Join(dir, "c*.wav"))
	sort.Strings(parts)
	if len(parts) == 0 {
		return "", fmt.Errorf("ffmpeg split: no audio")
	}
	var texts []string
	for _, p := range parts {
		t, err := sarvamPart(ctx, p, key)
		if err != nil {
			return "", err
		}
		if t != "" {
			texts = append(texts, t)
		}
	}
	text := strings.Join(strings.Fields(strings.Join(texts, " ")), " ")
	if text == "" {
		return "", fmt.Errorf("sarvam: no speech heard")
	}
	return text, nil
}

func sarvamPart(ctx context.Context, file, key string) (string, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return "", err
	}
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	fw, err := w.CreateFormFile("file", "voice.wav")
	if err != nil {
		return "", err
	}
	fw.Write(data)
	w.WriteField("model", "saarika:v2.5")
	w.WriteField("language_code", "unknown") // detect: Hindi, Marathi, English…
	w.Close()
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sarvamURL, &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("api-subscription-key", key)
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("sarvam: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		msg := strings.TrimSpace(string(raw))
		if len(msg) > 160 {
			msg = msg[:160]
		}
		return "", fmt.Errorf("sarvam %d: %s", resp.StatusCode, msg)
	}
	var out struct {
		Transcript string `json:"transcript"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("sarvam: %v", err)
	}
	return strings.TrimSpace(out.Transcript), nil
}

// SarvamKeyPath: where `cs sarvam <key>` saves the key (never in a repo).
func SarvamKeyPath() string { return filepath.Join(Dir(), "sarvam-key") }

// SarvamKeySet says whether a key is set, and from where.
func SarvamKeySet() (bool, string) {
	if strings.TrimSpace(os.Getenv("SARVAM_API_KEY")) != "" {
		return true, "SARVAM_API_KEY"
	}
	if sarvamKey() != "" {
		return true, SarvamKeyPath()
	}
	return false, ""
}

// SaveSarvamKey checks the key with Sarvam (one second of silence: no
// speech, so nothing worth billing), then saves it readable only by you.
// A key Sarvam refuses is never saved.
func SaveSarvamKey(ctx context.Context, key string) error {
	key = strings.TrimSpace(key)
	if key == "" || strings.ContainsAny(key, " \n\t") {
		return fmt.Errorf("that doesn't look like a key: copy it from dashboard.sarvam.ai → API keys")
	}
	if err := checkSarvamKey(ctx, key); err != nil {
		return err
	}
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		return err
	}
	return os.WriteFile(SarvamKeyPath(), []byte(key), 0o600)
}

var checkSarvamKey = func(ctx context.Context, key string) error {
	f, err := os.CreateTemp("", "cs-sarvam-check-*.wav")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	f.Write(silentWav(16000))
	f.Close()
	_, err = sarvamPart(ctx, f.Name(), key)
	if err != nil && (strings.Contains(err.Error(), "sarvam 401") || strings.Contains(err.Error(), "sarvam 403")) {
		return fmt.Errorf("Sarvam refused this key: check you copied all of it (dashboard.sarvam.ai → API keys)")
	}
	if err != nil && !strings.Contains(err.Error(), "sarvam 4") {
		return fmt.Errorf("could not reach Sarvam to check the key: %v", err)
	}
	return nil // accepted (a 400 for silence still means the key works)
}

// silentWav: one second of 16 kHz mono 16-bit silence.
func silentWav(samples int) []byte {
	data := samples * 2
	b := make([]byte, 44+data)
	copy(b, "RIFF")
	le32(b[4:], uint32(36+data))
	copy(b[8:], "WAVEfmt ")
	le32(b[16:], 16)
	b[20], b[22] = 1, 1 // PCM, mono
	le32(b[24:], 16000)
	le32(b[28:], 32000)
	b[32], b[34] = 2, 16
	copy(b[36:], "data")
	le32(b[40:], uint32(data))
	return b
}

func le32(b []byte, v uint32) { b[0], b[1], b[2], b[3] = byte(v), byte(v>>8), byte(v>>16), byte(v>>24) }
