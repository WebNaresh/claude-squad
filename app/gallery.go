package app

import (
	"claude-squad/config"
	"claude-squad/remote"
	"claude-squad/session"
	"crypto/sha1"
	"fmt"
	"html"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

// The image gallery: every file a Claude session sent, on one web page in
// Chrome (newest batch first, before/after side by side, with Claude's
// captions), scrolled to the one clicked. One page to scroll through beats
// opening the images one by one in Preview.

var galleryNameRe = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

var imageExts = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".svg": true}

// openGallery writes the session's gallery page and opens it, scrolled to
// focus (a file path; "" = the newest batch).
func openGallery(e *session.ExternalSession, focus string) tea.Cmd {
	return func() tea.Msg {
		batches, err := e.SentBatches()
		if err != nil {
			return err
		}
		if len(batches) == 0 {
			return fmt.Errorf("this session hasn't sent any files that still exist")
		}
		n := 0
		for _, b := range batches {
			n += len(b.Files)
		}
		if handled, err := openRemotely(e.Title(), batches, focus); handled {
			if err != nil {
				return err
			}
			logEvent("gallery opened on the connected Mac for %s: %d file(s)", e.Name, n)
			return fmt.Errorf("opened %d image(s) in the browser", n)
		}
		dir, err := config.GetConfigDir()
		if err != nil {
			return err
		}
		dir = filepath.Join(dir, "gallery")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		page := filepath.Join(dir, galleryNameRe.ReplaceAllString(e.Name, "-")+".html")
		if err := os.WriteFile(page, []byte(galleryHTML(e.Title(), batches, focus)), 0o644); err != nil {
			return err
		}
		// Chrome when it's installed, else the default browser.
		if exec.Command("open", "-a", "Google Chrome", "--", page).Run() != nil {
			if out, err := exec.Command("open", "--", page).CombinedOutput(); err != nil {
				return fmt.Errorf("could not open the gallery: %s", strings.TrimSpace(string(out)))
			}
		}
		logEvent("gallery opened for %s: %d file(s)", e.Name, n)
		return fmt.Errorf("opened %d image(s) in the browser", n)
	}
}

// openFilesPage shows loose files (a clicked image Claude never "sent", or
// the images in a clicked folder) on the same page style, in the browser
// instead of Finder/Preview. name keeps one page per target.
func openFilesPage(target string, files []string, focus string) tea.Cmd {
	name := filepath.Base(target)
	return func() tea.Msg {
		if handled, err := openRemotely(name, []session.SentBatch{{Files: files}}, focus); handled {
			if err != nil {
				return err
			}
			logEvent("image page opened on the connected Mac for %s: %d file(s)", name, len(files))
			return fmt.Errorf("opened %d image(s) in the browser", len(files))
		}
		dir, err := config.GetConfigDir()
		if err != nil {
			return err
		}
		dir = filepath.Join(dir, "gallery")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		page := filepath.Join(dir, fmt.Sprintf("files-%x-%s.html", sha1.Sum([]byte(target)), galleryNameRe.ReplaceAllString(name, "-")))
		batch := []session.SentBatch{{Files: files}}
		if err := os.WriteFile(page, []byte(galleryHTML(name, batch, focus)), 0o644); err != nil {
			return err
		}
		if exec.Command("open", "-a", "Google Chrome", "--", page).Run() != nil {
			if out, err := exec.Command("open", "--", page).CombinedOutput(); err != nil {
				return fmt.Errorf("could not open the image page: %s", strings.TrimSpace(string(out)))
			}
		}
		logEvent("image page opened for %s: %d file(s)", name, len(files))
		return fmt.Errorf("opened %d image(s) in the browser", len(files))
	}
}

// openRemotely shows the files on the Mac cs is being used from (cs remote).
// handled is false when that is this Mac.
func openRemotely(title string, batches []session.SentBatch, focus string) (handled bool, err error) {
	if !remote.Connected() {
		return false, nil
	}
	out := make([]remote.Batch, len(batches))
	for i, b := range batches {
		out[i].Caption = b.Caption
		for _, f := range b.Files {
			out[i].Files = append(out[i].Files, remote.File{Path: f})
		}
	}
	return remote.OpenFiles(title, out, focus)
}

