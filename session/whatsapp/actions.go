package whatsapp

// Edit, delete-for-everyone and files (user, 2026-12-13: "give our WhatsApp
// edit, and dig out the other things WhatsApp can do"). Like sends they go
// through the outbox to the runner, which owns the one connection, and each
// still needs the user's yes in the session (whatsapp skill).

import (
	"context"
	"fmt"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

// maxFile: WhatsApp takes up to 100 MB documents; keep well under.
const maxFile = 64 << 20

// QueueEdit replaces the text of a message cs sent (within WhatsApp's edit
// window).
func QueueEdit(to, id, text string, wait time.Duration) (Result, error) {
	if strings.TrimSpace(text) == "" {
		return Result{}, fmt.Errorf("empty message")
	}
	return queue(withSession(Outgoing{To: to, Action: "edit", TargetID: id, Text: text}), wait)
}

// QueueDelete deletes one of the user's messages for everyone.
func QueueDelete(to, id string, wait time.Duration) (Result, error) {
	return queue(withSession(Outgoing{To: to, Action: "delete", TargetID: id}), wait)
}

// QueueFile sends a photo (jpg/png/webp) or any other file as a document,
// with an optional caption.
func QueueFile(to, path, caption string, wait time.Duration) (Result, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return Result{}, err
	}
	st, err := os.Stat(abs)
	if err != nil {
		return Result{}, fmt.Errorf("no file %s", path)
	}
	if secretFile(abs) {
		return Result{}, fmt.Errorf("%s looks like a secret (keys, .env, credentials): never sent on WhatsApp", filepath.Base(abs))
	}
	if st.IsDir() || st.Size() == 0 || st.Size() > maxFile {
		return Result{}, fmt.Errorf("%s: not a file, empty, or over 64 MB", path)
	}
	return queue(withSession(Outgoing{To: to, Action: "file", File: abs, Text: caption}), wait)
}

func withSession(o Outgoing) Outgoing {
	dir, _ := os.Getwd()
	o.Tile, o.Dir, o.Session = CurrentTile(), dir, os.Getenv("CLAUDE_CODE_SESSION_ID")
	return o
}

// sendAction does an edit, delete or file send for the runner. It returns
// the stored line for the chat, and the message id ("" when nothing new).
func (r *Runner) sendAction(ctx context.Context, cli *whatsmeow.Client, jid types.JID, m Outgoing) (string, string, error) {
	chat := jid.ToNonAD().String()
	switch m.Action {
	case "edit":
		_, err := cli.SendMessage(ctx, jid, cli.BuildEdit(jid, m.TargetID, &waE2E.Message{Conversation: proto.String(m.Text)}))
		if err == nil {
			updateRecord(chat, m.TargetID, m.Text+" (edited)")
		}
		return "", "", err
	case "delete":
		// Own message: the sender is left empty.
		_, err := cli.SendMessage(ctx, jid, cli.BuildRevoke(jid, types.EmptyJID, m.TargetID))
		if err == nil {
			updateRecord(chat, m.TargetID, "[deleted for everyone]")
		}
		return "", "", err
	case "file":
		data, err := os.ReadFile(m.File)
		if err != nil {
			return "", "", err
		}
		mt := mime.TypeByExtension(strings.ToLower(filepath.Ext(m.File)))
		if mt == "" {
			mt = http.DetectContentType(data)
		}
		name := filepath.Base(m.File)
		var msg *waE2E.Message
		line := ""
		if strings.HasPrefix(mt, "image/") && (strings.Contains(mt, "jpeg") || strings.Contains(mt, "png") || strings.Contains(mt, "webp")) {
			up, err := cli.Upload(ctx, data, whatsmeow.MediaImage)
			if err != nil {
				return "", "", fmt.Errorf("upload: %w", err)
			}
			msg = &waE2E.Message{ImageMessage: &waE2E.ImageMessage{
				URL: proto.String(up.URL), DirectPath: proto.String(up.DirectPath), MediaKey: up.MediaKey,
				Mimetype: proto.String(mt), FileEncSHA256: up.FileEncSHA256, FileSHA256: up.FileSHA256,
				FileLength: proto.Uint64(uint64(len(data))), Caption: proto.String(m.Text),
			}}
			line = "[photo] " + m.Text
		} else {
			up, err := cli.Upload(ctx, data, whatsmeow.MediaDocument)
			if err != nil {
				return "", "", fmt.Errorf("upload: %w", err)
			}
			msg = &waE2E.Message{DocumentMessage: &waE2E.DocumentMessage{
				URL: proto.String(up.URL), DirectPath: proto.String(up.DirectPath), MediaKey: up.MediaKey,
				Mimetype: proto.String(mt), FileEncSHA256: up.FileEncSHA256, FileSHA256: up.FileSHA256,
				FileLength: proto.Uint64(uint64(len(data))), FileName: proto.String(name), Title: proto.String(name),
				Caption: proto.String(m.Text),
			}}
			line = "[document " + name + "] " + m.Text
		}
		resp, err := cli.SendMessage(ctx, jid, msg)
		if err != nil {
			return "", "", err
		}
		return strings.TrimSpace(line), resp.ID, nil
	}
	return "", "", fmt.Errorf("unknown action %q", m.Action)
}

// secretFile: files that must never leave the Mac by WhatsApp.
func secretFile(path string) bool {
	base := strings.ToLower(filepath.Base(path))
	if strings.HasPrefix(base, ".env") || strings.HasPrefix(base, "id_") || strings.Contains(base, "credential") ||
		strings.Contains(base, "secret") || strings.Contains(base, "token") {
		return true
	}
	for _, ext := range []string{".pem", ".key", ".p12", ".pfx", ".keychain", ".keychain-db", ".kdbx"} {
		if strings.HasSuffix(base, ext) {
			return true
		}
	}
	for _, dir := range []string{"/.ssh/", "/.aws/", "/.gnupg/", "/.claude-squad/accounts/"} {
		if strings.Contains(path, dir) {
			return true
		}
	}
	return false
}
