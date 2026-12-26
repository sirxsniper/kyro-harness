// Package coretest drives Kyro Desktop's session core (cmd/kyro built with
// the desktop tag) over its wire protocol, without a window: it builds the
// core once, makes a throwaway home whose settings name a fake model server
// (package fakemodel), starts a core in a throwaway project, and keeps the
// session's transcript and state as the window's store keeps them, so a
// test sends commands and waits for items, prompts and state as a user of
// the window would see them.
//
// Nothing here touches the user's own folders: every core gets
// KYRO_DESKTOP_HOME, USERPROFILE and HOME inside a throwaway folder, and
// KYRO_HOME is never passed on.
package coretest

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/desktop/wire"
)

// RepoRoot is the repository's root folder (Kyro Code's module).
func RepoRoot() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
}

var (
	buildOnce sync.Once
	builtExe  string
	buildErr  error
	buildDir  string
)

// CoreExe is the session core's program: $KD_CORE when set, else cmd/kyro
// built with the desktop tag once per test run into a temporary folder
// (Cleanup removes it).
func CoreExe(t testing.TB) string {
	t.Helper()
	if p := os.Getenv("KD_CORE"); p != "" {
		return p
	}
	buildOnce.Do(func() {
		buildDir, buildErr = os.MkdirTemp("", "kd-coretest-")
		if buildErr != nil {
			return
		}
		name := "kyro-desktop-core"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		builtExe = filepath.Join(buildDir, name)
		goExe := filepath.Join(runtime.GOROOT(), "bin", "go")
		if _, err := exec.LookPath(goExe); err != nil {
			goExe = "go"
		}
		cmd := exec.Command(goExe, "build", "-tags", "desktop", "-trimpath", "-o", builtExe, "./cmd/kyro")
		cmd.Dir = RepoRoot()
		out, err := cmd.CombinedOutput()
		if err != nil {
			buildErr = fmt.Errorf("building the core: %v\n%s", err, out)
		}
	})
	if buildErr != nil {
		t.Fatal(buildErr)
	}
	return builtExe
}

// Cleanup removes the core built for this run; call it from TestMain.
func Cleanup() {
	if buildDir != "" {
		os.RemoveAll(buildDir)
	}
}

// Server is a model server as settings.json names it.
type Server struct {
	Name    string // "fake"
	URL     string // its base URL, http://127.0.0.1:<port>/v1
	KeyEnv  string // the variable its key is read from ("" none)
	Preset  string // "custom" (any server by address) by default
	Kind    string // "openai" by default
	Options map[string]bool
}

// HomeOptions shape a throwaway home.
type HomeOptions struct {
	// Servers are the model servers settings.json lists (the first is
	// the one Model is on).
	Servers []Server
	// Model is the chosen model's id on the first server ("": none, so
	// the session asks for one).
	Model string
	// Vision and Subagent are the vision and subagent models
	// ("server/id"), if any.
	Vision, Subagent string
	// Trust: the project folder is trusted already (no trust question).
	Trust bool
	// Settings are more settings.json fields (mode, effort, alerts …).
	Settings map[string]any
	// NoSettings writes no settings.json at all (a first start: the
	// connect step).
	NoSettings bool
	// Files are written into the project folder (relative paths).
	Files map[string]string
	// Git makes the project a git repository with one commit.
	Git bool
}

// Home is a throwaway home and project for one test.
type Home struct {
	Root    string // everything of this test, removed after it
	Dir     string // the app's home folder (KYRO_DESKTOP_HOME)
	User    string // the user's profile folder the core sees
	Project string // the session's folder
}

