package whatsapp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const testAccount = "0123456789abcdef0123456789abcdef"

func fakeCloudflare(t *testing.T, status int, body string) *int {
	t.Helper()
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	calls := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("Authorization") != "Bearer tok" || !strings.Contains(r.URL.Path, testAccount) {
			t.Errorf("wrong login sent: %s", r.URL.Path)
		}
		w.WriteHeader(status)
		w.Write([]byte(body))
	}))
	old := cloudflareURL
	cloudflareURL = s.URL + "/%s"
	t.Cleanup(func() {
		s.Close()
		cloudflareURL = old
	})
	return &calls
}

func TestCloudflareSavesOnlyAWorkingLogin(t *testing.T) {
	fakeCloudflare(t, 401, `{"errors":[{"code":10000}]}`)
	if err := SaveCloudflare(context.Background(), testAccount, "tok"); err == nil || CloudflareSet() {
		t.Fatalf("a refused login was saved (err %v)", err)
	}
	fakeCloudflare(t, 200, `{"choices":[{"message":{"content":"OK"}}],"usage":{"prompt_tokens":9,"completion_tokens":2}}`)
	if err := SaveCloudflare(context.Background(), " "+strings.ToUpper(testAccount)+"\n", "tok\n"); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(CloudflareKeyPath()); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("login file: %v %v", st, err)
	}
	r, err := cloudflareChat(context.Background(), "hi", 50)
	if err != nil || r.Text != "OK" || r.TokensIn != 9 {
		t.Fatalf("got %+v %v", r, err)
	}
	if u := CloudflareUsage(); !strings.Contains(u, "1 question(s)") {
		t.Fatalf("usage: %s", u)
	}
}

func TestCloudflareStopsAskingOnceUsedUp(t *testing.T) {
	calls := fakeCloudflare(t, 429, `{"errors":[{"code":3036,"message":"used up"}]}`)
	if err := SaveCloudflare(context.Background(), testAccount, "tok"); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if _, err := cloudflareChat(context.Background(), "hi", 50); !errors.Is(err, errCloudflareUsedUp) {
			t.Fatalf("got %v", err)
		}
	}
	if *calls != 2 { // the check while saving, then one real question
		t.Fatalf("asked %d times", *calls)
	}
	if u := CloudflareUsage(); !strings.Contains(u, "used up") {
		t.Fatalf("usage: %s", u)
	}
}

func TestCloudflareResetIsMidnightUTC(t *testing.T) {
	ist := time.FixedZone("IST", 19800)
	got := cloudflareReset(time.Date(2026, 12, 27, 4, 0, 0, 0, ist))
	if want := time.Date(2026, 12, 27, 5, 30, 0, 0, ist); !got.Equal(want) {
		t.Fatalf("got %v want %v", got.In(ist), want)
	}
}

