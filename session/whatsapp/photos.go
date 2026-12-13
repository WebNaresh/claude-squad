package whatsapp

// Photos sent in chats are saved on this Mac so a Claude session can look at
// them (a screenshot from Siddhi of the blog page, 2026-12-13), in chats a
// session follows (watch.go) only: the stored
// line becomes "[photo] caption (file: …/photos/<id>.jpg)". Only recent ones
// (photoMaxAge), and files older than photoKeep are deleted.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
)

const (
	photoMaxAge = 2 * 24 * time.Hour
	photoKeep   = 7 * 24 * time.Hour
)

func photosDir() string { return filepath.Join(Dir(), "photos") }

// savePhotoLater downloads a photo and adds its file to the stored line.
func (r *Runner) savePhotoLater(cli *whatsmeow.Client, chat, id, line string, img *waE2E.ImageMessage) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		data, err := cli.Download(ctx, img)
		if err != nil {
			r.Log("whatsapp: photo not saved: %v", err)
			return
		}
		_ = os.MkdirAll(photosDir(), 0o700)
		ext := ".jpg"
		if strings.Contains(img.GetMimetype(), "png") {
			ext = ".png"
		}
		f := filepath.Join(photosDir(), strings.NewReplacer("/", "_", ":", "_").Replace(id)+ext)
		if err := os.WriteFile(f, data, 0o600); err != nil {
			return
		}
		updateRecord(chat, id, line+" (file: "+f+")")
		cleanOldPhotos()
	}()
}

func cleanOldPhotos() {
	entries, _ := os.ReadDir(photosDir())
	for _, e := range entries {
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > photoKeep {
			_ = os.Remove(filepath.Join(photosDir(), e.Name()))
		}
	}
}

func watched(chat string) bool { _, ok := ReadWatches()[chat]; return ok }
