package ui

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/desktop/internal/api"
	"github.com/sirxsniper/kyro-harness/desktop/internal/coreproc"
	"github.com/sirxsniper/kyro-harness/internal/desktop/wire"
	"github.com/sirxsniper/kyro-harness/internal/product"
)

// session is one running session core and what the window knows of it.
type session struct {
	info    api.SessionInfo
	project string // the folder it was opened for (its worktree's project with -w)
	core    *coreproc.Core
	state   string // the session's own state from its status part: idle, working, waiting, connecting, no_model
	title   string // its title (the status part's)
	desk    deskTitle
	// focused: the user looks at it; seen when they last did (or it last
	// changed state), for ending it when idle and unseen.
	focused bool
	seen    time.Time
	asked   bool // the window asked it to end
	// waiting are the commands whose results a caller waits on (Complete),
	// by command id.
	waiting map[string]chan api.Event
	nextCmd int
}

// deskTitle is the desktop part's title: idle, working (and its phase),
// needs_you, done.
type deskTitle struct {
	State string `json:"state"`
	Phase string `json:"phase,omitempty"`
}

// OpenSession starts a session core for a folder and a conversation.
func (d *Desktop) OpenSession(req api.OpenSessionRequest) (api.SessionInfo, error) {
	folder, err := folderOf(req.Folder)
	if err != nil {
		return api.SessionInfo{}, err
	}
	d.mu.Lock()
	if d.quitting {
		d.mu.Unlock()
		return api.SessionInfo{}, errors.New("Kyro Desktop is closing")
	}
	// A conversation open in a session already: that session.
	if c := req.Conversation; c != "" && c != "new" && c != "continue" {
		for _, s := range d.sessions {
			if s.info.State != "ended" && (sameFile(s.info.Conversation, c) || strings.HasSuffix(strings.ToLower(s.info.Conversation), strings.ToLower(c)+".jsonl")) {
				info := s.info
				d.mu.Unlock()
				return info, nil
			}
		}
	}
	d.mu.Unlock()
	args, conv := d.openArgs(folder, req)
	return d.start(folder, folder, args, conv, req.Message)
}

// openArgs are a request's core flags and the conversation it resumes
// (its log's path, "" for none known).
func (d *Desktop) openArgs(folder string, req api.OpenSessionRequest) ([]string, string) {
	conv := ""
	if req.Conversation == "continue" {
		// The conversation the user left there, when there is one to go
		// on with; else -c's newest.
		if left := d.leftIn(folder); left != "" {
			req.Conversation = left
		}
	}
	if c := req.Conversation; c != "" && c != "new" && c != "continue" {
		if p, err := filepath.Abs(c); err == nil && strings.HasSuffix(strings.ToLower(p), ".jsonl") {
			conv = p
			if !d.resumable(p) {
				// A session that ended before its first message ("Open it
				// again" on it): --resume finds no conversation without a
				// turn and the core ends with exit status 1, so it goes on in
				// a new one in its folder, as it was.
				d.log.info("%s has no turn yet: a new conversation in its place", filepath.Base(p))
				req.Conversation, conv = "", ""
			}
		}
	}
	return coreArgs(folder, req), conv
}

// resumable says whether a saved conversation can be resumed: --resume
// finds only one with a turn (session.List leaves the others out), so one
// whose session ended before its first message, or one that is gone,
// cannot. What is not known (the engine could not read it) is left to
// --resume.
func (d *Desktop) resumable(path string) bool {
	fi, err := os.Stat(path)
	if err != nil {
		return false
	}
	f := logFile{path: path, size: fi.Size(), mod: fi.ModTime().UnixNano()}
	if e, ok := d.convs.cached(f); ok {
		return e.OK
	}
	for _, e := range d.convs.read([]logFile{f}) {
		return e.OK
	}
	return true
}

