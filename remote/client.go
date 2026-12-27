package remote

import (
	"bufio"
	"claude-squad/config"
	"crypto/sha1"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/creack/pty"
	"github.com/muesli/cancelreader"
	"golang.org/x/term"
)

// Page builds the web page for files (app.GalleryPage; set by main, as app
// imports this package). Paths in batches are on this Mac.
var Page func(title string, batches []Batch, focus string) string

// terminalReset undoes what cs switched on when the connection died before it
// could: otherwise mouse moves are typed into the shell.
const terminalReset = "\x1b[?1000l\x1b[?1002l\x1b[?1003l\x1b[?1006l\x1b[?1004l\x1b[?2004l\x1b[?1l\x1b>\x1b[?7h\x1b[0m\x1b[?25h\x1b[?1049l"

type client struct {
	host string
	ctl  string // ssh's shared connection
	dir  string // cs's folder on this Mac
}

// CheckHost refuses what ssh would read as an option.
func CheckHost(host string) error {
	if host == "" || strings.HasPrefix(host, "-") || strings.ContainsAny(host, " \t\r\n'\"`$;&|<>") {
		return fmt.Errorf("not a host name: %q (use name or user@name)", host)
	}
	return nil
}

// Run shows the home Mac's cs in this terminal until it is quit there,
// connecting again whenever the network drops.
func Run(host string) error {
	if err := CheckHost(host); err != nil {
		return err
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return fmt.Errorf("cs remote needs a terminal")
	}
	dir, err := config.GetConfigDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	c := &client{host: host, dir: dir, ctl: filepath.Join(dir, fmt.Sprintf("r%d", os.Getpid()))}
	defer func() { _ = c.ssh(nil, "-O", "exit").Run() }()

	for first := true; ; first = false {
		// In the ordinary terminal, so ssh can ask about a new host or for a
		// password. It leaves the shared connection open.
		if err := c.connect(); err != nil {
			if first {
				return fmt.Errorf("could not connect to %s: %w\nTo see which step is missing: cs remote check %s", host, err, host)
			}
			time.Sleep(3 * time.Second)
			continue
		}
		lost, err := c.session()
		if !lost {
			return err
		}
		fmt.Printf("Connection to %s lost. Agents keep running there. Reconnecting… (Ctrl+C to stop)\n", host)
		_ = c.ssh(nil, "-O", "exit").Run()
	}
}

// ssh builds an ssh call on the shared connection. opts go before the host.
func (c *client) ssh(command []string, opts ...string) *exec.Cmd {
	args := []string{
		"-o", "ControlPath=" + c.ctl,
		"-o", "ServerAliveInterval=5", "-o", "ServerAliveCountMax=3",
		"-o", "ConnectTimeout=10", "-o", "LogLevel=ERROR",
	}
	args = append(append(args, opts...), "--", c.host)
	return exec.Command("ssh", append(args, command...)...)
}

func (c *client) connect() error {
	cmd := c.ssh([]string{"true"}, "-o", "ControlMaster=auto", "-o", "ControlPersist=30")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}

// remoteCS is the shell text that runs cs there. launcher: through the script
// that rebuilds it; otherwise the last build, which starts at once and prints
// nothing else. CS_REMOTE_CMD replaces both (tests).
func remoteCS(launcher bool, args string) string {
	if c := os.Getenv("CS_REMOTE_CMD"); c != "" {
		return c + " " + args
	}
	if launcher {
		// A login shell for go, tmux and gh on the PATH.
		return `exec /bin/zsh -lc 'PATH="$PATH:/opt/homebrew/bin:/usr/local/bin"; exec "$HOME/.local/bin/cs" ` + args + `'`
	}
	return `exec "$HOME/.local/bin/cs-fork" ` + args
}

