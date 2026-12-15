package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"claude-squad/session/whatsapp"

	"github.com/spf13/cobra"
)

// `cs transcribe` turns any audio or video file into text with the same
// pipeline as WhatsApp voice notes: whisper large-v3-turbo on this Mac
// (free), English cleaned by a local Ollama model, a mostly-Hindi file sent
// to Sarvam only when a key is set. Every Claude session uses it for
// transcription (rule in ~/.claude/CLAUDE.md, doc
// ~/.claude/docs/transcription.md), so nobody pays for a transcription
// service or hand-rolls ffmpeg + whisper.
var transcribeCmd = &cobra.Command{
	Use:   "transcribe <audio or video file or URL>...",
	Short: "Turn audio or video into text on this Mac (free; Hindi, English, Hinglish)",
	Long: "Any file ffmpeg reads: WhatsApp .opus/.ogg voice notes, .m4a, .mp3, .wav, .mp4/.mov screen recordings.\n" +
		"Whisper large-v3-turbo runs on this Mac; English is cleaned by a local Ollama model; a mostly-Hindi file goes to Sarvam only\n" +
		"when a Sarvam key is set (paid). `cs whatsapp status` shows which is on. Several files: each gets a \"== name\" header.\n" +
		"A public http(s) link is downloaded first (up to 1 GB); a private GitHub attachment: download it with gh or curl, then pass the file.\n" +
		"--sarvam: send it to Sarvam whatever the language (Hindi, Marathi, Hinglish, English): the more accurate text when whisper's is not\n" +
		"good enough (paid, the audio leaves this Mac; needs a key: cs sarvam <key>).",
	Args:         cobra.MinimumNArgs(1),
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		if transcribeSarvam {
			os.Setenv("CS_SARVAM", "force")
		}
		fmt.Fprintln(os.Stderr, whatsapp.VoiceSetup())
		failed := 0
		for _, f := range args {
			if len(args) > 1 {
				fmt.Printf("== %s\n", filepath.Base(f))
			}
			if strings.HasPrefix(f, "http://") || strings.HasPrefix(f, "https://") {
				local, err := downloadMedia(f)
				if err != nil {
					fmt.Fprintf(os.Stderr, "%s: %v\n", f, err)
					failed++
					continue
				}
				defer os.Remove(local)
				f = local
			}
			if _, err := os.Stat(f); err != nil {
				fmt.Fprintf(os.Stderr, "%s: %v\n", f, err)
				failed++
				continue
			}
			start := time.Now()
			ctx, cancel := context.WithTimeout(context.Background(), time.Hour)
			text, err := whatsapp.Transcribe(ctx, f)
			cancel()
			if err != nil {
				fmt.Fprintf(os.Stderr, "%s: %v\n", f, err)
				failed++
				continue
			}
			fmt.Println(text)
			fmt.Fprintf(os.Stderr, "(%s in %.0fs)\n", filepath.Base(f), time.Since(start).Seconds())
		}
		if failed > 0 {
			return fmt.Errorf("%d of %d file(s) not transcribed", failed, len(args))
		}
		return nil
	},
}

var transcribeSarvam bool

func init() {
	transcribeCmd.Flags().BoolVar(&transcribeSarvam, "sarvam", false, "send to Sarvam whatever the language (more accurate, paid; needs the key)")
	rootCmd.AddCommand(transcribeCmd)
}

// downloadMedia saves a public audio/video link to a temp file. A web page
// (a private link's login page) is refused, so it fails clearly instead of
// handing ffmpeg HTML.
func downloadMedia(url string) (string, error) {
	c := http.Client{Timeout: 10 * time.Minute}
	resp, err := c.Get(url)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download: %s (private link? download it with gh or curl, then pass the file)", resp.Status)
	}
	if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") {
		return "", fmt.Errorf("download: got a web page, not audio/video (private link? download it with gh or curl, then pass the file)")
	}
	f, err := os.CreateTemp("", "cs-transcribe-*"+filepath.Ext(strings.SplitN(url, "?", 2)[0]))
	if err != nil {
		return "", err
	}
	defer f.Close()
	n, err := io.Copy(f, io.LimitReader(resp.Body, 1<<30+1))
	if err == nil && n > 1<<30 {
		err = fmt.Errorf("download: over 1 GB")
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}
