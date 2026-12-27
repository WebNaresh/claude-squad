// Package remote lets cs on one Mac (the "home" Mac, e.g. a Mac mini) be used
// from another one: `cs remote <host>`. See docs/remote-access.md.
//
// Three pieces:
//   - Serve (home Mac): keeps cs on a tmux server of its own, so the screen
//     survives a lost connection, and attaches to it.
//   - Run (the Mac you sit at): ssh in a pty, reconnecting; it watches the keys
//     for a pasted image and sends the file over first.
//   - Agent (home Mac, a second ssh channel): carries what cs wants done on the
//     Mac you sit at (copy, open), and is how cs knows someone is connected.
package remote

import (
	"bufio"
	"claude-squad/config"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/atotto/clipboard"
)

// Operations cs can ask of the connected Mac. It never runs text it was sent:
// tiles hold whatever Claude printed.
const (
	opCopy  = "copy"  // Text goes on its clipboard
	opURL   = "url"   // Text, an https link, opens in its browser
	opFiles = "files" // Batches open on one page in its browser
	opText  = "text"  // Batches' only file opens in its editor
	opAsk   = "ask"   // Title is asked, Text is the suggested answer
)

// File is a file on the home Mac. Size and MTime let the other side check the
// copy is whole and keep it for the next time.
type File struct {
	Path  string `json:"path"`
	Size  int64  `json:"size"`
	MTime int64  `json:"mtime"`
}

// Batch is files shown together with a caption.
type Batch struct {
	Caption string `json:"caption,omitempty"`
	Files   []File `json:"files"`
}

type request struct {
	ID      int     `json:"id"`
	Op      string  `json:"op"`
	Title   string  `json:"title,omitempty"`
	Text    string  `json:"text,omitempty"`
	Batches []Batch `json:"batches,omitempty"`
	Focus   string  `json:"focus,omitempty"`
}

// reply: Got says the request arrived, the next one with the same ID how it
// went. ID 0 is a heartbeat.
type reply struct {
	ID   int    `json:"id"`
	Got  bool   `json:"got,omitempty"`
	Text string `json:"text,omitempty"`
	Err  string `json:"err,omitempty"`
}

const (
	pingEvery = 8 * time.Second
	// deadAfter: no heartbeat for this long and the other Mac is gone (closed
	// lid, lost network). sshd itself may take hours to notice.
	deadAfter = 25 * time.Second
	gotWithin = 5 * time.Second
	maxLine   = 64 << 20
)

// ErrCancelled: the person closed the question.
var ErrCancelled = errors.New("cancelled")

func socketDir() (string, error) {
	dir, err := config.GetConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "remote"), nil
}

// dial connects to the newest live agent, or returns nil. Sockets nobody
// listens on are removed.
func dial() net.Conn {
	dir, err := socketDir()
	if err != nil {
		return nil
	}
	socks, _ := filepath.Glob(filepath.Join(dir, "*.sock"))
	when := func(p string) time.Time {
		st, err := os.Stat(p)
		if err != nil {
			return time.Time{}
		}
		return st.ModTime()
	}
	sort.Slice(socks, func(i, j int) bool { return when(socks[i]).After(when(socks[j])) })
	for _, s := range socks {
		c, err := net.DialTimeout("unix", s, time.Second)
		if err == nil {
			return c
		}
		_ = os.Remove(s)
	}
	return nil
}

// Connected reports whether another Mac is looking at this cs now.
func Connected() bool {
	c := dial()
	if c == nil {
		return false
	}
	_ = c.Close()
	return true
}

// ask sends r to the connected Mac and waits for the outcome. handled is false
// when nobody is connected: the caller does it on this Mac.
func ask(r request, wait time.Duration) (text string, handled bool, err error) {
	c := dial()
	if c == nil {
		return "", false, nil
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(gotWithin))
	if err := json.NewEncoder(c).Encode(r); err != nil {
		return "", true, fmt.Errorf("the connected Mac is not answering")
	}
	dec := json.NewDecoder(c)
	for {
		var a reply
		if err := dec.Decode(&a); err != nil {
			return "", true, fmt.Errorf("the connected Mac is not answering")
		}
		if a.Got {
			_ = c.SetDeadline(time.Now().Add(wait))
			continue
		}
		switch a.Err {
		case "":
			return a.Text, true, nil
		case ErrCancelled.Error():
			return "", true, ErrCancelled
		}
		return "", true, errors.New(a.Err)
	}
}

// CopyText puts text on this Mac's clipboard and on the connected Mac's.
func CopyText(text string) error {
	local := clipboard.WriteAll(text)
	_, handled, err := ask(request{Op: opCopy, Text: text}, 10*time.Second)
	if handled {
		return err
	}
	return local
}

