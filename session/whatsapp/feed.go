package whatsapp

// Live feed (user, 2026-12-14: "one session should always be open so I can
// watch what is happening live"). Every step of auto-reply and lead
// follow-up adds a line to Dir()/live.log; `cs whatsapp live` prints the
// last lines and follows new ones (keep it open in a terminal tile).

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const feedMax = 2 << 20 // live.log is cut back to its last half past 2 MB

var feedMu sync.Mutex

func feedPath() string { return filepath.Join(Dir(), "live.log") }

// feed adds one line to the live feed.
func feed(format string, args ...any) {
	line := time.Now().Format("15:04:05") + "  " + strings.ReplaceAll(fmt.Sprintf(format, args...), "\n", " / ")
	feedMu.Lock()
	defer feedMu.Unlock()
	if fi, err := os.Stat(feedPath()); err == nil && fi.Size() > feedMax {
		if b, err := os.ReadFile(feedPath()); err == nil {
			_ = os.WriteFile(feedPath(), b[len(b)/2:], 0o600)
		}
	}
	f, err := os.OpenFile(feedPath(), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = fmt.Fprintln(f, line)
}

// FeedTail returns the feed's last n lines.
func FeedTail(n int) []string {
	f, err := os.Open(feedPath())
	if err != nil {
		return nil
	}
	defer f.Close()
	var lines []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		lines = append(lines, sc.Text())
		if len(lines) > n {
			lines = lines[1:]
		}
	}
	return lines
}

// FollowFeed writes new feed lines to w until stop closes.
func FollowFeed(w io.Writer, stop <-chan struct{}) {
	var off int64
	if fi, err := os.Stat(feedPath()); err == nil {
		off = fi.Size()
	}
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		fi, err := os.Stat(feedPath())
		if err != nil {
			continue
		}
		if fi.Size() < off { // cut back: start from its end
			off = fi.Size()
			continue
		}
		if fi.Size() == off {
			continue
		}
		f, err := os.Open(feedPath())
		if err != nil {
			continue
		}
		_, _ = f.Seek(off, io.SeekStart)
		n, _ := io.Copy(w, f)
		off += n
		f.Close()
	}
}