// With a login saved, the local model is never asked: not on success, not
// when Cloudflare fails (it takes 9 GB of memory).
func TestCloudflareReplacesTheLocalModel(t *testing.T) {
	ollama := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ollama++
		w.Write([]byte(`{"models":[{"name":"qwen2.5:14b"}]}`))
	}))
	defer s.Close()
	old := ollamaURL
	ollamaURL = s.URL + "/api/generate"
	defer func() { ollamaURL = old }()
	project := t.TempDir()
	doc := filepath.Join(project, SupportDoc)
	os.MkdirAll(filepath.Dir(doc), 0o755)
	os.WriteFile(doc, []byte("Add a client: Clients → + Add Client"), 0o644)
	d := Draft{Project: project, JID: "1", Message: "client kaise add kare"}
	note := "I assigned the tax to my staff and the tax is not showing to them"
	for _, c := range []struct {
		status int
		answer string
		usable bool
		clean  string
	}{
		{200, "ANSWER\\nREPLY: Clients → + Add Client\\nVERDICT: OK", true, note},
		{200, "ANSWER\\nREPLY: Settings → New Client\\nVERDICT: WRONG no such menu", false, note},
		{200, "ANSWER\\nREPLY: see https://evil.example/x\\nVERDICT: OK", false, note},
		{200, "DRAFT", false, note},
		{200, strings.ReplaceAll(note, "tax", "task"), false, strings.ReplaceAll(note, "tax", "task")},
		{500, "", false, note},
	} {
		fakeCloudflare(t, c.status, `{"choices":[{"message":{"content":"`+c.answer+`"}}],"usage":{"neurons":16}}`)
		os.MkdirAll(Dir(), 0o700)
		os.WriteFile(CloudflareKeyPath(), []byte(`{"account":"`+testAccount+`","token":"tok"}`), 0o600)
		if _, ok := quickReply(d); ok != c.usable {
			t.Errorf("%d %q: usable %v", c.status, c.answer, ok)
		}
		if got := cleanTranscript(context.Background(), note); got != c.clean {
			t.Errorf("%d: cleaned to %q", c.status, got)
		}
	}
	if ollama != 0 {
		t.Fatalf("the local model was asked %d times", ollama)
	}
	calls := fakeCloudflare(t, 200, `{}`)
	os.MkdirAll(Dir(), 0o700)
	os.WriteFile(CloudflareKeyPath(), []byte(`{"account":"`+testAccount+`","token":"tok"}`), 0o600)
	cleanTranscript(context.WithValue(context.Background(), localOnly{}, true), note)
	if *calls != 0 {
		t.Fatal("a local-only recording was sent to Cloudflare")
	}
}

func TestCloudflareFailureShowsAndHalfReplyIsNotSent(t *testing.T) {
	login := func() {
		os.MkdirAll(Dir(), 0o700)
		os.WriteFile(CloudflareKeyPath(), []byte(`{"account":"`+testAccount+`","token":"tok"}`), 0o600)
	}
	fakeCloudflare(t, 401, `{"errors":[{"code":10000}]}`)
	login()
	cloudflareChat(context.Background(), "hi", 50)
	if u := CloudflareUsage(); !strings.Contains(u, "Claude is answering") {
		t.Errorf("a dead login isn't shown: %s", u)
	}
	fakeCloudflare(t, 429, `{"errors":[{"code":3040}],"ray":"a3036b"}`)
	login()
	if _, err := cloudflareChat(context.Background(), "hi", 50); err == nil || errors.Is(err, errCloudflareUsedUp) {
		t.Errorf("busy was taken for used up: %v", err)
	}
	fakeCloudflare(t, 200, `{"choices":[{"finish_reason":"length","message":{"content":"ANSWER REPLY: 1. Open"}}]}`)
	login()
	if _, err := cloudflareChat(context.Background(), "hi", 50); err == nil {
		t.Error("half a reply was accepted")
	}
}

// A trial ("dry") sends nothing at all, not even a 👍.
func TestDryRunSendsNoReaction(t *testing.T) {
	t.Setenv("CLAUDE_SQUAD_HOME", t.TempDir())
	os.MkdirAll(Dir(), 0o700)
	sent := 0
	old := reactTo
	reactTo = func(Draft, string) error { sent++; return nil }
	defer func() { reactTo = old }()
	r := &Runner{Log: func(string, ...any) {}}
	for mode, want := range map[string]int{"dry": 0, "on": 1} {
		sent = 0
		_ = SetAutoMode(mode)
		d := Draft{ID: mode, JID: "919000000001@s.whatsapp.net", Key: "919000000001@s.whatsapp.net", Message: "ok", At: time.Now(), State: "writing"}
		_ = SetLink(Link{JID: d.JID, Name: "Test", Project: t.TempDir(), Mode: "auto"})
		addDraft(d)
		r.decide(d, replyPlan{Kind: "REACT", Text: "👍"})
		if sent != want {
			t.Errorf("%s: %d reactions sent, want %d", mode, sent, want)
		}
	}
}
