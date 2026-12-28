// Package core is a session core's side of Kyro Desktop: the window's
// protocol (package wire) over the core's stdin and stdout, around the
// terminal app's own model running without a screen (tui.RunDesktop). The
// core is cmd/kyro built with the desktop tag; it calls Run where Kyro Code
// calls tui.Run, so everything before it (settings, trust, extensions, the
// session's log, the agent) is the terminal app's own start.
package core

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/desktop/wire"
	"github.com/sirxsniper/kyro-harness/internal/remote"
	"github.com/sirxsniper/kyro-harness/internal/tui"
)

// Options are a core's ends of the protocol.
type Options struct {
	In  io.Reader // commands from the window
	Out io.Writer // frames to the window
	// Blobs is the folder the files the events refer to are written to,
	// each once, named by its SHA-256; the window reads them there.
	Blobs string
	// Root, Home and Version go in the hello frame.
	Root, Home, Version string
	// Every is the shortest time between two events frames (0: 33 ms, at
	// most 30 a second): the changes in between fold into one frame. Idle
	// is that time while the window does not show the session (0: 500 ms).
	Every, Idle time.Duration
	// Next, when set, says the session the user went on to as this one
	// ended (/worktree new): its folder and flags, sent to the window as an
	// open frame before bye (nil args: none).
	Next func() (folder string, args []string)
}

// Run serves one session to the window until it ends: the window asked
// (quit, or its end of the pipe closed), or the program failed.
func Run(b *tui.Bridge, o tui.Options, opt Options) error {
	if opt.Every <= 0 {
		opt.Every = 33 * time.Millisecond
	}
	if opt.Idle <= 0 {
		opt.Idle = 500 * time.Millisecond
	}
	shown := &atomic.Bool{}
	shown.Store(true) // until the window says otherwise
	w := &writer{out: opt.Out}
	hello := wire.Out{T: wire.Hello, Proto: wire.Version, Version: opt.Version, PID: os.Getpid(), Root: opt.Root, Home: opt.Home, Blobs: opt.Blobs}
	if o.Agent != nil {
		hello.Conversation = o.Agent.LogPath()
	}
	w.frame(hello)
	ready := make(chan *tui.DesktopLink, 1)
	d := tui.Desktop{
		Ready: func(l *tui.DesktopLink) { ready <- l },
		Alert: func(title, body string) { w.frame(wire.Out{T: wire.Alert, Title: title, Body: body}) },
		Edit:  func(path string, line int) { w.frame(wire.Out{T: wire.Edit, Path: path, Line: line}) },
	}
	stop := make(chan struct{})
	pumped := make(chan struct{})
	go func() {
		l := <-ready
		go read(opt.In, l, w, shown)
		pump(l.View(), w, opt, shown, stop, pumped)
	}()
	err := tui.RunDesktop(b, o, d)
	close(stop)
	select {
	case <-pumped: // the last changes are out
	case <-time.After(2 * time.Second):
	}
	if opt.Next != nil && err == nil {
		if folder, args := opt.Next(); len(args) > 0 {
			w.frame(wire.Out{T: wire.Open, Folder: folder, Args: args})
		}
	}
	bye := wire.Out{T: wire.Bye, Why: "ended"}
	if err != nil {
		bye.Why, bye.Code = err.Error(), 1
	}
	w.frame(bye)
	return err
}

// writer writes frames, one JSON object a line, whole.
type writer struct {
	mu  sync.Mutex
	out io.Writer
}

func (w *writer) frame(f wire.Out) {
	b, err := marshal(f)
	if err != nil {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.out.Write(append(b, '\n'))
}

// marshal is v's JSON with <, > and & as themselves (a page of HTML or a
// shell command does not grow on the way).
func marshal(v any) ([]byte, error) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), nil
}

// pump sends the view's changes: at most one events frame every
// opt.Every (opt.Idle while the window does not show the session), with
// everything that changed since the last.
func pump(v *remote.View, w *writer, opt Options, shown *atomic.Bool, stop <-chan struct{}, done chan<- struct{}) {
	defer close(done)
	var last time.Time
	for {
		select {
		case <-v.Notify():
		case <-stop:
			flush(v, w, opt)
			return
		}
		every := opt.Every
		if !shown.Load() {
			every = opt.Idle
		}
		if wait := every - time.Since(last); wait > 0 {
			t := time.NewTimer(wait)
			select {
			case <-t.C:
			case <-stop:
				t.Stop()
			}
		}
		flush(v, w, opt)
		last = time.Now()
	}
}

func flush(v *remote.View, w *writer, opt Options) {
	evs := v.Take()
	if len(evs) == 0 {
		return
	}
	if opt.Blobs != "" {
		for sha, b := range remote.Blobs(evs) {
			if b.Data == nil && b.Path != "" {
				copyBlob(opt.Blobs, sha, b.Path) // a file-backed one (a song): from its file
				continue
			}
			writeBlob(opt.Blobs, sha, b.Data)
		}
	}
	raw := make([]json.RawMessage, 0, len(evs))
	for _, ev := range evs {
		if b, err := marshal(ev); err == nil {
			raw = append(raw, b)
		}
	}
	w.frame(wire.Out{T: wire.Events, Events: raw})
}

