package remote

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
)

const ctrlV = 0x16

var (
	pasteStart = []byte("\x1b[200~")
	pasteEnd   = []byte("\x1b[201~")
)

// maxHeldPaste: a longer paste is text for sure and goes through as it comes.
const maxHeldPaste = 64 << 10

// pasteExts are the files Claude takes as an attachment when their path is pasted.
var pasteExts = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".pdf": true}

// input passes keys on to ssh, except a pasted image: Claude on the home Mac
// would look at that Mac's clipboard and disk. The image is sent there first
// and its path pasted instead, which Claude attaches like a dropped file.
//
//   - Ctrl+V, or a paste with nothing in it (⌘V on an image in some
//     terminals): the image on this Mac's clipboard.
//   - A paste that is only paths of image files here (a file dropped on the
//     terminal): those files.
type input struct {
	out func([]byte)
	// clipboard returns the image files on this Mac's clipboard.
	clipboard func() []string
	// send puts files on the home Mac and returns their paths there; nil when
	// that failed (it has told the user).
	send func(files []string) []string

	held    []byte // an unfinished marker, or the paste so far
	inPaste bool
	through bool // inside a paste too long to hold
}

func (in *input) feed(p []byte) {
	buf := append(in.held, p...)
	in.held = nil
	for len(buf) > 0 {
		if in.inPaste {
			end := bytes.Index(buf, pasteEnd)
			if end < 0 {
				if in.through || len(buf) > maxHeldPaste {
					if !in.through {
						in.out(pasteStart)
						in.through = true
					}
					keep := partial(buf, pasteEnd, 1)
					in.out(buf[:len(buf)-keep])
					buf = buf[len(buf)-keep:]
				}
				in.held = bytes.Clone(buf)
				return
			}
			body := buf[:end]
			buf = buf[end+len(pasteEnd):]
			in.inPaste = false
			if in.through {
				in.through = false
				in.out(append(bytes.Clone(body), pasteEnd...))
				continue
			}
			in.paste(body)
			continue
		}
		v, s := bytes.IndexByte(buf, ctrlV), bytes.Index(buf, pasteStart)
		switch {
		case v >= 0 && (s < 0 || v < s):
			in.pass(buf[:v])
			if files := in.clipboard(); len(files) > 0 {
				in.sendFiles(files)
			} else {
				in.out([]byte{ctrlV})
			}
			buf = buf[v+1:]
		case s >= 0:
			in.pass(buf[:s])
			in.inPaste = true
			buf = buf[s+len(pasteStart):]
			if len(buf) == 0 {
				return
			}
		default:
			// A marker cut by the read: wait for the rest. Not for a bare Esc
			// or Esc [, which are keys of their own and must go at once.
			keep := partial(buf, pasteStart, 3)
			in.pass(buf[:len(buf)-keep])
			in.held = bytes.Clone(buf[len(buf)-keep:])
			return
		}
	}
}

func (in *input) pass(p []byte) {
	if len(p) > 0 {
		in.out(p)
	}
}

func (in *input) paste(body []byte) {
	var files []string
	if len(body) == 0 {
		files = in.clipboard()
	} else {
		files = droppedFiles(string(body))
	}
	if len(files) > 0 {
		in.sendFiles(files)
		return
	}
	in.out(wrapPaste(string(body)))
}

func (in *input) sendFiles(files []string) {
	for _, p := range in.send(files) {
		in.out(wrapPaste(p))
	}
}

func wrapPaste(s string) []byte {
	return []byte(string(pasteStart) + s + string(pasteEnd))
}

// partial is how many bytes at the end of buf begin marker (at least least).
func partial(buf, marker []byte, least int) int {
	for n := min(len(marker)-1, len(buf)); n >= least; n-- {
		if bytes.HasSuffix(buf, marker[:n]) {
			return n
		}
	}
	return 0
}

// droppedFiles reads a paste as the terminal writes dropped files: full paths,
// spaces escaped or the path quoted. nil unless every one is an image here.
func droppedFiles(s string) []string {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(strings.TrimLeft(s, `'"`), "/") || strings.ContainsAny(s, "\r\n") {
		return nil
	}
	if isPasteFile(s) { // unescaped, spaces and all
		return []string{s}
	}
	var words []string
	var w strings.Builder
	quote, esc := rune(0), false
	flush := func() {
		if w.Len() > 0 {
			words = append(words, w.String())
			w.Reset()
		}
	}
	for _, c := range s {
		switch {
		case esc:
			w.WriteRune(c)
			esc = false
		case quote != 0:
			if c == quote {
				quote = 0
			} else {
				w.WriteRune(c)
			}
		case c == '\\':
			esc = true
		case c == '\'' || c == '"':
			quote = c
		case c == ' ':
			flush()
		default:
			w.WriteRune(c)
		}
	}
	flush()
	for _, p := range words {
		if !isPasteFile(p) {
			return nil
		}
	}
	return words
}

func isPasteFile(p string) bool {
	if !filepath.IsAbs(p) || !pasteExts[strings.ToLower(filepath.Ext(p))] {
		return false
	}
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}
