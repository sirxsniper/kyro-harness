// Package session writes every session to a JSONL log and reads it back to resume.
package session

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/picture"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// Log is one session's log file, locked while it is open (see lock.go).
type Log struct {
	mu     sync.Mutex
	f      *os.File
	Path   string
	lock   *fileLock
	images bool // pictures are written as they are (see KeepImages)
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
		lock, _ := takeLock(p) // a file just made is no other Kyro's
		return &Log{f: f, Path: p, lock: lock}, nil
	}
}

// Append continues an existing session log. It gives ErrInUse when another
// Kyro has the session open.
func Append(path string) (*Log, error) {
	lock, err := takeLock(path)
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		lock.release()
		return nil, err
	}
	return &Log{f: f, Path: path, lock: lock}, nil
}

// ID names the conversation the log holds, for a server that keeps each
// conversation's cache by an id: the same each time the log is opened again
// (kyro -c, /resume), another for each log. It is made from the log's path
// and says nothing of it. "" for no log.
func (l *Log) ID() string {
	if l == nil || l.Path == "" {
		return ""
	}
	p := l.Path
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	sum := sha256.Sum256([]byte(filepath.Clean(p)))
	return "kyro-" + hex.EncodeToString(sum[:12])
}

// Message records a chat message. Pictures are written as "[image]" unless
// the log keeps them (KeepImages).
func (l *Log) Message(m provider.Message) {
	if l == nil {
		return
	}
	l.mu.Lock()
	images := l.images
	l.mu.Unlock()
	if parts, ok := m.Content.([]provider.Part); ok && !images {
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

// KeepImages has the log write pictures as they are from now on, so a
// resumed conversation sends them again exactly as they were sent (a server
// that signs its reasoning refuses it after a picture that changed). They
// make the log larger.
func (l *Log) KeepImages(on bool) {
	if l == nil {
		return
	}
	l.mu.Lock()
	l.images = on
	l.mu.Unlock()
}

// HasPictures reports whether any of msgs holds a picture as it is (a
// conversation read back from a log that kept them, see KeepImages).
func HasPictures(msgs ...provider.Message) bool {
	for _, m := range msgs {
		if parts, ok := m.Content.([]provider.Part); ok {
			for _, p := range parts {
				if p.Type == "image_url" {
					return true
				}
			}
		}
	}
	return false
}

// Amend records text added at the end of the last message written (a note
// Kyro gave the model with it before it was sent), so the conversation read
// back is the one the server was sent.
func (l *Log) Amend(text string) {
	if l == nil || text == "" {
		return
	}
	l.write(record{T: time.Now(), Kind: "amend", Data: map[string]string{"text": text}})
}

// System records the system prompt the conversation is sent with, when it
// starts and whenever it changes. A server that signs its reasoning refuses
// that reasoning behind any other prompt, so a resumed conversation is sent
// with the prompt recorded last (SentSystem).
func (l *Log) System(text string) {
	if l == nil || text == "" {
		return
	}
	l.write(record{T: time.Now(), Kind: "system", Data: map[string]string{"text": text}})
}

// SentSystem is the system prompt this log's conversation was last sent
// with; false when none is recorded.
func (l *Log) SentSystem() (string, bool) {
	if l == nil || l.Path == "" {
		return "", false
	}
	return SentSystem(l.Path)
}

// SentSystem is the system prompt the conversation of the session at path
// was last sent with (see Log.System); false when none is recorded.
func SentSystem(path string) (string, bool) {
	raw, ok := LastEvent(path, "system")
	if !ok {
		return "", false
	}
	var d struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &d) != nil || d.Text == "" {
		return "", false
	}
	return d.Text, true
}

// MCPTools records the MCP tools on the list the conversation is sent with,
// when they change. A server that signs its reasoning refuses it behind
// another list of tools, so a resumed conversation lists the same ones
// (SentMCPTools).
func (l *Log) MCPTools(names []string) {
	if l == nil {
		return
	}
	if names == nil {
		names = []string{}
	}
	l.write(record{T: time.Now(), Kind: "mcp_tools", Data: map[string][]string{"listed": names}})
}

// SentMCPTools is the MCP tools on the list this log's conversation was last
// sent with (see MCPTools); nil when none is recorded.
func (l *Log) SentMCPTools() []string {
	if l == nil || l.Path == "" {
		return nil
	}
	names, _ := SentMCPTools(l.Path)
	return names
}

// SentMCPTools is the MCP tools on the list the conversation of the session
// at path was last sent with (see Log.MCPTools); false when none is
// recorded. A list recorded empty is an empty list, not nil.
func SentMCPTools(path string) ([]string, bool) {
	raw, ok := LastEvent(path, "mcp_tools")
	if !ok {
		return nil, false
	}
	var d struct {
		Listed []string `json:"listed"`
	}
	if json.Unmarshal(raw, &d) != nil {
		return nil, false
	}
	if d.Listed == nil {
		d.Listed = []string{}
	}
	return d.Listed, true
}

// Event records anything else (mode changes, approvals, stats).
func (l *Log) Event(kind string, data any) {
	if l == nil {
		return
	}
	l.write(record{T: time.Now(), Kind: kind, Data: data})
}

// Effort records the reasoning level the conversation goes on at, when it
// changes: a reopened session goes on at the last one (SavedEffort).
func (l *Log) Effort(level string) {
	l.Event("effort", map[string]string{"level": level})
}

// SavedEffort is the reasoning level a session log last recorded (see
// Effort); false when it recorded none.
func SavedEffort(path string) (string, bool) {
	raw, ok := LastEvent(path, "effort")
	if !ok {
		return "", false
	}
	var d struct {
		Level *string `json:"level"`
	}
	if json.Unmarshal(raw, &d) != nil || d.Level == nil {
		return "", false
	}
	return *d.Level, true
}

// ReasoningField records that the server streamed model's reasoning in its
// own reasoning_content field, so it reads each reply's reasoning back: a
// reopened session sends it from its first request (HasReasoningField).
func (l *Log) ReasoningField(model string) {
	l.Event("reasoning_field", map[string]string{"model": model})
}

// HasReasoningField reports a session log that recorded ReasoningField for
// model.
func HasReasoningField(path, model string) bool {
	for _, e := range Events(path, "reasoning_field") {
		var d struct {
			Model string `json:"model"`
		}
		if json.Unmarshal(e.Data, &d) == nil && d.Model == model {
			return true
		}
	}
	return false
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
	if err != nil || l.f == nil {
		return
	}
	l.f.Write(append(b, '\n'))
}

// Close closes the log and gives back its lock; closing again does nothing.
func (l *Log) Close() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		return
	}
	l.f.Close()
	l.f = nil
	l.lock.release()
	l.lock = nil
}

