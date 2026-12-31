package whatsapp

// Cloudflare Workers AI: open models run by Cloudflare instead of a 9 GB
// model in this Mac's memory (user, 2026-12-26: "go for free model online
// instead of local because it is hurting my laptop"). Free: 10,000 neurons
// a day, back at 00:00 UTC. Cloudflare does not train on or keep the text.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptrace"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var cloudflareURL = "https://api.cloudflare.com/client/v4/accounts/%s/ai/v1/chat/completions"

// CloudflareModel answers unless CS_CLOUDFLARE_MODEL names another. On 24
// made-up client messages (2026-12-26) gemma labelled 24 right in about 1s
// each; gpt-oss-120b 23, up to 25s, at 4 times the neurons.
const CloudflareModel = "@cf/google/gemma-4-26b-a4b-it"

func cloudflareModel() string {
	if m := strings.TrimSpace(os.Getenv("CS_CLOUDFLARE_MODEL")); m != "" {
		return m
	}
	return CloudflareModel
}

// cloudflareLogin is the account and its API token.
type cloudflareLogin struct {
	Account string `json:"account"`
	Token   string `json:"token"`
}

// CloudflareKeyPath: where `cs cloudflare login` saves both (never in a repo).
func CloudflareKeyPath() string { return filepath.Join(Dir(), "cloudflare-key") }

func readCloudflare() (cloudflareLogin, bool) {
	var l cloudflareLogin
	b, err := os.ReadFile(CloudflareKeyPath())
	if err != nil || json.Unmarshal(b, &l) != nil {
		return cloudflareLogin{}, false
	}
	return l, l.Account != "" && l.Token != ""
}

// CloudflareSet says whether an account and token are saved.
func CloudflareSet() bool { _, ok := readCloudflare(); return ok }

// errCloudflareUsedUp: today's free allowance is gone (HTTP 429, code 3036).
var errCloudflareUsedUp = errors.New("Cloudflare's free allowance for today is used up")

// cloudflareFree is the free allowance in neurons a day.
const cloudflareFree = 10000

// cloudflareUse is one UTC day's use. It is a file because the issue runner
// and the cs commands are separate programs sharing one allowance.
type cloudflareUse struct {
	Account string  `json:"account"`
	Day     string  `json:"day"`
	Calls   int     `json:"calls"`
	Neurons float64 `json:"neurons"`
	UsedUp  bool    `json:"usedUp"`
	Failed  string  `json:"failed,omitempty"` // the last call's error, "" once one works
}

var cloudflareUseMu sync.Mutex

func cloudflareUsePath() string { return filepath.Join(Dir(), "cloudflare-use.json") }

// readCloudflareUse is today's use for this account (zero on a new day or
// another account).
func readCloudflareUse(account string) cloudflareUse {
	day := time.Now().UTC().Format("2006-01-02")
	var u cloudflareUse
	b, err := os.ReadFile(cloudflareUsePath())
	if err != nil || json.Unmarshal(b, &u) != nil || u.Day != day || u.Account != account {
		return cloudflareUse{Account: account, Day: day}
	}
	return u
}

func noteCloudflareUse(account string, r cloudflareReply, err error) {
	cloudflareUseMu.Lock()
	defer cloudflareUseMu.Unlock()
	u := readCloudflareUse(account)
	u.Calls++
	u.Failed = ""
	if err != nil {
		u.Failed = time.Now().Format("15:04") + " " + err.Error()
	}
	u.Neurons += r.Neurons
	u.UsedUp = u.UsedUp || errors.Is(err, errCloudflareUsedUp)
	b, _ := json.Marshal(u)
	_ = os.WriteFile(cloudflareUsePath(), b, 0o600)
}

// CloudflareUsage is today's use in words, for `cs cloudflare`.
func CloudflareUsage() string {
	l, ok := readCloudflare()
	if !ok {
		return ""
	}
	u := readCloudflareUse(l.Account)
	back := cloudflareReset(time.Now()).Local().Format("02 Jan 15:04")
	if u.UsedUp {
		return "free limit used up for today; back " + back
	}
	s := fmt.Sprintf("today: %d question(s) from cs, about %.0f of %d free neurons used; resets %s", u.Calls, u.Neurons, cloudflareFree, back)
	if u.Failed != "" {
		s += "\n  ⚠ the last call failed, so Claude is answering: " + u.Failed + "\n    if it keeps failing: cs cloudflare login"
	}
	return s
}