var shaRE = regexp.MustCompile(`^[0-9a-f]{64}$`)

// writeBlob writes a file the events refer to, once: the name is its
// SHA-256, so a file there is the right one.
func writeBlob(dir, sha string, data []byte) {
	if !shaRE.MatchString(sha) {
		return
	}
	p := filepath.Join(dir, sha)
	if _, err := os.Stat(p); err == nil {
		return
	}
	if os.MkdirAll(dir, 0o700) != nil {
		return
	}
	tmp := p + ".part"
	if os.WriteFile(tmp, data, 0o600) == nil {
		if os.Rename(tmp, p) != nil {
			os.Remove(tmp)
		}
	}
}

// copyBlob copies a file-backed blob's file (a song, an animation, a file
// of a reopened conversation) into the window's cache, once: hashed as it
// is copied, and kept only when its SHA-256 is the one the item names, so
// a file changed or replaced since leaves none (the window shows it as
// gone). A file found wrong is not read again while it stays as it was.
func copyBlob(dir, sha, path string) {
	if !shaRE.MatchString(sha) {
		return
	}
	p := filepath.Join(dir, sha)
	if _, err := os.Stat(p); err == nil {
		return
	}
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		return
	}
	seen := wrongFile{path, st.Size(), st.ModTime()}
	wrongMu.Lock()
	known := wrong[sha] == seen
	wrongMu.Unlock()
	if known {
		return
	}
	if os.MkdirAll(dir, 0o700) != nil {
		return
	}
	in, err := os.Open(path)
	if err != nil {
		return
	}
	defer in.Close()
	tmp := p + ".part"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(out, h), in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil || hex.EncodeToString(h.Sum(nil)) != sha {
		os.Remove(tmp)
		if err == nil {
			wrongMu.Lock()
			wrong[sha] = seen
			wrongMu.Unlock()
		}
		return
	}
	if os.Rename(tmp, p) != nil {
		os.Remove(tmp)
	}
}

// wrongFile is a file whose content was not the SHA-256 its blob named,
// as it stood then.
type wrongFile struct {
	path string
	size int64
	mod  time.Time
}

var (
	wrongMu sync.Mutex
	wrong   = map[string]wrongFile{}
)

// maxLine is the longest command the window sends (a long paste rides in
// a file; a message's own text is at most a few MB).
const maxLine = 64 << 20

// read takes the window's commands until its end of the pipe closes, which
// ends the session as /exit does.
func read(in io.Reader, l *tui.DesktopLink, w *writer, shown *atomic.Bool) {
	r := bufio.NewReaderSize(in, 64<<10)
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > maxLine {
			line = nil
		}
		if len(bytes.TrimSpace(line)) > 0 {
			handle(line, l, w, shown)
		}
		if err != nil {
			if !errors.Is(err, io.EOF) {
				w.frame(wire.Out{T: wire.Alert, Title: "Kyro Desktop", Body: "The window's connection to this session broke: " + err.Error()})
			}
			l.Quit()
			return
		}
	}
}

func handle(line []byte, l *tui.DesktopLink, w *writer, shown *atomic.Bool) {
	var in wire.In
	if json.Unmarshal(line, &in) != nil {
		return
	}
	switch in.T {
	case wire.Cmd:
		var c remote.Command
		if json.Unmarshal(in.Cmd, &c) != nil {
			return
		}
		local(&c, in.Files)
		if c.Type == "desktop.resync" {
			// Another window opened on this session: the transcript and the
			// state again, as a snapshot (every window takes it).
			l.View().Resync()
			if ev, err := ackEvent(remote.Ack{CommandID: c.ID, Status: remote.Accepted}); err == nil {
				w.frame(wire.Out{T: wire.Events, Events: []json.RawMessage{ev}})
			}
			return
		}
		if c.Type == "complete" {
			ack := l.Complete(c)
			if ev, err := ackEvent(ack); err == nil {
				w.frame(wire.Out{T: wire.Events, Events: []json.RawMessage{ev}})
			}
			return
		}
		l.Command(c)
	case wire.Focus:
		shown.Store(in.Focused)
		l.Focus(in.Focused)
	case wire.Quit:
		l.Quit()
	}
}

// local puts the window's own files in the command: a picture or a text
// the window attached or pasted is a file on this computer already, never
// downloaded.
func local(c *remote.Command, files map[string]string) {
	set := func(refs []remote.FileRef) {
		for i := range refs {
			f := &refs[i]
			p := files[f.Blob]
			if p == "" {
				f.Err = errors.New("the window gave no file for it")
				continue
			}
			f.Path = p
		}
	}
	set(c.Attachments)
	set(c.Pastes)
}

// ackEvent is a command's result as its command_ack event.
func ackEvent(a remote.Ack) (json.RawMessage, error) {
	b, err := json.Marshal(a)
	if err != nil {
		return nil, err
	}
	m := map[string]any{}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	m["type"] = "command_ack"
	return marshal(m)
}