// start starts a session core with its flags: for the folder project
// (folder is where it works; a worktree's is made by the core).
func (d *Desktop) start(folder, project string, args []string, conv, message string) (api.SessionInfo, error) {
	if _, err := os.Stat(d.Paths.CoreExe); err != nil {
		return api.SessionInfo{}, fmt.Errorf("the session core is missing (%s): reinstall Kyro Desktop", d.Paths.CoreExe)
	}
	d.mu.Lock()
	if d.quitting {
		d.mu.Unlock()
		return api.SessionInfo{}, errors.New("Kyro Desktop is closing")
	}
	d.next++
	id := sid(d.next)
	d.mu.Unlock()
	logPath := filepath.Join(d.Paths.Logs, time.Now().Format("2006-01-02T15-04-05")+"-"+id+".log")
	s := &session{info: api.SessionInfo{ID: id, Folder: folder, Conversation: conv, State: "starting", Started: time.Now().UnixMilli(), Log: logPath},
		project: project, seen: time.Now(), waiting: map[string]chan api.Event{}}
	first, err := d.firstFile(id, message)
	if err != nil {
		return api.SessionInfo{}, err
	}
	if first != "" {
		args = append(args, "--desktop-first", first)
	}
	core, err := coreproc.Start(coreproc.Spec{Exe: d.Paths.CoreExe, Args: args, Env: d.coreEnv(), Log: logPath},
		func(line []byte) { d.frame(s, line) },
		func(err error) { d.ended(s, err) })
	if err != nil {
		if first != "" {
			os.Remove(first)
		}
		d.log.warn("a session could not start: %v", err)
		return api.SessionInfo{}, err
	}
	d.mu.Lock()
	s.core = core
	s.info.PID = core.PID()
	d.sessions[id] = s
	info := s.info
	d.mu.Unlock()
	d.opened(project)
	d.emit(api.EvSession, api.SessionEvent{Session: id, What: "started", Info: info})
	return info, nil
}

// nextFlags are the flags a core may ask the window to start the next
// session with (/worktree new): the core's own start flags, nothing else.
var nextFlags = map[string]bool{"-w": true, "--resume": true, "--mode": true, "--model": true, "--effort": true, "--sub-model": true, "--agents": true, "--sandbox": true}

// openNext starts the session a session asked for as it ended (/worktree
// new goes on in a worktree): the window shows it (kd:open).
func (d *Desktop) openNext(from *session, folder string, args []string) {
	f, err := folderOf(folder)
	if err != nil {
		d.log.warn("the next session's folder is not there: %v", err)
		return
	}
	for i := 0; i < len(args); i++ {
		name, _, _ := strings.Cut(args[i], "=")
		if !nextFlags[name] {
			d.log.warn("a session asked for a session with the flag %q: refused", name)
			return
		}
		if !strings.Contains(args[i], "=") && name != "-w" && name != "--sandbox" {
			i++ // its value
		}
	}
	d.mu.Lock()
	project := from.project
	d.mu.Unlock()
	info, err := d.start(f, project, append([]string{"-C", f}, args...), "", "")
	if err != nil {
		d.log.warn("the next session could not start: %v", err)
		return
	}
	d.emit(api.EvOpen, api.OpenEvent{Session: info.ID, From: from.info.ID})
}

// coreArgs are a core's flags for a request: kyro's own start flags.
func coreArgs(folder string, req api.OpenSessionRequest) []string {
	args := []string{"-C", folder}
	switch c := req.Conversation; c {
	case "", "new":
	case "continue":
		args = append(args, "-c")
	default:
		args = append(args, "--resume="+resumeName(c))
	}
	if req.Mode != "" {
		args = append(args, "--mode", req.Mode)
	}
	if req.Model != "" {
		args = append(args, "--model", req.Model)
	}
	if req.Effort != "" {
		args = append(args, "--effort", req.Effort)
	}
	switch w := req.Worktree; w {
	case "":
	case "auto":
		args = append(args, "-w")
	default:
		args = append(args, "-w="+w)
	}
	if req.Host != "" {
		args = append(args, "--host", req.Host)
	}
	if req.Sandbox {
		args = append(args, "--sandbox")
	}
	return args
}