// TryCloudflare asks one question, so you can see it work and what it costs.
func TryCloudflare(ctx context.Context, question string) (string, error) {
	start := time.Now()
	r, err := cloudflareChat(ctx, question, 1000)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s\n\n(%s, %.1fs, %d tokens in, %d out, about %.0f neurons)", r.Text, cloudflareModel(),
		time.Since(start).Seconds(), r.TokensIn, r.TokensOut, r.Neurons), nil
}

// cloudflareReset is the next 00:00 UTC (05:30 IST).
func cloudflareReset(now time.Time) time.Time {
	return now.UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)
}

// cloudflareReply is an answer and what it cost.
type cloudflareReply struct {
	Neurons             float64
	Text                string
	TokensIn, TokensOut int
}

// cloudflareChat asks the saved account. After the daily allowance runs out
// it stops calling until the reset.
func cloudflareChat(ctx context.Context, prompt string, maxTokens int) (cloudflareReply, error) {
	l, ok := readCloudflare()
	if !ok {
		return cloudflareReply{}, fmt.Errorf("no Cloudflare login saved")
	}
	if readCloudflareUse(l.Account).UsedUp {
		return cloudflareReply{}, errCloudflareUsedUp
	}
	r, err := cloudflareAskTwice(ctx, l, cloudflareModel(), prompt, maxTokens)
	noteCloudflareUse(l.Account, r, err)
	return r, err
}

// cloudflareSilent: with no answer after this long, ask again on a new
// connection. A normal answer takes about 1s.
var cloudflareSilent = 6 * time.Second

// cloudflareTransport is separate from http.DefaultTransport so that its
// connections can be left behind without touching anyone else's.
var cloudflareTransport = func() *http.Transport {
	return http.DefaultTransport.(*http.Transport).Clone()
}

var cloudflareHTTP atomic.Pointer[http.Client]

func cloudflareClient() *http.Client {
	if c := cloudflareHTTP.Load(); c != nil {
		return c
	}
	cloudflareHTTP.CompareAndSwap(nil, &http.Client{Transport: cloudflareTransport()})
	return cloudflareHTTP.Load()
}

// cloudflareAskTwice asks once more on a new connection when the first try is
// silent: on 2026-12-29 two calls timed out on good Wi-Fi while Sonnet, a
// separate program, answered in 7-10s. The first try keeps running, since a
// long answer can take over 6s; the first good answer wins. The caller's ctx
// limits both.
func cloudflareAskTwice(ctx context.Context, l cloudflareLogin, model, prompt string, maxTokens int) (cloudflareReply, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel() // stops the slower try
	type result struct {
		r     cloudflareReply
		err   error
		retry bool
	}
	done := make(chan result, 2)
	var reused atomic.Bool // was the first try sent on an old connection?
	first := cloudflareClient()
	ask := func(ctx context.Context, c *http.Client, retry bool) {
		r, err := cloudflareAsk(ctx, c, l, model, prompt, maxTokens)
		done <- result{r, err, retry}
	}
	go ask(httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GotConn: func(i httptrace.GotConnInfo) { reused.Store(i.Reused) },
	}), first, false)

	silent := time.NewTimer(cloudflareSilent)
	defer silent.Stop()
	running, retried := 1, false
	for {
		select {
		case <-silent.C:
			conn := "a new connection"
			if reused.Load() {
				conn = "an old connection"
			}
			feed("   Cloudflare silent for %s on %s, asking again on a new one", cloudflareSilent, conn)
			// Later calls leave the old connection too.
			cloudflareHTTP.CompareAndSwap(first, &http.Client{Transport: cloudflareTransport()})
			running, retried = running+1, true
			go ask(ctx, cloudflareClient(), true)
		case x := <-done:
			running--
			if x.err == nil && retried {
				which := "first"
				if x.retry {
					which = "second"
				}
				feed("   Cloudflare's %s try answered", which)
			}
			if x.err == nil || running == 0 || errors.Is(x.err, errCloudflareUsedUp) {
				return x.r, x.err
			}
		}
	}
}