// GalleryPage is the gallery's HTML, for the Mac that `cs remote` runs on.
func GalleryPage(title string, batches []session.SentBatch, focus string) string {
	return galleryHTML(title, batches, focus)
}

// maxFolderImages keeps a clicked project folder from becoming a huge page.
const maxFolderImages = 200

// imagesIn lists the images under dir, two folder levels deep, newest first.
func imagesIn(dir string) []string {
	type f struct {
		p string
		t int64
	}
	var found []f
	base := strings.Count(dir, string(filepath.Separator))
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if len(found) >= maxFolderImages {
			return filepath.SkipAll
		}
		if d.IsDir() {
			if n := d.Name(); p != dir && (strings.HasPrefix(n, ".") || n == "node_modules") {
				return filepath.SkipDir
			}
			if strings.Count(p, string(filepath.Separator))-base > 2 {
				return filepath.SkipDir
			}
			return nil
		}
		if imageExts[strings.ToLower(filepath.Ext(p))] {
			if info, err := d.Info(); err == nil {
				found = append(found, f{p, info.ModTime().UnixNano()})
			}
		}
		return nil
	})
	sort.Slice(found, func(i, j int) bool { return found[i].t > found[j].t })
	out := make([]string, len(found))
	for i, x := range found {
		out[i] = x.p
	}
	return out
}

func galleryHTML(title string, batches []session.SentBatch, focus string) string {
	if focus == "" {
		focus = batches[len(batches)-1].Files[0]
	}
	var b strings.Builder
	b.WriteString(`<!doctype html><meta charset="utf-8"><title>` + html.EscapeString(title) + ` · images</title>
<style>
body{margin:0;background:#1e2128;color:#e6e6e6;font:14px -apple-system,system-ui,sans-serif}
header{position:sticky;top:0;background:#1e2128ee;padding:12px 20px;border-bottom:1px solid #333;font-weight:600}
section{padding:16px 20px;border-bottom:1px solid #2c2f36}
.cap{color:#aab;margin:0 0 10px}
.grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(520px,1fr));gap:14px}
figure{margin:0;background:#262a32;border:2px solid transparent;border-radius:8px;padding:8px}
figure.focus{border-color:#7c6cf0}
img{width:100%;height:auto;border-radius:4px;display:block;cursor:zoom-in}
figcaption{color:#99a;font-size:12px;margin-top:6px;word-break:break-all}
a.file{color:#9ab4ff}
</style>
<header>` + html.EscapeString(title) + ` · images Claude sent (newest first) · click an image for full size</header>
`)
	for i := len(batches) - 1; i >= 0; i-- {
		bt := batches[i]
		b.WriteString("<section>")
		if bt.Caption != "" {
			b.WriteString(`<p class="cap">` + html.EscapeString(bt.Caption) + "</p>")
		}
		b.WriteString(`<div class="grid">`)
		for _, f := range bt.Files {
			u := (&url.URL{Scheme: "file", Path: f}).String()
			cls := ""
			if f == focus {
				cls = ` class="focus" id="focus"`
			}
			name := html.EscapeString(filepath.Base(f))
			if imageExts[strings.ToLower(filepath.Ext(f))] {
				fmt.Fprintf(&b, `<figure%s><a href="%s" target="_blank"><img src="%s"></a><figcaption>%s</figcaption></figure>`, cls, u, u, name)
			} else {
				fmt.Fprintf(&b, `<figure%s><a class="file" href="%s" target="_blank">%s</a></figure>`, cls, u, name)
			}
		}
		b.WriteString("</div></section>\n")
	}
	b.WriteString(`<script>addEventListener("load",function(){var f=document.getElementById("focus");if(f)f.scrollIntoView({block:"center"})});</script>`)
	return b.String()
}