// resumeName is a conversation as --resume takes it: a saved
// conversation's path becomes its file's id (its name without .jsonl,
// which --resume matches in the folder's conversations); an id, number or
// name stays as it is.
func resumeName(c string) string {
	if strings.HasSuffix(strings.ToLower(c), ".jsonl") {
		b := filepath.Base(c)
		return b[:len(b)-len(".jsonl")]
	}
	return c
}

// firstFile hands a first message to a core in a file (the core reads and
// removes it): never on its command line, where a one-word message could be
// taken for a command and other programs could read it.
func (d *Desktop) firstFile(id, message string) (string, error) {
	if strings.TrimSpace(message) == "" {
		return "", nil
	}
	p := filepath.Join(d.Paths.Attach, "first-"+id+"-"+strconv.FormatInt(time.Now().UnixNano(), 36)+".txt")
	if err := os.WriteFile(p, []byte(message), 0o600); err != nil {
		return "", err
	}
	return p, nil
}

// coreEnv is a core's environment: the window's, with the home folder
// passed on when it is not the default.
func (d *Desktop) coreEnv() []string {
	env := append([]string(nil), d.Paths.Env...)
	if env == nil {
		env = os.Environ()
	}
	if d.Paths.Isolated || d.Paths.Portable {
		env = append(env, "KYRO_DESKTOP_HOME="+d.Paths.Home)
	}
	// A Mac's login shell that answered after the window started
	// (loginpath_darwin.go): its PATH, over the usual folders the app had.
	if p := loginPathLate(); p != "" {
		env = append(env, "PATH="+p)
	}
	// The browser chosen in Settings for screenshots (the engine reads it first).
	p := d.prefs.Get()
	if p.Browser != "" {
		env = append(env, "KYRO_BROWSER="+p.Browser)
	}
	// How the Kyro console lists this computer (Settings › Remote control).
	if p.DeviceName != "" {
		env = append(env, "KYRO_DEVICE_NAME="+p.DeviceName)
	}
	return env
}

// frame takes one frame of a core: what the window must know itself (its
// hello, its state, a waited result, an alert), then the frontend gets it
// whole.
func (d *Desktop) frame(s *session, line []byte) {
	var f wire.Out
	if json.Unmarshal(line, &f) != nil {
		return
	}
	switch f.T {
	case wire.Hello:
		d.mu.Lock()
		s.info.State = "ready"
		if f.Root != "" {
			s.info.Folder = f.Root
		}
		if f.Conversation != "" {
			s.info.Conversation = f.Conversation
		}
		info := s.info
		looked := d.onScreen == info.ID
		d.mu.Unlock()
		if looked {
			d.noteLeft(s)
		}
		d.emit(api.EvSession, api.SessionEvent{Session: s.info.ID, What: "ready", Info: info})
		d.emit(api.EvProjects, nil)
	case wire.Events:
		d.take(s, f.Events)
	case wire.Alert:
		d.alert(s, f.Title, f.Body)
	case wire.Open:
		// The session asks for the session the user goes on in (/worktree
		// new): the window starts it and shows it.
		if f.Folder != "" && len(f.Args) > 0 {
			go d.openNext(s, f.Folder, f.Args)
		}
	case wire.Edit:
		// The session opens a file in the user's editor (/instructions'
		// "Open in"): the window's own editor, as OpenPath opens one.
		if f.Path != "" && filepath.IsAbs(f.Path) {
			go func() {
				if err := d.OpenPath(api.OpenPathRequest{Path: f.Path, How: "editor", Line: f.Line}); err != nil {
					d.log.warn("a session's file could not be opened in the editor: %v", err)
				}
			}()
		}
	}
	d.emit(api.EvFrame, api.FrameEvent{Session: s.info.ID, Frame: json.RawMessage(bytes.TrimSpace(line))})
}