func cloudflareAsk(ctx context.Context, c *http.Client, l cloudflareLogin, model, prompt string, maxTokens int) (cloudflareReply, error) {
	ask := map[string]any{
		"model":       model,
		"messages":    []map[string]string{{"role": "user", "content": prompt}},
		"temperature": 0.1,
		"max_tokens":  maxTokens,
	}
	// Thinking counts in max_tokens: left on, gemma used up 200 tokens
	// thinking and answered nothing (2026-12-26).
	if strings.Contains(model, "gpt-oss") {
		ask["reasoning_effort"] = "low"
	} else {
		ask["chat_template_kwargs"] = map[string]any{"enable_thinking": false}
	}
	body, _ := json.Marshal(ask)
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf(cloudflareURL, l.Account), bytes.NewReader(body))
	if err != nil {
		return cloudflareReply{}, err
	}
	req.Header.Set("Authorization", "Bearer "+l.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.Do(req)
	if err != nil {
		return cloudflareReply{}, fmt.Errorf("cloudflare: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == http.StatusTooManyRequests && cloudflareUsedUpRe.Match(raw) {
			return cloudflareReply{}, errCloudflareUsedUp
		}
		return cloudflareReply{}, fmt.Errorf("cloudflare %d: %s", resp.StatusCode, clip(strings.TrimSpace(string(raw)), 160))
	}
	var out struct {
		Choices []struct {
			Finish  string `json:"finish_reason"`
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			In      int     `json:"prompt_tokens"`
			Out     int     `json:"completion_tokens"`
			Neurons float64 `json:"neurons"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return cloudflareReply{}, fmt.Errorf("cloudflare: %v", err)
	}
	r := cloudflareReply{TokensIn: out.Usage.In, TokensOut: out.Usage.Out, Neurons: out.Usage.Neurons}
	if len(out.Choices) > 0 {
		r.Text = strings.TrimSpace(out.Choices[0].Message.Content)
	}
	if r.Text == "" {
		return r, fmt.Errorf("cloudflare: empty answer")
	}
	if out.Choices[0].Finish == "length" { // never send a client half a reply
		return r, fmt.Errorf("cloudflare: the answer was cut off")
	}
	return r, nil
}

var cloudflareUsedUpRe = regexp.MustCompile(`"code":\s*3036\b`)

var cloudflareAccountRe = regexp.MustCompile(`^[0-9a-f]{32}$`)

// SaveCloudflare checks the login with one tiny question, then saves it
// readable only by you. A login Cloudflare refuses is never saved.
func SaveCloudflare(ctx context.Context, account, token string) error {
	l := cloudflareLogin{Account: strings.ToLower(strings.TrimSpace(account)), Token: strings.TrimSpace(token)}
	if !cloudflareAccountRe.MatchString(l.Account) {
		return fmt.Errorf("that isn't an Account ID: it is 32 letters and numbers, shown on the Workers AI page under Use REST API")
	}
	if l.Token == "" || strings.ContainsAny(l.Token, " \n\t") {
		return fmt.Errorf("that doesn't look like an API token: copy it again from Cloudflare")
	}
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		return err
	}
	_, err := cloudflareAskTwice(ctx, l, cloudflareModel(), "Reply with the word OK.", 200)
	switch {
	case err == nil, errors.Is(err, errCloudflareUsedUp), strings.HasSuffix(fmt.Sprint(err), "empty answer"):
		// the login works
	case regexp.MustCompile(`^cloudflare 40[0134]:`).MatchString(err.Error()):
		return fmt.Errorf("Cloudflare refused this login, nothing saved. Check the Account ID, and that the token has Workers AI Read and Edit (%v)", err)
	default:
		return fmt.Errorf("could not check the login with Cloudflare, nothing saved: %v", err)
	}
	b, _ := json.Marshal(l)
	return os.WriteFile(CloudflareKeyPath(), b, 0o600)
}
