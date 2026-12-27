package remote

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeInput struct {
	*input
	got  strings.Builder
	sent []string
}

func newFake(clip ...string) *fakeInput {
	f := &fakeInput{}
	f.input = &input{
		out:       func(p []byte) { f.got.Write(p) },
		clipboard: func() []string { return clip },
		send: func(files []string) (out []string) {
			f.sent = append(f.sent, files...)
			for _, p := range files {
				out = append(out, "/there/"+filepath.Base(p))
			}
			return out
		},
	}
	return f
}

func pasted(s string) string { return "\x1b[200~" + s + "\x1b[201~" }

func TestInputImages(t *testing.T) {
	dir := t.TempDir()
	img := filepath.Join(dir, "my shot.png")
	img2 := filepath.Join(dir, "b.jpg")
	txt := filepath.Join(dir, "a.txt")
	for _, p := range []string{img, img2, txt} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	esc := strings.ReplaceAll(img, " ", `\ `)
	for _, c := range []struct {
		name, in, want string
		clip           []string
	}{
		{"typing", "hello\x1b[A\r", "hello\x1b[A\r", []string{img}},
		{"ctrl+v, image", "a\x16b", "a" + pasted("/there/my shot.png") + "b", []string{img}},
		{"ctrl+v, no image", "a\x16b", "a\x16b", nil},
		{"empty paste, image", pasted(""), pasted("/there/my shot.png"), []string{img}},
		{"empty paste, no image", pasted(""), pasted(""), nil},
		{"text paste with ctrl+v in it", pasted("x\x16y"), pasted("x\x16y"), []string{img}},
		{"dropped file", pasted(esc + " "), pasted("/there/my shot.png"), nil},
		{"dropped, quoted", pasted("'" + img + "'"), pasted("/there/my shot.png"), nil},
		{"two dropped", pasted(esc + " " + img2), pasted("/there/my shot.png") + pasted("/there/b.jpg"), nil},
		{"not an image", pasted(txt), pasted(txt), nil},
		{"path inside text", pasted("see " + img2), pasted("see " + img2), nil},
		{"image that isn't here", pasted("/no/such.png"), pasted("/no/such.png"), nil},
		{"mouse report", "\x1b[<0;20;5M", "\x1b[<0;20;5M", nil},
	} {
		whole := newFake(c.clip...)
		whole.feed([]byte(c.in))
		if whole.got.String() != c.want {
			t.Errorf("%s: got %q, want %q", c.name, whole.got.String(), c.want)
		}
		// Cut in two anywhere after "ESC [2", nothing may change.
		for i := 1; i < len(c.in); i++ {
			if h := c.in[:i]; strings.HasSuffix(h, "\x1b") || strings.HasSuffix(h, "\x1b[") {
				if !strings.Contains(h, "\x1b[200~") {
					continue
				}
			}
			f := newFake(c.clip...)
			f.feed([]byte(c.in[:i]))
			f.feed([]byte(c.in[i:]))
			if f.got.String() != c.want {
				t.Errorf("%s cut at %d: got %q, want %q", c.name, i, f.got.String(), c.want)
			}
		}
	}
}

func TestInputEscGoesAtOnce(t *testing.T) {
	for _, k := range []string{"\x1b", "\x1b["} {
		f := newFake()
		f.feed([]byte(k))
		if f.got.String() != k {
			t.Errorf("%q held back", k)
		}
	}
}

func TestInputLongPaste(t *testing.T) {
	long := strings.Repeat("0123456789\n", 20000)
	f := newFake()
	in := []byte(pasted(long) + "z")
	for len(in) > 0 {
		n := min(4096, len(in))
		f.feed(in[:n])
		in = in[n:]
	}
	if f.got.String() != pasted(long)+"z" {
		t.Error("long paste changed")
	}
}

func TestInputSendFails(t *testing.T) {
	f := newFake("/x.png")
	f.send = func([]string) []string { return nil }
	f.feed([]byte("a\x16b"))
	if f.got.String() != "ab" {
		t.Errorf("got %q", f.got.String())
	}
}
