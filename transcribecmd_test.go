package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestDownloadMedia(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/note.opus":
			w.Header().Set("Content-Type", "audio/ogg")
			w.Write([]byte("OggS fake audio"))
		case "/login":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write([]byte("<html>sign in</html>"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	f, err := downloadMedia(srv.URL + "/note.opus?token=x")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(f)
	if b, _ := os.ReadFile(f); string(b) != "OggS fake audio" || !strings.HasSuffix(f, ".opus") {
		t.Errorf("got %q in %s", b, f)
	}
	if _, err := downloadMedia(srv.URL + "/login"); err == nil || !strings.Contains(err.Error(), "web page") {
		t.Errorf("login page: err = %v", err)
	}
	if _, err := downloadMedia(srv.URL + "/gone.mp4"); err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("missing: err = %v", err)
	}
}