// Info describes a saved session.
type Info struct {
	Path    string
	Started time.Time
	Title   string // its name, or its first message
	Named   bool   // the title is a name the user gave it
	Fork    bool   // a fork of another session
	Turns   int
	Files   int    // the files it changed: its edit and write calls', or the most one turn changed as its snapshots saw (commands' writes too), whichever is more
	Text    string // what was said, for searching (the start of it, for a long session)
}

// searchMax is how much of a session's text is kept for searching.
const searchMax = 200_000

// AddEvent writes an event to a saved session (a name given to it later),
// also one open in another Kyro: one line appended does not mix with its own.
func AddEvent(path, kind string, data any) error {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	l := &Log{f: f, Path: path}
	l.Event(kind, data)
	l.Close()
	return nil
}

// Event is one record of a session log that is not a message.
type Event struct {
	T    time.Time
	Data json.RawMessage
}

// LastEvent returns the data of the last record of a kind in a session log.
func LastEvent(path, kind string) (json.RawMessage, bool) {
	e, ok := LastEvents(path, kind)[kind]
	return e.Data, ok
}

// LastEvents returns the last record of each kind in a session log, with
// when it was written; kinds with none are left out.
func LastEvents(path string, kinds ...string) map[string]Event {
	out := map[string]Event{}
	eachEvent(path, kinds, func(kind string, e Event) { out[kind] = e })
	return out
}