// session is one connected stretch. lost: the network went, try again.
func (c *client) session() (lost bool, err error) {
	serve := "remote-serve"
	if ct := os.Getenv("COLORTERM"); ct == "truecolor" || ct == "24bit" {
		serve += " --rgb"
	}
	cmd := c.ssh([]string{remoteCS(true, serve)}, "-tt", "-e", "none")
	size, _ := pty.GetsizeFull(os.Stdin)
	tty, err := pty.StartWithSize(cmd, size)
	if err != nil {
		return false, err
	}
	defer tty.Close()

	resized := make(chan os.Signal, 1)
	signal.Notify(resized, syscall.SIGWINCH)
	defer signal.Stop(resized)
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-resized:
				_ = pty.InheritSize(os.Stdin, tty)
			case <-done:
				return
			}
		}
	}()

	old, err := term.MakeRaw(int(os.Stdin.Fd()))
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		close(done)
		return false, err
	}
	keys, err := cancelreader.NewReader(os.Stdin)
	if err != nil {
		_ = term.Restore(int(os.Stdin.Fd()), old)
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		close(done)
		return false, err
	}
	var typing sync.WaitGroup
	typing.Add(1)
	go func() {
		defer typing.Done()
		in := &input{
			out:       func(p []byte) { _, _ = tty.Write(p) },
			clipboard: c.clipboardFiles,
			send:      c.sendFiles,
		}
		buf := make([]byte, 32<<10)
		for {
			n, err := keys.Read(buf)
			if n > 0 {
				in.feed(buf[:n])
			}
			if err != nil {
				return
			}
		}
	}()
	go c.serveRequests(done)

	_, _ = io.Copy(os.Stdout, tty) // ends when ssh does
	err = cmd.Wait()
	close(done)
	keys.Cancel()
	typing.Wait()
	_ = keys.Close()
	_, _ = os.Stdout.WriteString(terminalReset)
	_ = term.Restore(int(os.Stdin.Fd()), old)

	var ee *exec.ExitError
	if errors.As(err, &ee) {
		if ee.ExitCode() == 255 { // ssh's own failure, not cs's
			return true, nil
		}
		return false, fmt.Errorf("cs on %s ended with an error (%d)", c.host, ee.ExitCode())
	}
	return false, err
}

// serveRequests keeps the second channel open for as long as the session.
func (c *client) serveRequests(done chan struct{}) {
	for fails := 0; ; {
		started := time.Now()
		why := c.requests(done)
		select {
		case <-done:
			return
		case <-time.After(3 * time.Second):
		}
		if time.Since(started) > 30*time.Second {
			fails = 0
		}
		// About a minute: a first connect waits for cs to be built there.
		if fails++; fails == 15 {
			tell("Copy and open don't reach this Mac: " + why)
		}
	}
}

func (c *client) requests(done chan struct{}) string {
	cmd := c.ssh([]string{remoteCS(false, "remote-agent")}, "-T")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err.Error()
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err.Error()
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return err.Error()
	}
	over := make(chan struct{})
	var mu sync.Mutex
	enc := json.NewEncoder(stdin)
	answer := func(a reply) {
		mu.Lock()
		defer mu.Unlock()
		_ = enc.Encode(a)
	}
	go func() {
		t := time.NewTicker(pingEvery)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				answer(reply{})
			case <-done:
				_ = stdin.Close()
				_ = cmd.Process.Kill()
				return
			case <-over:
				return
			}
		}
	}()
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 64<<10), maxLine)
	for sc.Scan() {
		var q request
		if json.Unmarshal(sc.Bytes(), &q) != nil || q.ID == 0 {
			continue
		}
		answer(reply{ID: q.ID, Got: true})
		go func() {
			text, err := c.do(q)
			a := reply{ID: q.ID, Text: text}
			if err != nil {
				a.Err = err.Error()
			}
			answer(a)
		}()
	}
	close(over)
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	return strings.TrimSpace(stderr.String())
}

// do carries out one request on this Mac. Only these few things: the text
// comes from tiles, so nothing here may run it or open an unknown file type.
func (c *client) do(q request) (string, error) {
	switch q.Op {
	case opCopy:
		cmd := exec.Command("pbcopy")
		cmd.Env = append(os.Environ(), "LANG=en_US.UTF-8")
		cmd.Stdin = strings.NewReader(q.Text)
		return "", cmd.Run()
	case opURL:
		if !strings.HasPrefix(q.Text, "https://") {
			return "", fmt.Errorf("not an https link")
		}
		return "", run("open", q.Text)
	case opAsk:
		return askHere(q.Title, q.Text)
	case opText:
		if len(q.Batches) != 1 || len(q.Batches[0].Files) != 1 {
			return "", fmt.Errorf("no file to open")
		}
		p, err := c.fetch(q.Batches[0].Files[0])
		if err != nil {
			return "", err
		}
		if code, err := exec.LookPath("code"); err == nil {
			return "", run(code, "-g", p)
		}
		return "", run("open", "-t", p)
	case opFiles:
		return "", c.showFiles(q)
	}
	return "", fmt.Errorf("this Mac's cs is older and doesn't know %q; update it", q.Op)
}

