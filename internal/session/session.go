// Package session writes every session to a JSONL log and reads it back to resume.
package session

import (
	"bufio"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// Log is one session's log file.
type Log struct {
	mu   sync.Mutex
	f    *os.File
	Path string
}

type record struct {
	T    time.Time         `json:"t"`
	Kind string            `json:"kind"`
	Msg  *provider.Message `json:"msg,omitempty"`
	Data any               `json:"data,omitempty"`
}

// New starts a new session log in dir.
func New(dir string) (*Log, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	// Each conversation gets a file of its own, even two started in the
	// same second: the name moves on a second (it is when it started).
	t := time.Now()
	for i := 0; ; i++ {
		p := filepath.Join(dir, t.Add(time.Duration(i)*time.Second).Format("2006-01-02T15-04-05")+".jsonl")
		f, err := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_APPEND|os.O_WRONLY, 0o600)
		if errors.Is(err, fs.ErrExist) && i < 60 {
			continue
		}
		if err != nil {
			return nil, err
		}
		return &Log{f: f, Path: p}, nil
	}
}

// Append continues an existing session log.
func Append(path string) (*Log, error) {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	return &Log{f: f, Path: path}, nil
}

// Message records a chat message (images are not stored).
func (l *Log) Message(m provider.Message) {
	if l == nil {
		return
	}
	if parts, ok := m.Content.([]provider.Part); ok {
		var keep []provider.Part
		for _, p := range parts {
			if p.Type == "image_url" {
				keep = append(keep, provider.Part{Type: "text", Text: "[image]"})
				continue
			}
			keep = append(keep, p)
		}
		m.Content = keep
	}
	l.write(record{T: time.Now(), Kind: "message", Msg: &m})
}

// Event records anything else (mode changes, approvals, stats).
func (l *Log) Event(kind string, data any) {
	if l == nil {
		return
	}
	l.write(record{T: time.Now(), Kind: kind, Data: data})
}

// Reset marks that the conversation was replaced (after compaction).
func (l *Log) Reset(msgs []provider.Message) {
	if l == nil {
		return
	}
	l.write(record{T: time.Now(), Kind: "reset"})
	for _, m := range msgs {
		l.Message(m)
	}
}

func (l *Log) write(r record) {
	l.mu.Lock()
	defer l.mu.Unlock()
	b, err := json.Marshal(r)
	if err != nil {
		return
	}
	l.f.Write(append(b, '\n'))
}

// Close closes the log.
func (l *Log) Close() {
	if l != nil {
		l.f.Close()
	}
}

// Info describes a saved session.
type Info struct {
	Path    string
	Started time.Time
	Title   string
	Turns   int
}

// List returns saved sessions in dir, newest first.
func List(dir string) []Info {
	entries, _ := os.ReadDir(dir)
	var out []Info
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		p := filepath.Join(dir, e.Name())
		info := Info{Path: p}
		if t, err := time.ParseInLocation("2006-01-02T15-04-05", strings.TrimSuffix(e.Name(), ".jsonl"), time.Local); err == nil {
			info.Started = t
		}
		// A compaction rewrites the messages it keeps after a reset; reading
		// past resets keeps a compacted session's title and turns, and a
		// kept message is counted once.
		msgs, _ := load(p, false)
		typed := map[string]bool{}
		for _, m := range msgs {
			if m.Role == "user" {
				if s, ok := TypedText(m.Content); ok && !typed[s] {
					typed[s] = true
					if info.Title == "" {
						info.Title = firstLine(s)
					}
					info.Turns++
				}
			}
		}
		if info.Turns > 0 {
			out = append(out, info)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Started.After(out[j].Started) })
	return out
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 60 {
		s = s[:60] + "…"
	}
	return s
}

// Load reads the conversation from a session log.
func Load(path string) ([]provider.Message, error) { return load(path, true) }

// load reads a session's messages; with resets false it keeps the messages a
// compaction replaced, which is what the list of sessions describes.
func load(path string, resets bool) ([]provider.Message, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var msgs []provider.Message
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for sc.Scan() {
		var r struct {
			Kind string          `json:"kind"`
			Msg  json.RawMessage `json:"msg"`
		}
		if json.Unmarshal(sc.Bytes(), &r) != nil {
			continue
		}
		switch r.Kind {
		case "reset":
			if resets {
				msgs = nil
			}
		case "message":
			var m provider.Message
			if json.Unmarshal(r.Msg, &m) == nil {
				// content decodes as string or []any; turn parts back into text
				if arr, ok := m.Content.([]any); ok {
					var b strings.Builder
					for _, x := range arr {
						if pm, ok := x.(map[string]any); ok {
							if t, ok := pm["text"].(string); ok {
								b.WriteString(t)
							}
						}
					}
					m.Content = b.String()
				}
				msgs = append(msgs, m)
			}
		}
	}
	return msgs, sc.Err()
}

// FlatText joins a message's content into one text; pictures read "[image]".
func FlatText(content any) string {
	switch c := content.(type) {
	case string:
		return c
	case []provider.Part:
		var b strings.Builder
		for _, p := range c {
			if p.Type == "image_url" {
				b.WriteString("[image]")
				continue
			}
			b.WriteString(p.Text)
		}
		return b.String()
	case []any:
		var b strings.Builder
		for _, x := range c {
			if pm, ok := x.(map[string]any); ok {
				if t, ok := pm["text"].(string); ok {
					b.WriteString(t)
				} else if pm["type"] == "image_url" {
					b.WriteString("[image]")
				}
			}
		}
		return b.String()
	}
	return ""
}

// TypedText returns what the user typed in a user message: notes from Kyro
// (they start with "[") give false, and attached files and images in front
// of the message are left out.
func TypedText(content any) (string, bool) {
	s := StripNotes(FlatText(content))
	for strings.HasPrefix(s, "[Attached ") {
		nl := strings.IndexByte(s, '\n')
		if nl < 0 {
			return "", false
		}
		s = s[nl+1:]
		switch {
		case strings.HasPrefix(s, "[image]"):
			s = s[len("[image]"):]
		case strings.HasPrefix(s, "```"):
			fence := s[:len(s)-len(strings.TrimLeft(s, "`"))]
			end := strings.Index(s, "\n"+fence+"\n")
			if end < 0 {
				return "", false // nothing typed after the attachments
			}
			s = s[end+len(fence)+2:]
		default:
			return "", false
		}
		s = strings.TrimLeft(s, "\n")
	}
	s = strings.TrimSpace(s)
	if s == "" || strings.HasPrefix(s, "[") {
		return "", false
	}
	return s, true
}

// NoteOpen and NoteClose wrap the notes Kyro adds to a message for the model
// (guidance, hook context); they are not part of what the user typed.
const (
	NoteOpen  = "<system-reminder>"
	NoteClose = "</system-reminder>"
)

// StripNotes removes the notes Kyro added at the end of a message.
func StripNotes(s string) string {
	if i := strings.Index(s, "\n\n"+NoteOpen); i >= 0 {
		return s[:i]
	}
	return s
}