// take reads what the window itself needs from a session's events: its
// state, its conversation, the results a caller waits on.
func (d *Desktop) take(s *session, events []json.RawMessage) {
	for _, raw := range events {
		// The type first: a state event's parts are not api.Event's fields
		// (its status part is an object, command_ack's status a word), and a
		// snapshot's items are the frontend's to read, not the window's.
		var head struct {
			Type  string          `json:"type"`
			State json.RawMessage `json:"state"`
		}
		if json.Unmarshal(raw, &head) != nil {
			continue
		}
		var state json.RawMessage
		switch head.Type {
		case "state":
			state = raw
		case "snapshot":
			state = head.State
		case "command_ack":
			var ev api.Event
			if json.Unmarshal(raw, &ev) != nil {
				continue
			}
			d.mu.Lock()
			ch := s.waiting[ev.CommandID]
			delete(s.waiting, ev.CommandID)
			d.mu.Unlock()
			if ch != nil {
				ch <- ev
			}
		}
		if len(state) > 0 {
			d.takeState(s, state)
		}
	}
}

// takeState reads the parts the window uses itself: the session's state
// and title (the window's title and the taskbar), its conversation.
func (d *Desktop) takeState(s *session, state json.RawMessage) {
	var parts struct {
		Status *struct {
			State string `json:"state"`
			Title string `json:"title"`
		} `json:"status"`
		Desktop *struct {
			Title        *deskTitle `json:"title"`
			Conversation string     `json:"conversation"`
		} `json:"desktop"`
	}
	if json.Unmarshal(state, &parts) != nil {
		return
	}
	changed, conv := false, false
	d.mu.Lock()
	if st := parts.Status; st != nil {
		if s.state != st.State {
			s.seen = time.Now()
		}
		changed = changed || s.state != st.State || s.title != st.Title
		s.state, s.title = st.State, st.Title
	}
	if dp := parts.Desktop; dp != nil {
		if dp.Title != nil && *dp.Title != s.desk {
			s.desk, changed = *dp.Title, true
		}
		if dp.Conversation != "" && !sameFile(dp.Conversation, s.info.Conversation) {
			s.info.Conversation, conv = dp.Conversation, true
		}
	}
	info := s.info
	looked := d.onScreen == info.ID
	d.mu.Unlock()
	if changed {
		d.retitle()
	}
	if conv {
		if looked {
			d.noteLeft(s) // /new or /resume in the session on screen
		}
		d.emit(api.EvSession, api.SessionEvent{Session: info.ID, What: "changed", Info: info})
		d.emit(api.EvProjects, nil)
	}
}

// alert is a session calling the user: the frontend shows it, and so does
// the system while the window is not in front.
func (d *Desktop) alert(s *session, title, body string) {
	d.emit(api.EvAlert, api.AlertEvent{Session: s.info.ID, Title: title, Body: body})
	d.notify(s.info.ID, title, body)
}

// ended is a core that ended.
func (d *Desktop) ended(s *session, err error) {
	d.mu.Lock()
	s.info.State = "ended"
	asked := s.asked || d.quitting
	if err != nil {
		// An end the window asked for keeps its reason (closed, idle): a
		// core stopped by force after the wait is still that end.
		if !asked || s.info.Why == "" {
			s.info.Why = err.Error()
		}
		var ee interface{ ExitCode() int }
		if errors.As(err, &ee) {
			s.info.Code = ee.ExitCode()
		}
	}
	for id, ch := range s.waiting {
		close(ch)
		delete(s.waiting, id)
	}
	info := s.info
	d.mu.Unlock()
	if !asked && (err != nil || info.Code != 0) {
		// A crash: why, from the end of its log.
		if tail := logTail(info.Log, 8); tail != "" {
			info.Why = strings.TrimSpace(info.Why + "\n" + product.Say(tail)) // the engine's start says Kyro Code's words
		}
		d.log.warn("session %s ended unasked: code %d", info.ID, info.Code)
	} else if !asked && info.Why == "" {
		info.Why = "ended"
	}
	d.mu.Lock()
	s.info.Why = info.Why
	d.mu.Unlock()
	d.emit(api.EvSession, api.SessionEvent{Session: s.info.ID, What: "ended", Info: info})
	d.emit(api.EvProjects, nil)
	d.retitle()
}