func (c *client) showFiles(q request) error {
	type job struct{ b, f int }
	jobs := make(chan job)
	var wg sync.WaitGroup
	var mu sync.Mutex
	var failed error
	focus := ""
	for range 4 { // sshd allows 10 channels on a connection
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				f := &q.Batches[j.b].Files[j.f]
				p, err := c.fetch(*f)
				mu.Lock()
				if err != nil {
					failed = err
				} else if f.Path == q.Focus {
					focus = p
				}
				f.Path = p // "" when it failed
				mu.Unlock()
			}
		}()
	}
	for b := range q.Batches {
		for f := range q.Batches[b].Files {
			jobs <- job{b, f}
		}
	}
	close(jobs)
	wg.Wait()
	var batches []Batch
	for _, b := range q.Batches {
		var have []File
		for _, f := range b.Files {
			if f.Path != "" {
				have = append(have, f)
			}
		}
		if len(have) > 0 {
			batches = append(batches, Batch{b.Caption, have})
		}
	}
	if len(batches) == 0 {
		if failed == nil {
			failed = fmt.Errorf("no files to show")
		}
		return failed
	}
	if len(batches) == 1 && len(batches[0].Files) == 1 && strings.EqualFold(filepath.Ext(batches[0].Files[0].Path), ".pdf") {
		return run("open", "--", batches[0].Files[0].Path)
	}
	page := filepath.Join(c.dir, "remote-files", fmt.Sprintf("page-%x.html", sha1.Sum([]byte(c.host+q.Title))))
	if err := os.WriteFile(page, []byte(Page(q.Title, batches, focus)), 0o600); err != nil {
		return err
	}
	if run("open", "-a", "Google Chrome", "--", page) == nil {
		return nil
	}
	return run("open", "--", page)
}

// maxFetch: bigger files stay on the home Mac.
const maxFetch = 200 << 20

// fetchFor is the longest one file may take.
const fetchFor = 5 * time.Minute

// runCapped writes cmd's output to w and stops it at more than size bytes or
// after wait: the size the other Mac gave is only its word.
func runCapped(cmd *exec.Cmd, w io.Writer, size int64, wait time.Duration) error {
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	late := time.AfterFunc(wait, func() { _ = cmd.Process.Kill() })
	defer late.Stop()
	n, err := io.Copy(w, io.LimitReader(out, size+1))
	if err == nil && n > size {
		err = fmt.Errorf("more came than the %d bytes announced", size)
	}
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return err
	}
	return cmd.Wait()
}