// Events returns every record of one kind in a session log, oldest first.
func Events(path, kind string) []Event {
	out, _ := EventsFrom(path, kind, 0)
	return out
}

// EventsFrom is Events for the part of the log from byte offset from on.
// It also returns the offset just past the last whole line it read, to go
// on from later: a line still being written is left for then.
func EventsFrom(path, kind string, from int64) ([]Event, int64) {
	file, err := os.Open(path)
	if err != nil {
		return nil, from
	}
	defer file.Close()
	if _, err := file.Seek(from, io.SeekStart); err != nil {
		return nil, from
	}
	mark := []byte(`"kind":` + strconv.Quote(kind))
	var out []Event
	r := bufio.NewReaderSize(file, 1<<16)
	at := from
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			return out, at // the end, or a last line not yet whole
		}
		at += int64(len(line))
		if !bytes.Contains(line, mark) {
			continue // most lines are messages: only the few that may match are decoded
		}
		var rec struct {
			T    time.Time       `json:"t"`
			Kind string          `json:"kind"`
			Data json.RawMessage `json:"data"`
		}
		if json.Unmarshal(line, &rec) == nil && rec.Kind == kind {
			out = append(out, Event{T: rec.T, Data: rec.Data})
		}
	}
}

// eachEvent calls f with each record of the kinds in a session log, in
// order.
func eachEvent(path string, kinds []string, f func(kind string, e Event)) {
	file, err := os.Open(path)
	if err != nil {
		return
	}
	defer file.Close()
	var marks [][]byte
	for _, k := range kinds {
		marks = append(marks, []byte(`"kind":`+strconv.Quote(k)))
	}
	sc := bufio.NewScanner(file)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for sc.Scan() {
		line := sc.Bytes()
		hit := false
		for _, m := range marks {
			if bytes.Contains(line, m) {
				hit = true
				break
			}
		}
		if !hit {
			continue // most lines are messages: only the few that may match are decoded
		}
		var r struct {
			T    time.Time       `json:"t"`
			Kind string          `json:"kind"`
			Data json.RawMessage `json:"data"`
		}
		if json.Unmarshal(line, &r) != nil {
			continue
		}
		for _, k := range kinds {
			if r.Kind == k {
				f(k, Event{T: r.T, Data: r.Data})
			}
		}
	}
}

// meta reads a session's name (the latest given, "" if none) and whether
// it is a fork of another. Only a record's own kind counts: the same words
// inside a message or a tool's arguments do not.
func meta(path string) (name string, fork bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	for _, line := range bytes.Split(b, []byte("\n")) {
		if !bytes.Contains(line, []byte(`"kind":"fork"`)) && !bytes.Contains(line, []byte(`"kind":"name"`)) {
			continue // most lines are neither; only these few are decoded
		}
		var r struct {
			Kind string `json:"kind"`
			Data struct {
				Name string `json:"name"`
			} `json:"data"`
		}
		if json.Unmarshal(line, &r) != nil {
			continue
		}
		switch r.Kind {
		case "fork":
			fork = true
		case "name":
			name = strings.TrimSpace(r.Data.Name)
		}
	}
	return name, fork
}

// List returns saved sessions in dir, newest first.
func List(dir string) []Info {
	entries, _ := os.ReadDir(dir)
	var out []Info
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		if info, ok := Read(filepath.Join(dir, e.Name())); ok {
			out = append(out, info)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Started.After(out[j].Started) })
	return out
}