// OpenURL opens an https link on the connected Mac.
func OpenURL(u string) (handled bool, err error) {
	_, handled, err = ask(request{Op: opURL, Text: u}, 15*time.Second)
	return handled, err
}

// OpenFiles shows files of this Mac on a page in the connected Mac's browser.
func OpenFiles(title string, batches []Batch, focus string) (handled bool, err error) {
	for i := range batches {
		batches[i].Files = describe(batches[i].Files)
	}
	_, handled, err = ask(request{Op: opFiles, Title: title, Batches: batches, Focus: focus}, 3*time.Minute)
	return handled, err
}

// OpenText opens a copy of a text file in the connected Mac's editor.
func OpenText(path string) (handled bool, err error) {
	b := []Batch{{Files: describe([]File{{Path: path}})}}
	_, handled, err = ask(request{Op: opText, Batches: b}, 2*time.Minute)
	return handled, err
}

// Ask puts a question on the connected Mac's screen.
func Ask(question, suggested string) (answer string, handled bool, err error) {
	return ask(request{Op: opAsk, Title: question, Text: suggested}, 5*time.Minute)
}

func describe(files []File) []File {
	out := make([]File, 0, len(files))
	for _, f := range files {
		if st, err := os.Stat(f.Path); err == nil && st.Mode().IsRegular() {
			out = append(out, File{f.Path, st.Size(), st.ModTime().Unix()})
		}
	}
	return out
}

// Agent runs on the home Mac at the end of the second ssh channel: requests
// from cs (a socket only this user can open) go out on w, replies come in on r.
// It ends when the channel closes or the heartbeat stops.
func Agent(r io.Reader, w io.Writer) error {
	dir, err := socketDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	_ = os.Chmod(dir, 0o700)
	sock := filepath.Join(dir, fmt.Sprintf("%d.sock", os.Getpid()))
	_ = os.Remove(sock)
	ln, err := net.Listen("unix", sock)
	if err != nil {
		return err
	}
	defer os.Remove(sock)
	defer ln.Close()
	_ = os.Chmod(sock, 0o600)

	var mu sync.Mutex
	waiting := map[int]net.Conn{}
	next := 0
	out := json.NewEncoder(w)

	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				var q request
				if json.NewDecoder(c).Decode(&q) != nil { // Connected() only knocks
					c.Close()
					return
				}
				mu.Lock()
				defer mu.Unlock()
				next++
				q.ID = next
				waiting[q.ID] = c
				if out.Encode(q) != nil {
					delete(waiting, q.ID)
					c.Close()
				}
			}()
		}
	}()

	lines := make(chan reply)
	go func() {
		defer close(lines)
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 64<<10), maxLine)
		for sc.Scan() {
			var a reply
			if json.Unmarshal(sc.Bytes(), &a) == nil {
				lines <- a
			}
		}
	}()
	quiet := time.NewTimer(deadAfter)
	defer quiet.Stop()
	for {
		select {
		case <-quiet.C:
			return fmt.Errorf("no heartbeat for %s", deadAfter)
		case a, ok := <-lines:
			if !ok {
				return nil
			}
			quiet.Reset(deadAfter)
			mu.Lock()
			c := waiting[a.ID]
			if !a.Got {
				delete(waiting, a.ID)
			}
			mu.Unlock()
			if c != nil {
				_ = c.SetWriteDeadline(time.Now().Add(2 * time.Second))
				_ = json.NewEncoder(c).Encode(a)
				if !a.Got {
					_ = c.Close()
				}
			}
		}
	}
}

// pastedKeep: pasted images are read by Claude at once; a week is for looking back.
const pastedKeep = 7 * 24 * time.Hour

// Put saves size bytes from r as a new file of type ext on the home Mac and
// returns its path. A cut connection also looks like the end of the file, so
// a short one is thrown away.
func Put(r io.Reader, ext string, size int64) (string, error) {
	if !pasteExts["."+ext] {
		return "", fmt.Errorf("not an image type: %q", ext)
	}
	base, err := config.GetConfigDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, "remote-paste")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	if old, err := os.ReadDir(dir); err == nil {
		for _, e := range old {
			if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > pastedKeep {
				_ = os.Remove(filepath.Join(dir, e.Name()))
			}
		}
	}
	f, err := os.CreateTemp(dir, "paste-"+time.Now().Format("20060102-150405")+"-*."+ext)
	if err != nil {
		return "", err
	}
	n, err := io.Copy(f, r)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && n != size {
		err = fmt.Errorf("only %d of %d bytes arrived", n, size)
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// shellQuote quotes s for the home Mac's shell.
func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