// logTail is the last lines of a log file, at most 4 KB of it.
func logTail(path string, lines int) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return ""
	}
	const most = 4 << 10
	from := max(0, st.Size()-most)
	b := make([]byte, st.Size()-from)
	if _, err := f.ReadAt(b, from); err != nil && len(b) == 0 {
		return ""
	}
	ls := strings.Split(strings.TrimRight(string(b), "\r\n"), "\n")
	if from > 0 && len(ls) > 1 {
		ls = ls[1:] // the first is cut
	}
	if len(ls) > lines {
		ls = ls[len(ls)-lines:]
	}
	return strings.TrimSpace(strings.Join(ls, "\n"))
}

// Sessions are the sessions running now.
func (d *Desktop) Sessions() ([]api.SessionInfo, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := []api.SessionInfo{}
	for i := 1; i <= d.next; i++ {
		if s := d.sessions[sid(i)]; s != nil && s.info.State != "ended" {
			out = append(out, s.info)
		}
	}
	return out, nil
}

func (d *Desktop) live(id string) (*session, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	s := d.sessions[id]
	if s == nil || s.core == nil || s.info.State == "ended" {
		return nil, fmt.Errorf("no session %s is running", id)
	}
	return s, nil
}

// busy: a session works or waits for an answer.
func busy(state string) bool { return state == "working" || state == "waiting" }

// busySessions are the sessions that work or wait for an answer.
func (d *Desktop) busySessions() []api.SessionInfo {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []api.SessionInfo
	for i := 1; i <= d.next; i++ {
		if s := d.sessions[sid(i)]; s != nil && s.info.State != "ended" && busy(s.state) {
			out = append(out, s.info)
		}
	}
	return out
}

// CloseSession ends a session as /exit ends it.
func (d *Desktop) CloseSession(id string, force bool) (api.CloseResult, error) {
	s, err := d.live(id)
	if err != nil {
		return api.CloseResult{Closed: true}, nil
	}
	d.mu.Lock()
	b := busy(s.state)
	if !b || force {
		// Its end says it was closed (kd:session ended, why "closed"): every
		// window drops it, and its last frames, which come after this
		// returns, are no session to show again.
		s.asked = true
		s.info.Why = "closed"
	}
	d.mu.Unlock()
	if b && !force {
		return api.CloseResult{Working: true}, nil
	}
	go s.core.Stop(10 * time.Second)
	return api.CloseResult{Closed: true}, nil
}

// stopAll ends every session, all at once, each as /exit ends it.
func (d *Desktop) stopAll() {
	d.mu.Lock()
	var cores []*coreproc.Core
	for _, s := range d.sessions {
		if s.core != nil && s.info.State != "ended" {
			s.asked = true
			cores = append(cores, s.core)
		}
	}
	d.mu.Unlock()
	done := make(chan struct{}, len(cores))
	for _, c := range cores {
		go func() { c.Stop(10 * time.Second); done <- struct{}{} }()
	}
	for range cores {
		<-done
	}
}

// Command sends a session a command.
func (d *Desktop) Command(id string, cmd api.Command, files map[string]string) error {
	s, err := d.live(id)
	if err != nil {
		return err
	}
	if cmd.Type == "" {
		return errors.New("a command needs its type")
	}
	if cmd.ID == "" {
		// Its result must come back to the window: a command without an id
		// would be taken for the console page's.
		return errors.New("a command needs its id")
	}
	for blob, p := range files {
		// Only files the window prepared (Attach, AttachData) or that the
		// user chose are handed over: absolute paths of files that exist.
		if !blobRE.MatchString(blob) || !filepath.IsAbs(p) {
			return errors.New("a file of the message is not one the window prepared")
		}
		if st, err := os.Stat(p); err != nil || st.IsDir() {
			return fmt.Errorf("%s is not there any more", filepath.Base(p))
		}
	}
	raw, err := json.Marshal(cmd)
	if err != nil {
		return err
	}
	d.mu.Lock()
	s.seen = time.Now()
	d.mu.Unlock()
	return s.core.SendCmd(raw, files)
}