// Read describes one saved session, as List does; ok is false for one
// with no turn yet (List leaves those out).
func Read(p string) (info Info, ok bool) {
	info = Info{Path: p}
	if t, err := time.ParseInLocation("2006-01-02T15-04-05", strings.TrimSuffix(filepath.Base(p), ".jsonl"), time.Local); err == nil {
		info.Started = t
	}
	// A compaction rewrites the messages it keeps after a reset; reading
	// past resets keeps a compacted session's title and text.
	msgs, _ := load(p, false)
	var text strings.Builder
	for _, m := range msgs {
		if text.Len() < searchMax && (m.Role == "user" || m.Role == "assistant") {
			t := StripNotes(FlatText(m.Content))
			if !strings.HasPrefix(t, "[Kyro]") && !strings.HasPrefix(t, "[Summary of") {
				text.WriteString(t + "\n")
			}
		}
		if m.Role == "user" && info.Title == "" {
			if s, ok := TypedText(m.Content); ok {
				info.Title = firstLine(s)
			}
		}
	}
	// Then what was done: the commands the model ran, and the machines host
	// mode worked on, so a search finds an ssh or a deploy by its words.
	for _, m := range msgs {
		for _, tc := range m.ToolCalls {
			if text.Len() >= searchMax {
				break
			}
			if tc.Function.Name != "run_shell_command" {
				continue
			}
			var a struct {
				Command string `json:"command"`
			}
			if json.Unmarshal([]byte(tc.Function.Arguments), &a) == nil && strings.TrimSpace(a.Command) != "" {
				text.WriteString("$ " + strings.Join(strings.Fields(a.Command), " ") + "\n")
			}
		}
	}
	eachEvent(p, []string{"host"}, func(_ string, e Event) {
		var target string
		if text.Len() < searchMax && json.Unmarshal(e.Data, &target) == nil && target != "" {
			text.WriteString("host: " + target + "\n")
		}
	})
	info.Text = text.String()
	info.Turns, info.Files = kept(p)
	name, fork := meta(p)
	info.Fork = fork
	if name != "" {
		info.Title, info.Named = name, true
	} else if fork && info.Title != "" {
		info.Title += " (fork)"
	}
	return info, info.Turns > 0
}

// kept counts the messages the user typed that the conversation holds now,
// or that a compaction folded into its summary (each counted once), and the
// files its edit and write calls changed, counted the same way: a reset
// followed by a new summary is a compaction, whose earlier turns and files
// still count; one without (a rewind) took the messages it left out away,
// and the files only they changed. A turn whose snapshots saw more files
// changed (a generator, git checkout, a script the model ran) makes the
// count at least that many: the owner's one turn changed 33 files, 15 of
// them by edit and write (kd-014).
func kept(path string) (turns, files int) {
	f, err := os.Open(path)
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	compacted := map[string]bool{} // typed before a compaction
	var seg, before []string       // typed since the last reset, and in the part before it
	compactedFiles := map[string]bool{}
	segFiles, beforeFiles := map[string]bool{}, map[string]bool{}
	// the most files one turn changed, as its snapshots saw
	segMost, beforeMost, compactedMost := 0, 0, 0
	summary, prev := "", "" // the summary in this part, and in the one before the reset
	newPart := false        // a reset was read, nothing typed after it yet
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for sc.Scan() {
		var r struct {
			Kind string          `json:"kind"`
			Msg  json.RawMessage `json:"msg"`
			Data json.RawMessage `json:"data"`
		}
		if json.Unmarshal(sc.Bytes(), &r) != nil {
			continue
		}
		switch r.Kind {
		case "reset":
			before, seg, prev, summary, newPart = seg, nil, summary, "", true
			beforeFiles, segFiles = segFiles, map[string]bool{}
			beforeMost, segMost = segMost, 0
		case "files": // a turn's end in the file history (review.Event)
			var e struct {
				Op    string `json:"op"`
				Files int    `json:"files"`
			}
			if json.Unmarshal(r.Data, &e) == nil && e.Op == "end" {
				segMost = max(segMost, e.Files)
			}
		case "message":
			var m provider.Message
			if json.Unmarshal(r.Msg, &m) != nil {
				continue
			}
			for _, tc := range m.ToolCalls {
				if tc.Function.Name != "write_file" && tc.Function.Name != "edit" {
					continue
				}
				var a struct {
					Path string `json:"file_path"`
				}
				if json.Unmarshal([]byte(tc.Function.Arguments), &a) == nil && a.Path != "" {
					segFiles[filepath.Clean(a.Path)] = true
				}
			}
			if m.Role != "user" {
				continue
			}
			if arr, ok := m.Content.([]any); ok {
				m.Content = loadParts(arr)
			}
			if t := FlatText(m.Content); strings.HasPrefix(t, "[Summary of the earlier conversation]") {
				if newPart && t != prev {
					// a compaction: the turns before it are in its summary
					for _, s := range before {
						compacted[s] = true
					}
					for f := range beforeFiles {
						compactedFiles[f] = true
					}
					compactedMost = max(compactedMost, beforeMost)
					before, beforeFiles, beforeMost = nil, map[string]bool{}, 0
				}
				summary = t
				continue
			}
			if s, ok := TypedText(m.Content); ok {
				newPart = false
				seg = append(seg, s)
			}
		}
	}
	n := 0
	for s := range compacted {
		if !slices.Contains(seg, s) {
			n++
		}
	}
	seen := map[string]bool{}
	for _, s := range seg {
		if !seen[s] {
			seen[s] = true
			n++
		}
	}
	for f := range segFiles {
		compactedFiles[f] = true
	}
	return n, max(len(compactedFiles), compactedMost, segMost)
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if r := []rune(s); len(r) > 60 {
		s = string(r[:60]) + "…"
	}
	return s
}

