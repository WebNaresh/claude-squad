package remote

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// shortHome: a unix socket path may be 104 bytes, and t.TempDir is long.
func shortHome(t *testing.T) string {
	dir, err := os.MkdirTemp("/tmp", "csr")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	t.Setenv("CLAUDE_SQUAD_HOME", dir)
	return dir
}

func TestAgentCarriesRequests(t *testing.T) {
	home := shortHome(t)
	if Connected() {
		t.Fatal("connected with no agent")
	}
	if _, handled, _ := Ask("q", ""); handled {
		t.Fatal("handled with no agent")
	}
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	ended := make(chan error, 1)
	go func() { ended <- Agent(inR, outW) }()
	go func() { // the other Mac
		sc := bufio.NewScanner(outR)
		enc := json.NewEncoder(inW)
		for sc.Scan() {
			var q request
			_ = json.Unmarshal(sc.Bytes(), &q)
			_ = enc.Encode(reply{ID: q.ID, Got: true})
			switch q.Op {
			case opAsk:
				_ = enc.Encode(reply{ID: q.ID, Text: "re: " + q.Title})
			case opURL:
				_ = enc.Encode(reply{ID: q.ID, Err: "no browser"})
			}
		}
	}()
	for i := 0; !Connected(); i++ {
		if i > 100 {
			t.Fatal("agent not up")
		}
		time.Sleep(20 * time.Millisecond)
	}
	socks, _ := filepath.Glob(filepath.Join(home, "remote", "*.sock"))
	if st, err := os.Stat(socks[0]); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("socket open to others: %v %v", st.Mode(), err)
	}
	if a, handled, err := Ask("where?", ""); !handled || err != nil || a != "re: where?" {
		t.Errorf("Ask = %q %v %v", a, handled, err)
	}
	if handled, err := OpenURL("https://x"); !handled || err == nil || err.Error() != "no browser" {
		t.Errorf("OpenURL = %v %v", handled, err)
	}
	inW.Close() // the connection ended
	if err := <-ended; err != nil {
		t.Error(err)
	}
	if Connected() {
		t.Error("still connected after the agent ended")
	}
}

func TestDeadSocketIsRemoved(t *testing.T) {
	home := shortHome(t)
	_ = os.MkdirAll(filepath.Join(home, "remote"), 0o700)
	p := filepath.Join(home, "remote", "1.sock")
	_ = os.WriteFile(p, nil, 0o600)
	if Connected() || fileExists(p) {
		t.Error("dead socket kept")
	}
}

func TestPut(t *testing.T) {
	shortHome(t)
	p, err := Put(strings.NewReader("image"), "png", 5)
	if b, _ := os.ReadFile(p); err != nil || string(b) != "image" || filepath.Ext(p) != ".png" {
		t.Errorf("Put = %q %v", p, err)
	}
	if _, err := Put(strings.NewReader("ima"), "png", 5); err == nil {
		t.Error("half an image accepted")
	}
	if _, err := Put(strings.NewReader("x"), "../../x", 1); err == nil {
		t.Error("bad type accepted")
	}
	left, _ := os.ReadDir(filepath.Dir(p))
	if len(left) != 1 {
		t.Errorf("%d files left, want 1", len(left))
	}
}

func TestClientRefuses(t *testing.T) {
	c := &client{host: "h", dir: t.TempDir()}
	for _, q := range []request{
		{Op: opURL, Text: "file:///Applications/Calculator.app"},
		{Op: opURL, Text: "http://x"},
		{Op: "shell", Text: "id"},
		{Op: opText},
		{Op: opFiles},
		{Op: opText, Batches: []Batch{{Files: []File{{Path: "/a/.."}}}}},
		{Op: opText, Batches: []Batch{{Files: []File{{Path: "rel.txt"}}}}},
		{Op: opText, Batches: []Batch{{Files: []File{{Path: "/big", Size: maxFetch + 1}}}}},
	} {
		if _, err := c.do(q); err == nil {
			t.Errorf("%+v was done", q)
		}
	}
	for _, h := range []string{"", "-oProxyCommand=id", "a b", "a;id", "$(id)"} {
		if CheckHost(h) == nil {
			t.Errorf("host %q accepted", h)
		}
	}
	for _, h := range []string{"mac-mini", "me@100.64.0.1", "mini.tail1234.ts.net"} {
		if err := CheckHost(h); err != nil {
			t.Error(err)
		}
	}
}
