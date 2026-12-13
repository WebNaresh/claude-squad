package whatsapp

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestSarvamTranscribeChunksInOrder(t *testing.T) {
	ffmpeg := tool("ffmpeg")
	if ffmpeg == "" {
		t.Skip("ffmpeg missing")
	}
	wav := filepath.Join(t.TempDir(), "note.wav")
	// 60s of tone → three 25s-or-less pieces.
	if out, err := exec.Command(ffmpeg, "-loglevel", "error", "-f", "lavfi", "-i", "sine=f=440:d=60",
		"-ar", "16000", "-ac", "1", wav).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v %s", err, out)
	}
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("api-subscription-key") != "k1" {
			http.Error(w, "bad key", http.StatusForbidden)
			return
		}
		if r.FormValue("model") != "saarika:v2.5" {
			http.Error(w, "bad model", http.StatusBadRequest)
			return
		}
		n := atomic.AddInt32(&calls, 1)
		fmt.Fprintf(w, `{"transcript":"भाग %d "}`, n)
	}))
	defer srv.Close()
	old := sarvamURL
	sarvamURL = srv.URL
	defer func() { sarvamURL = old }()

	got, err := sarvamTranscribe(context.Background(), ffmpeg, wav, "k1")
	if err != nil {
		t.Fatal(err)
	}
	if got != "भाग 1 भाग 2 भाग 3" {
		t.Errorf("got %q", got)
	}

	if _, err := sarvamTranscribe(context.Background(), ffmpeg, wav, "wrong"); err == nil || !strings.Contains(err.Error(), "403") {
		t.Errorf("bad key: err = %v, want a 403 error so whisper's text is kept", err)
	}
}

func TestSarvamKeyFromEnv(t *testing.T) {
	t.Setenv("SARVAM_API_KEY", "  envkey \n")
	if k := sarvamKey(); k != "envkey" {
		t.Errorf("sarvamKey = %q", k)
	}
}