// fetch copies a file from the home Mac, or finds the copy from last time.
func (c *client) fetch(f File) (string, error) {
	name := filepath.Base(f.Path)
	if !filepath.IsAbs(f.Path) || name == "/" || name == "." || name == ".." {
		return "", fmt.Errorf("not a file: %q", f.Path)
	}
	if f.Size < 0 {
		return "", fmt.Errorf("not a file: %q", f.Path)
	}
	if f.Size > maxFetch {
		return "", fmt.Errorf("%s is too big to bring over (%d MB)", name, f.Size>>20)
	}
	key := sha1.Sum([]byte(c.host + "\x00" + f.Path + "\x00" + strconv.FormatInt(f.Size, 10) + "\x00" + strconv.FormatInt(f.MTime, 10)))
	dir := filepath.Join(c.dir, "remote-files", fmt.Sprintf("%x", key[:8]))
	path := filepath.Join(dir, name)
	if st, err := os.Stat(path); err == nil && st.Size() == f.Size {
		return path, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	tmp, err := os.CreateTemp(dir, ".part-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	cmd := c.ssh([]string{"cat -- " + shellQuote(f.Path)}, "-T")
	err = runCapped(cmd, tmp, f.Size, fetchFor)
	st, serr := tmp.Stat()
	_ = tmp.Close()
	if err != nil {
		return "", fmt.Errorf("could not bring %s over: %w", name, err)
	}
	if serr != nil || st.Size() != f.Size {
		return "", fmt.Errorf("%s changed or the connection was cut; try again", name)
	}
	return path, os.Rename(tmp.Name(), path)
}

// sendFiles puts files of this Mac on the home Mac and returns their paths there.
func (c *client) sendFiles(files []string) []string {
	var out []string
	for _, p := range files {
		there, err := c.sendFile(p)
		if err != nil {
			tell("Image not sent: " + err.Error())
			return out
		}
		out = append(out, there)
	}
	return out
}

func (c *client) sendFile(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", err
	}
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(p), "."))
	cmd := c.ssh([]string{remoteCS(false, fmt.Sprintf("remote-put %s %d", ext, st.Size()))}, "-T")
	cmd.Stdin = f
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	there := strings.TrimSpace(string(out))
	if err != nil || !filepath.IsAbs(there) || strings.ContainsAny(there, "\n\x1b") {
		return "", fmt.Errorf("%v %s", err, strings.TrimSpace(stderr.String()))
	}
	return there, nil
}

// clipboardFiles is the image on this Mac's clipboard, as files.
func (c *client) clipboardFiles() []string {
	dir := filepath.Join(c.dir, "remote-files")
	if os.MkdirAll(dir, 0o700) != nil {
		return nil
	}
	shot := filepath.Join(dir, "clipboard.png")
	_ = os.Remove(shot)
	out, err := exec.Command("osascript", "-l", "JavaScript", "-e", clipboardScript, shot).Output()
	if err != nil {
		return nil
	}
	var files []string
	for _, p := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if isPasteFile(p) {
			files = append(files, p)
		}
	}
	return files
}

// clipboardScript prints the paths of the files copied in Finder, or saves
// the copied picture at argv[0] and prints that. argv[1] names another
// pasteboard (for trying it without touching the clipboard).
const clipboardScript = `ObjC.import('AppKit');
function run(argv) {
  const pb = argv[1] ? $.NSPasteboard.pasteboardWithName(argv[1]) : $.NSPasteboard.generalPasteboard;
  const files = [];
  const items = pb.pasteboardItems;
  for (let i = 0; i < items.count; i++) {
    const s = items.objectAtIndex(i).stringForType('public.file-url');
    if (!s.isNil()) files.push($.NSURL.URLWithString(s).filePathURL.path.js);
  }
  if (files.length) return files.join('\n');
  let png = pb.dataForType('public.png');
  if (png.isNil()) {
    const tiff = pb.dataForType('public.tiff');
    if (tiff.isNil()) return '';
    png = $.NSBitmapImageRep.imageRepWithData(tiff).representationUsingTypeProperties(4, $.NSDictionary.dictionary);
  }
  return png.writeToFileAtomically(argv[0], true) ? argv[0] : '';
}`

// osascript runs body with args as its argv. The "--" matters: without it an
// argument "-e" from the other Mac would make the next one part of the script.
func osascript(body string, args ...string) *exec.Cmd {
	return exec.Command("osascript", append([]string{"-e", "on run argv", "-e", body, "-e", "end run", "--"}, args...)...)
}

// askHere shows a question on this Mac. Its words are arguments, never script.
func askHere(question, suggested string) (string, error) {
	out, err := osascript(`return text returned of (display dialog (item 1 of argv) default answer (item 2 of argv) with title "claude-squad")`, question, suggested).Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && strings.Contains(string(ee.Stderr), "-128") {
			return "", ErrCancelled
		}
		return "", fmt.Errorf("could not ask on the connected Mac: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

// tell shows a notification: the terminal itself is cs's screen.
func tell(msg string) {
	_ = osascript(`display notification (item 1 of argv) with title "cs remote"`, msg).Run()
}

func run(name string, args ...string) error {
	if out, err := exec.Command(name, args...).CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %v %s", filepath.Base(name), err, strings.TrimSpace(string(out)))
	}
	return nil
}
