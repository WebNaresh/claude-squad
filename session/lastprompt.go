package session

import (
	"bufio"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// SessionOfPid reads the chat id of the Claude process with this pid from
// ~/.claude/sessions/<pid>.json ("" if unknown).
func SessionOfPid(pid int) string {
	home, err := os.UserHomeDir()
	if err != nil || pid <= 0 {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(home, ".claude", "sessions", strconv.Itoa(pid)+".json"))
	if err != nil {
		return ""
	}
	var s struct {
		SessionID string `json:"sessionId"`
	}
	_ = json.Unmarshal(data, &s)
	return s.SessionID
}

// LastUnsent returns the chat's last typed message when Claude never
// answered it (only API error messages came after), for refilling the
// prompt after "Resend your message". ok is false when there is none, e.g.
// the failed send was an answer to Claude's question.
func LastUnsent(sessionID string) (text string, ok bool) {
	f := openTranscriptEnd(sessionID)
	if f == nil {
		return "", false
	}
	defer f.Close()
	return lastUnsentIn(f)
}

// interruptedMark starts the line Claude Code records when the user presses Esc.
const interruptedMark = "[Request interrupted by user"

// openTranscriptEnd opens a chat's transcript near its end, or returns nil.
func openTranscriptEnd(sessionID string) *os.File {
	p := transcriptPath(sessionID)
	if p == "" {
		return nil
	}
	f, err := os.Open(p)
	if err != nil {
		return nil
	}
	const tail = 4 << 20 // the end of a long transcript is enough
	if st, err := f.Stat(); err == nil && st.Size() > tail {
		_, _ = f.Seek(st.Size()-tail, io.SeekStart)
	}
	return f
}

// TurnFinished reports whether Claude ended its turn in this chat and nothing
// but commands came after. A tool result, a typed message or a background
// task's report after it means there is work to continue.
func TurnFinished(sessionID string) bool {
	f := openTranscriptEnd(sessionID)
	if f == nil {
		return false
	}
	defer f.Close()
	return turnFinishedIn(f)
}

func turnFinishedIn(r io.Reader) bool {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	finished := false
	for sc.Scan() {
		var d struct {
			Type     string `json:"type"`
			IsMeta   bool   `json:"isMeta"`
			APIError bool   `json:"isApiErrorMessage"`
			Message  struct {
				StopReason string          `json:"stop_reason"`
				Content    json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(sc.Bytes(), &d) != nil {
			continue
		}
		switch d.Type {
		case "assistant":
			if !d.APIError {
				finished = d.Message.StopReason == "end_turn"
			}
		case "user":
			s, _ := typedText(d.Message.Content)
			s = strings.TrimSpace(s)
			if strings.HasPrefix(s, interruptedMark) {
				finished = true // stopped by the user: not for the runner to go on
				continue
			}
			if !d.IsMeta && !strings.HasPrefix(s, "<command-") && !strings.HasPrefix(s, "<local-command-") {
				finished = false
			}
		}
	}
	return finished
}

func lastUnsentIn(r io.Reader) (string, bool) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	text, ok := "", false
	for sc.Scan() {
		var d struct {
			Type     string `json:"type"`
			IsMeta   bool   `json:"isMeta"`
			APIError bool   `json:"isApiErrorMessage"`
			Message  struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if json.Unmarshal(sc.Bytes(), &d) != nil {
			continue
		}
		switch d.Type {
		case "user":
			if d.IsMeta {
				continue
			}
			s, typed := typedText(d.Message.Content)
			if !typed {
				continue // tool results and answers to questions
			}
			if strings.HasPrefix(s, interruptedMark) {
				text, ok = "", false // the user stopped it with Esc
				continue
			}
			if t := strings.TrimSpace(s); t != "" && !strings.HasPrefix(t, "<") {
				text, ok = s, true // "<command-name>…", "<local-command-…>" are not typed messages
			}
		case "assistant":
			if !d.APIError {
				text, ok = "", false // answered
			}
		}
	}
	return text, ok
}

var imageTag = regexp.MustCompile(`\[Image #\d+\]\s*`)

// typedText returns the text of a message the user typed: plain text, or a
// list of text and pasted images (the images can't be put back, so their
// "[Image #N]" tags are dropped). A list holding a tool result is Claude's
// tool output or an answer to its question, not typed.
func typedText(raw json.RawMessage) (string, bool) {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s, true
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) != nil {
		return "", false
	}
	var texts []string
	for _, p := range parts {
		switch p.Type {
		case "tool_result":
			return "", false
		case "text":
			texts = append(texts, p.Text)
		}
	}
	if len(texts) == 0 {
		return "", false
	}
	return strings.TrimSpace(imageTag.ReplaceAllString(strings.Join(texts, "\n"), "")), true
}