// Load reads the conversation from a session log. A tool call left without
// a result (Kyro stopped while it ran) is given one saying it did not run,
// and the results follow their calls in order (closeToolCalls), so servers
// that check the order of messages accept the conversation.
func Load(path string) ([]provider.Message, error) {
	msgs, err := load(path, true)
	return fitPictures(closeToolCalls(msgs)), err
}

// fitPictures scales down the pictures of a conversation read back, as
// they are scaled when first sent (picture.Fit), so one kept from before
// goes again at that size. Two kinds are left as they were: a screenshot,
// which keeps the size it was taken at, and a picture with signed
// reasoning after it, which the server refuses once the picture changed.
func fitPictures(msgs []provider.Message) []provider.Message {
	signed := false
	for i := len(msgs) - 1; i >= 0; i-- {
		if len(msgs[i].Blocks) > 0 {
			signed = true
		}
		parts, ok := msgs[i].Content.([]provider.Part)
		if !ok || signed {
			continue
		}
		var out []provider.Part
		for j, p := range parts {
			if p.Type != "image_url" || p.ImageURL == nil || j > 0 && strings.HasPrefix(parts[j-1].Text, "screenshot of ") {
				continue
			}
			u := picture.FitURL(p.ImageURL.URL)
			if u == p.ImageURL.URL {
				continue
			}
			if out == nil {
				out = append([]provider.Part(nil), parts...)
			}
			out[j].ImageURL = &provider.ImageURL{URL: u}
		}
		if out != nil {
			msgs[i].Content = out
		}
	}
	return msgs
}

// NotRun is the result given to a tool call that never finished.
const NotRun = "Not run: Kyro stopped before this ran."