// NewHome makes a throwaway home and project in t.TempDir.
func NewHome(t testing.TB, o HomeOptions) *Home {
	t.Helper()
	root := t.TempDir()
	h := &Home{Root: root, Dir: filepath.Join(root, "home"), User: filepath.Join(root, "user"), Project: filepath.Join(root, "project")}
	for _, d := range []string{h.Dir, h.User, h.Project} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if !o.NoSettings {
		WriteSettings(t, h.Dir, o)
	}
	if o.Trust {
		trust := map[string]string{h.Project: time.Now().Format(time.RFC3339)}
		b, _ := json.MarshalIndent(trust, "", "  ")
		if err := os.WriteFile(filepath.Join(h.Dir, "trusted.json"), append(b, '\n'), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for rel, text := range o.Files {
		p := filepath.Join(h.Project, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o700)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if o.Git {
		for _, args := range [][]string{
			{"init", "-q", "-b", "main"},
			{"-c", "user.name=Kyro Test", "-c", "user.email=test@example.invalid", "add", "-A"},
			{"-c", "user.name=Kyro Test", "-c", "user.email=test@example.invalid", "commit", "-q", "--allow-empty", "-m", "start"},
		} {
			cmd := exec.Command("git", args...)
			cmd.Dir = h.Project
			cmd.Env = append(os.Environ(), "HOME="+h.User, "USERPROFILE="+h.User, "GIT_CONFIG_NOSYSTEM=1")
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v\n%s", args, err, out)
			}
		}
	}
	return h
}

// WriteSettings writes settings.json into a home folder as the engine
// writes it: the servers, the chosen model, and the other fields given.
func WriteSettings(t testing.TB, dir string, o HomeOptions) {
	t.Helper()
	var provs []map[string]any
	for _, s := range o.Servers {
		p := map[string]any{"name": s.Name, "kind": cmpOr(s.Kind, "openai"), "base_url": s.URL, "preset": cmpOr(s.Preset, "custom")}
		if s.KeyEnv != "" {
			p["key_env"] = s.KeyEnv
		}
		if len(s.Options) > 0 {
			p["options"] = s.Options
		}
		provs = append(provs, p)
	}
	set := map[string]any{"providers": provs}
	if o.Model != "" && len(o.Servers) > 0 {
		set["model"] = map[string]string{"provider": o.Servers[0].Name, "model": o.Model}
	} else {
		set["model"] = map[string]string{"provider": "", "model": ""}
	}
	ref := func(s string) map[string]string {
		server, id, _ := strings.Cut(s, "/")
		return map[string]string{"provider": server, "model": id}
	}
	if o.Vision != "" {
		set["vision_model"] = ref(o.Vision)
	}
	if o.Subagent != "" {
		set["subagent_model"] = ref(o.Subagent)
	}
	for k, v := range o.Settings {
		set[k] = v
	}
	b, _ := json.MarshalIndent(set, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), append(b, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// Env is a core's environment for a home: this process's, with the
// home, the profile and the temporary folders inside the test's folder,
// and Kyro Code's own home variable left out.
func (h *Home) Env(extra ...string) []string {
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		switch strings.ToUpper(k) {
		case "KYRO_HOME", "KYRO_DESKTOP_HOME", "USERPROFILE", "HOME", "KYRO_KILL_SCOPE", "KYRO_DESKTOP_CDP_PORT":
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "KYRO_DESKTOP_HOME="+h.Dir, "USERPROFILE="+h.User, "HOME="+h.User, "KYRO_KILL_SCOPE="+h.Root)
	return append(env, extra...)
}

// Item is one transcript item.
type Item struct {
	ID     string         `json:"id"`
	Kind   string         `json:"kind"`
	Parent string         `json:"parent,omitempty"`
	Fields map[string]any `json:"fields"`
}

// Str is a string field ("" when missing or not a string; a blob's preview).
func (it Item) Str(name string) string {
	switch v := it.Fields[name].(type) {
	case string:
		return v
	case map[string]any:
		if p, ok := v["preview"].(string); ok {
			return p
		}
	}
	return ""
}

// Resolved reports whether a prompt item has been answered.
func (it Item) Resolved() bool { _, ok := it.Fields["resolved"]; return ok }

// IsPrompt reports whether the item is a prompt.
func (it Item) IsPrompt() bool {
	switch it.Kind {
	case "permission", "question", "field", "picker":
		return true
	}
	return false
}

// Options are a prompt's choices: id → label.
func (it Item) Options() []Option {
	raw, _ := it.Fields["options"].([]any)
	var out []Option
	for _, o := range raw {
		m, _ := o.(map[string]any)
		id, _ := m["id"].(string)
		label, _ := m["label"].(string)
		out = append(out, Option{ID: id, Label: label})
	}
	return out
}

// Option is one choice of a prompt.
type Option struct{ ID, Label string }

// Ack is a command's result.
type Ack struct {
	CommandID string          `json:"command_id"`
	Status    string          `json:"status"`
	What      string          `json:"what"`
	Message   string          `json:"message"`
	PromptID  string          `json:"prompt_id"`
	Text      *string         `json:"text"`
	Result    json.RawMessage `json:"result"`
	Lines     []struct {
		Level string `json:"level"`
		Text  string `json:"text"`
	} `json:"lines"`
	Raw json.RawMessage `json:"-"`
}

// Session is one running core and what it has shown.
type Session struct {
	t     testing.TB
	cmd   *exec.Cmd
	stdin io.WriteCloser
	home  *Home

	mu      sync.Mutex
	changed chan struct{} // closed and replaced on every change
	items   []Item
	state   map[string]json.RawMessage
	acks    map[string]Ack
	hello   wire.Out
	alerts  []wire.Out
	bye     *wire.Out
	exited  bool
	exitErr error
	frames  int // events frames
	events  int // events in them
	appends int // item_append events
	log     strings.Builder
	next    int
	stderr  *os.File
}

// StartOptions shape a core's start.
type StartOptions struct {
	// Args are more of the core's flags (after -C <project>): --mode,
	// --resume, -c, --model …
	Args []string
	// Env adds variables to the core's environment.
	Env []string
	// First is the session's first message (handed over in a file, as the
	// window does).
	First string
	// Folder is the session's folder (default the home's project).
	Folder string
}

// Start starts a core for a home. The core ends when the test ends.
func Start(t testing.TB, h *Home, o StartOptions) *Session {
	t.Helper()
	exe := CoreExe(t)
	folder := cmpOr(o.Folder, h.Project)
	args := append([]string{"-C", folder}, o.Args...)
	if o.First != "" {
		p := filepath.Join(h.Root, "first-"+strconv.FormatInt(time.Now().UnixNano(), 36)+".txt")
		if err := os.WriteFile(p, []byte(o.First), 0o600); err != nil {
			t.Fatal(err)
		}
		args = append(args, "--desktop-first", p)
	}
	cmd := exec.Command(exe, args...)
	cmd.Dir = folder
	cmd.Env = h.Env(o.Env...)
	hideWindow(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(h.Root, "core-"+strconv.FormatInt(time.Now().UnixNano(), 36)+".log")
	errf, err := os.Create(logPath)
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = errf
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	s := &Session{t: t, cmd: cmd, stdin: in, home: h, changed: make(chan struct{}), state: map[string]json.RawMessage{}, acks: map[string]Ack{}, stderr: errf}
	go s.read(out)
	t.Cleanup(func() {
		s.Close()
		if t.Failed() {
			b, _ := os.ReadFile(logPath)
			if len(b) > 0 {
				t.Logf("the core's log:\n%s", tail(string(b), 4000))
			}
			t.Logf("the session's items:\n%s", s.Dump())
		}
	})
	return s
}

func tail(s string, n int) string {
	if len(s) > n {
		return "…" + s[len(s)-n:]
	}
	return s
}

// read takes the core's frames until it ends.
func (s *Session) read(out io.Reader) {
	r := bufio.NewReaderSize(out, 1<<20)
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			s.frame(line)
		}
		if err != nil {
			break
		}
	}
	err := s.cmd.Wait()
	s.stderr.Close()
	s.mu.Lock()
	s.exited, s.exitErr = true, err
	s.notify()
	s.mu.Unlock()
}

func (s *Session) notify() {
	close(s.changed)
	s.changed = make(chan struct{})
}

func (s *Session) frame(line []byte) {
	var f wire.Out
	if err := json.Unmarshal(line, &f); err != nil {
		s.mu.Lock()
		fmt.Fprintf(&s.log, "not a frame: %s\n", line)
		s.mu.Unlock()
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch f.T {
	case wire.Hello:
		s.hello = f
	case wire.Events:
		s.frames++
		for _, ev := range f.Events {
			s.events++
			s.apply(ev)
		}
	case wire.Alert:
		s.alerts = append(s.alerts, f)
	case wire.Bye:
		b := f
		s.bye = &b
	}
	s.notify()
}

// apply applies one event as the window's store does (reduce.ts).
func (s *Session) apply(raw json.RawMessage) {
	var ev struct {
		Type    string                     `json:"type"`
		ID      string                     `json:"id"`
		Kind    string                     `json:"kind"`
		Parent  string                     `json:"parent"`
		Fields  map[string]any             `json:"fields"`
		Field   string                     `json:"field"`
		Text    string                     `json:"text"`
		Items   []Item                     `json:"items"`
		State   map[string]json.RawMessage `json:"state"`
		Command string                     `json:"command_id"`
	}
	if json.Unmarshal(raw, &ev) != nil {
		return
	}
	switch ev.Type {
	case "snapshot":
		s.items = nil
		for _, it := range ev.Items {
			if it.Fields == nil {
				it.Fields = map[string]any{}
			}
			s.items = append(s.items, it)
		}
		s.state = map[string]json.RawMessage{}
		for k, v := range ev.State {
			s.state[k] = v
		}
	case "item_add":
		it := Item{ID: ev.ID, Kind: ev.Kind, Parent: ev.Parent, Fields: ev.Fields}
		if it.Fields == nil {
			it.Fields = map[string]any{}
		}
		for i := range s.items {
			if s.items[i].ID == ev.ID {
				s.items[i] = it
				return
			}
		}
		s.items = append(s.items, it)
	case "item_update":
		for i := range s.items {
			if s.items[i].ID == ev.ID {
				for k, v := range ev.Fields {
					if v == nil {
						delete(s.items[i].Fields, k)
					} else {
						s.items[i].Fields[k] = v
					}
				}
				return
			}
		}
	case "item_append":
		s.appends++
		for i := range s.items {
			if s.items[i].ID == ev.ID {
				cur, _ := s.items[i].Fields[ev.Field].(string)
				s.items[i].Fields[ev.Field] = cur + ev.Text
				return
			}
		}
	case "item_remove":
		s.items = without(s.items, map[string]bool{ev.ID: true})
	case "item_truncate":
		from := -1
		for i, it := range s.items {
			if it.ID == ev.ID && it.Parent == "" {
				from = i
				break
			}
		}
		if from < 0 {
			return
		}
		gone := map[string]bool{}
		for _, it := range s.items[from:] {
			if it.Parent == "" {
				gone[it.ID] = true
			}
		}
		s.items = without(s.items, gone)
	case "state":
		var parts map[string]json.RawMessage
		json.Unmarshal(raw, &parts)
		delete(parts, "type")
		for k, v := range parts {
			s.state[k] = v
		}
	case "command_ack":
		var a Ack
		json.Unmarshal(raw, &a)
		a.Raw = append(json.RawMessage(nil), raw...)
		s.acks[a.CommandID] = a
	}
}

func without(items []Item, gone map[string]bool) []Item {
	var out []Item
	for _, it := range items {
		if gone[it.ID] || (it.Parent != "" && gone[it.Parent]) {
			gone[it.ID] = true
			continue
		}
		out = append(out, it)
	}
	return out
}

// Timeout is how long a wait lasts unless it says otherwise.
var Timeout = 30 * time.Second

// Wait waits until cond holds (it is called under the session's lock with
// the session itself), failing the test after within (0: Timeout).
func (s *Session) Wait(what string, within time.Duration, cond func(*Session) bool) {
	s.t.Helper()
	if within <= 0 {
		within = Timeout
	}
	end := time.NewTimer(within)
	defer end.Stop()
	for {
		s.mu.Lock()
		ok := cond(s)
		ch, exited := s.changed, s.exited
		s.mu.Unlock()
		if ok {
			return
		}
		if exited {
			s.t.Fatalf("the core ended while waiting for %s (%v)", what, s.exitErr)
		}
		select {
		case <-ch:
		case <-end.C:
			s.t.Fatalf("waited %v for %s", within, what)
		}
	}
}

// Ready waits for the core's hello and the session's first snapshot.
func (s *Session) Ready() *Session {
	s.t.Helper()
	s.Wait("the session to start", 60*time.Second, func(s *Session) bool { return s.hello.T != "" && s.state["status"] != nil })
	return s
}

// Hello is the core's first frame.
func (s *Session) Hello() wire.Out { s.mu.Lock(); defer s.mu.Unlock(); return s.hello }

// Items are the transcript's items now.
func (s *Session) Items() []Item {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Item, len(s.items))
	for i, it := range s.items {
		f := make(map[string]any, len(it.Fields))
		for k, v := range it.Fields {
			f[k] = v
		}
		it.Fields = f
		out[i] = it
	}
	return out
}

// find is the newest item that matches (under the lock).
func (s *Session) find(match func(Item) bool) (Item, bool) {
	for i := len(s.items) - 1; i >= 0; i-- {
		if match(s.items[i]) {
			return s.items[i], true
		}
	}
	return Item{}, false
}

// WaitItem waits for an item that matches and returns it (a copy).
func (s *Session) WaitItem(what string, match func(Item) bool) Item {
	s.t.Helper()
	var got Item
	s.Wait(what, 0, func(s *Session) bool {
		it, ok := s.find(match)
		if ok {
			got = copyItem(it)
		}
		return ok
	})
	return got
}

func copyItem(it Item) Item {
	f := make(map[string]any, len(it.Fields))
	for k, v := range it.Fields {
		f[k] = v
	}
	it.Fields = f
	return it
}

// Kind matches items of a kind (and, when given, whose text field holds
// a piece of text).
func Kind(kind string, text ...string) func(Item) bool {
	return func(it Item) bool {
		if it.Kind != kind {
			return false
		}
		for _, t := range text {
			found := false
			for _, f := range []string{"text", "title", "label", "summary", "name"} {
				if strings.Contains(it.Str(f), t) {
					found = true
				}
			}
			if !found {
				return false
			}
		}
		return true
	}
}

// Prompt waits for an open prompt (of a kind, if given) and returns it.
func (s *Session) Prompt(kind ...string) Item {
	s.t.Helper()
	return s.WaitItem("a prompt "+strings.Join(kind, "/"), func(it Item) bool {
		if !it.IsPrompt() || it.Resolved() {
			return false
		}
		return len(kind) == 0 || slicesContains(kind, it.Kind)
	})
}

// OpenPrompt is the open prompt now, if any.
func (s *Session) OpenPrompt() (Item, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	it, ok := s.find(func(it Item) bool { return it.IsPrompt() && !it.Resolved() })
	return copyItem(it), ok
}

func slicesContains(l []string, v string) bool {
	for _, x := range l {
		if x == v {
			return true
		}
	}
	return false
}

// State is a state part, decoded into v.
func (s *Session) State(part string, v any) bool {
	s.mu.Lock()
	raw := s.state[part]
	s.mu.Unlock()
	return raw != nil && json.Unmarshal(raw, v) == nil
}

// Status is the status part's fields.
func (s *Session) Status() map[string]any {
	var m map[string]any
	s.State("status", &m)
	return m
}

// WaitStatus waits until the status part's field has the value.
func (s *Session) WaitStatus(field string, want any) {
	s.t.Helper()
	s.Wait(fmt.Sprintf("status.%s = %v", field, want), 0, func(s *Session) bool {
		var m map[string]any
		if raw := s.state["status"]; raw != nil && json.Unmarshal(raw, &m) == nil {
			return fmt.Sprint(m[field]) == fmt.Sprint(want)
		}
		return false
	})
}

// Idle waits until the session is idle (status.state idle).
func (s *Session) Idle() { s.t.Helper(); s.WaitStatus("state", "idle") }

// Write sends one line to the core.
func (s *Session) Write(v wire.In) {
	s.t.Helper()
	b, _ := json.Marshal(v)
	if _, err := s.stdin.Write(append(b, '\n')); err != nil {
		s.t.Fatalf("writing to the core: %v", err)
	}
}

// Command sends a command (its id is set) and returns the id at once.
func (s *Session) Command(cmd map[string]any, files map[string]string) string {
	s.t.Helper()
	s.mu.Lock()
	s.next++
	id := "t" + strconv.Itoa(s.next)
	s.mu.Unlock()
	c := map[string]any{"id": id, "by": "desktop", "sent_at": time.Now().UTC().Format(time.RFC3339Nano)}
	for k, v := range cmd {
		c[k] = v
	}
	raw, _ := json.Marshal(c)
	s.Write(wire.In{T: wire.Cmd, Cmd: raw, Files: files})
	return id
}

// Send sends a command and waits for its result.
func (s *Session) Send(cmd map[string]any) Ack {
	s.t.Helper()
	return s.AckOf(s.Command(cmd, nil))
}

// AckOf waits for a command's result.
func (s *Session) AckOf(id string) Ack {
	s.t.Helper()
	var a Ack
	s.Wait("the result of "+id, 0, func(s *Session) bool {
		var ok bool
		a, ok = s.acks[id]
		return ok
	})
	return a
}

// Message sends a message and returns its result.
func (s *Session) Message(text string) Ack {
	s.t.Helper()
	return s.Send(map[string]any{"type": "send_message", "text": text})
}

// Run runs a slash command (name without /) and returns its result.
func (s *Session) Run(name, args string) Ack {
	s.t.Helper()
	return s.Send(map[string]any{"type": "run_command", "name": name, "args": args})
}

// Answer answers a prompt with an option.
func (s *Session) Answer(prompt Item, option string, more map[string]any) Ack {
	s.t.Helper()
	c := map[string]any{"type": "answer", "request_id": prompt.ID}
	if option != "" {
		c["option_id"] = option
	}
	for k, v := range more {
		c[k] = v
	}
	return s.Send(c)
}

// Choose answers a prompt with the option whose label starts with label.
func (s *Session) Choose(prompt Item, label string) Ack {
	s.t.Helper()
	for _, o := range prompt.Options() {
		if strings.HasPrefix(strings.ToLower(o.Label), strings.ToLower(label)) || o.ID == label {
			return s.Answer(prompt, o.ID, nil)
		}
	}
	s.t.Fatalf("prompt %s (%s) has no option %q: %+v", prompt.ID, prompt.Kind, label, prompt.Options())
	return Ack{}
}

// Focus says whether the user looks at the session.
func (s *Session) Focus(on bool) { s.Write(wire.In{T: wire.Focus, Focused: on}) }

// Counts are how many frames, events and appends came so far.
func (s *Session) Counts() (frames, events, appends int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.frames, s.events, s.appends
}

// Alerts are the alert frames so far.
func (s *Session) Alerts() []wire.Out {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]wire.Out(nil), s.alerts...)
}

// Quit asks the core to end as /exit does and waits for its bye and exit.
func (s *Session) Quit() wire.Out {
	s.t.Helper()
	s.Write(wire.In{T: wire.Quit})
	s.Wait("the core to end", 20*time.Second, func(s *Session) bool { return s.exited })
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.bye == nil {
		s.t.Fatalf("the core ended without a bye (%v)", s.exitErr)
	}
	return *s.bye
}

// Exited reports whether the core has ended, and how.
func (s *Session) Exited() (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.exited, s.exitErr
}

// Close ends the core: its stdin closes (as when the window goes), and it
// is killed if it has not ended 10 s later.
func (s *Session) Close() {
	s.stdin.Close()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if ok, _ := s.Exited(); ok {
			return
		}
		if time.Now().After(deadline) {
			if s.cmd.Process != nil {
				s.cmd.Process.Kill()
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Dump is the transcript in short, for a failing test's log.
func (s *Session) Dump() string {
	var b strings.Builder
	for _, it := range s.Items() {
		f, _ := json.Marshal(it.Fields)
		line := string(f)
		if len(line) > 300 {
			line = line[:300] + "…"
		}
		fmt.Fprintf(&b, "%s %s %s %s\n", it.ID, it.Kind, it.Parent, line)
	}
	s.mu.Lock()
	b.WriteString(s.log.String())
	if raw := s.state["status"]; raw != nil {
		fmt.Fprintf(&b, "status: %s\n", tail(string(raw), 600))
	}
	s.mu.Unlock()
	return b.String()
}

// ErrNoItem is returned by Find when nothing matches.
var ErrNoItem = errors.New("no such item")

// Find is the newest item that matches now.
func (s *Session) Find(match func(Item) bool) (Item, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if it, ok := s.find(match); ok {
		return copyItem(it), nil
	}
	return Item{}, ErrNoItem
}

// Turn sends a message, waits for the turn it starts to end, and returns
// its turn_end item.
func (s *Session) Turn(text string) Item {
	s.t.Helper()
	id := s.Command(map[string]any{"type": "send_message", "text": text}, nil)
	if a := s.AckOf(id); a.Status != "accepted" || a.What != "started" {
		s.t.Fatalf("%q did not start a turn: %+v", text, a)
	}
	u := s.WaitItem("the message "+id, func(it Item) bool { return it.Kind == "user_message" && it.Fields["command_id"] == id })
	turn := fmt.Sprint(u.Fields["turn"])
	return s.WaitItem("the end of turn "+turn, func(it Item) bool { return it.Kind == "turn_end" && fmt.Sprint(it.Fields["turn"]) == turn })
}

// KnownIssue skips the rest of a test for a fault known and reported
// outside the desktop (the engine's), unless KD_STRICT=1 makes it fail.
func KnownIssue(t testing.TB, what string) {
	t.Helper()
	if os.Getenv("KD_STRICT") == "1" {
		t.Fatal("known issue: " + what)
	}
	t.Skip("known issue (KD_STRICT=1 fails on it): " + what)
}