// completeWait is how long Complete waits for its answer.
const completeWait = 3 * time.Second

// Complete asks a session for completions and waits for them.
func (d *Desktop) Complete(id string, what, query string) ([]api.Completion, error) {
	if what != "file" && what != "history" {
		return nil, errors.New("complete takes file or history")
	}
	s, err := d.live(id)
	if err != nil {
		return nil, err
	}
	ch := make(chan api.Event, 1)
	d.mu.Lock()
	s.nextCmd++
	cid := "k" + strconv.Itoa(s.nextCmd)
	s.waiting[cid] = ch
	d.mu.Unlock()
	raw, _ := json.Marshal(api.Command{Type: "complete", ID: cid, What: what, Query: query})
	if err := s.core.SendCmd(raw, nil); err != nil {
		d.mu.Lock()
		delete(s.waiting, cid)
		d.mu.Unlock()
		return nil, err
	}
	t := time.NewTimer(completeWait)
	defer t.Stop()
	select {
	case ev, ok := <-ch:
		if !ok {
			return nil, errors.New("the session ended")
		}
		if ev.Status == "refused" {
			return nil, errors.New(ev.Message)
		}
		if ev.Completions == nil {
			return []api.Completion{}, nil
		}
		return ev.Completions, nil
	case <-t.C:
		d.mu.Lock()
		delete(s.waiting, cid)
		d.mu.Unlock()
		return nil, errors.New("the session did not answer in time")
	}
}

// Focus tells a session whether the user looks at it.
func (d *Desktop) Focus(id string, focused bool) error {
	s, err := d.live(id)
	if err != nil {
		return err
	}
	d.mu.Lock()
	s.focused = focused
	s.seen = time.Now()
	if focused {
		d.onScreen = id
	}
	shown := d.shown
	d.mu.Unlock()
	if focused {
		d.noteLeft(s)
	}
	d.retitle()
	// Looked at only while a window can be seen (windowsShown).
	return s.core.Send(wire.In{T: wire.Focus, Focused: focused && shown})
}

// windowsShown tells the sessions the user looks at whether any window of
// the app can be seen: minimised or in the background nobody looks at them
// (the frontend's Focus stays as it was, and comes back with the window).
func (d *Desktop) windowsShown(shown bool) {
	d.mu.Lock()
	if d.shown == shown {
		d.mu.Unlock()
		return
	}
	d.shown = shown
	var cores []*coreproc.Core
	for _, s := range d.sessions {
		if s.focused && s.core != nil && s.info.State != "ended" {
			cores = append(cores, s.core)
		}
	}
	d.mu.Unlock()
	for _, c := range cores {
		c.Send(wire.In{T: wire.Focus, Focused: shown})
	}
}

// endIdle ends the sessions nobody looked at for the given time that are
// idle: their conversations are saved, and opening one again resumes it.
func (d *Desktop) endIdle(after time.Duration, now time.Time) []string {
	if after <= 0 {
		return nil
	}
	var ended []string
	d.mu.Lock()
	var cores []*coreproc.Core
	for _, s := range d.sessions {
		if s.core == nil || s.info.State == "ended" || s.focused || s.asked {
			continue
		}
		if s.state != "idle" && s.state != "no_model" {
			continue
		}
		if now.Sub(s.seen) < after {
			continue
		}
		s.asked = true
		s.info.Why = "idle"
		cores = append(cores, s.core)
		ended = append(ended, s.info.ID)
	}
	d.mu.Unlock()
	for _, c := range cores {
		go c.Stop(10 * time.Second)
	}
	return ended
}

func sameFile(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}