// closeToolCalls keeps each assistant message with tool calls and its
// results together: right after it, one result for every call, in the
// calls' order. A call with none (Kyro stopped while it ran) gets NotRun;
// a result that answers no call of the message before it is left out, as
// a server refuses a result without its call. Ids are kept as they are.
func closeToolCalls(msgs []provider.Message) []provider.Message {
	var out []provider.Message
	for i := 0; i < len(msgs); i++ {
		m := msgs[i]
		if m.Role == "tool" {
			continue // no call right before it
		}
		out = append(out, m)
		if m.Role != "assistant" || len(m.ToolCalls) == 0 {
			continue
		}
		byID := map[string]provider.Message{}
		var unnamed []provider.Message // results without a call id answer the calls in order
		j := i + 1
		for ; j < len(msgs) && msgs[j].Role == "tool"; j++ {
			if id := msgs[j].ToolCallID; id == "" {
				unnamed = append(unnamed, msgs[j])
			} else if _, dup := byID[id]; !dup {
				byID[id] = msgs[j]
			}
		}
		for _, tc := range m.ToolCalls {
			if r, ok := byID[tc.ID]; ok && tc.ID != "" {
				out = append(out, r)
				delete(byID, tc.ID)
				continue
			}
			if len(unnamed) > 0 {
				out = append(out, unnamed[0])
				unnamed = unnamed[1:]
				continue
			}
			out = append(out, provider.Message{Role: "tool", ToolCallID: tc.ID, Name: tc.Function.Name, Content: NotRun})
		}
		i = j - 1
	}
	return out
}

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
			Data json.RawMessage `json:"data"`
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
				if arr, ok := m.Content.([]any); ok {
					m.Content = loadParts(arr)
				}
				msgs = append(msgs, m)
			}
		case "amend":
			var d struct {
				Text string `json:"text"`
			}
			if json.Unmarshal(r.Data, &d) == nil && len(msgs) > 0 {
				AppendText(&msgs[len(msgs)-1], d.Text)
			}
		}
	}
	return msgs, sc.Err()
}

// SentTimes is when each message the user typed was first written to the
// log, by its text (TypedText's): when it was sent. A compaction or a
// rewind writes the messages it keeps again later, which the first time
// leaves out. Kyro Desktop's sessions view shows it beside each message.
func SentTimes(path string) map[string]time.Time {
	out := map[string]time.Time{}
	f, err := os.Open(path)
	if err != nil {
		return out
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for sc.Scan() {
		var r struct {
			T    time.Time       `json:"t"`
			Kind string          `json:"kind"`
			Msg  json.RawMessage `json:"msg"`
		}
		if json.Unmarshal(sc.Bytes(), &r) != nil || r.Kind != "message" || r.T.IsZero() {
			continue
		}
		var m provider.Message
		if json.Unmarshal(r.Msg, &m) != nil || m.Role != "user" {
			continue
		}
		if arr, ok := m.Content.([]any); ok {
			m.Content = loadParts(arr)
		}
		if s, ok := TypedText(m.Content); ok {
			if _, seen := out[s]; !seen {
				out[s] = r.T
			}
		}
	}
	return out
}

// loadParts is a message's parts as read back: the parts themselves when a
// picture was kept (KeepImages), else their text joined.
func loadParts(arr []any) any {
	var b strings.Builder
	var parts []provider.Part
	pictures := false
	for _, x := range arr {
		pm, ok := x.(map[string]any)
		if !ok {
			continue
		}
		t, _ := pm["text"].(string)
		b.WriteString(t)
		if pm["type"] == "image_url" {
			if iu, ok := pm["image_url"].(map[string]any); ok {
				if u, ok := iu["url"].(string); ok && u != "" {
					pictures = true
					parts = append(parts, provider.Part{Type: "image_url", ImageURL: &provider.ImageURL{URL: u}})
					continue
				}
			}
		}
		typ, _ := pm["type"].(string)
		if typ == "" {
			typ = "text"
		}
		parts = append(parts, provider.Part{Type: typ, Text: t})
	}
	if pictures {
		return parts
	}
	return b.String()
}

// AppendText adds text at the end of a message: to its text, or as a part
// of its own after its parts. It reports false for content of another kind.
func AppendText(m *provider.Message, text string) bool {
	switch c := m.Content.(type) {
	case string:
		m.Content = c + text
		return true
	case []provider.Part:
		m.Content = append(append([]provider.Part(nil), c...), provider.Part{Type: "text", Text: text})
		return true
	}
	return false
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
	NoteOpen  = provider.NoteOpen
	NoteClose = provider.NoteClose
)

// StripNotes removes the notes Kyro added at the end of a message.
func StripNotes(s string) string {
	if i := provider.NoteStart(s); i >= 0 {
		return s[:i]
	}
	return s
}
