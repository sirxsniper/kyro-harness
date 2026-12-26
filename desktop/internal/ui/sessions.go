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
)

// session is one running session core and what the window knows of it.
type session struct {
	info  api.SessionInfo
	core  *coreproc.Core
	state string // the session's own state from its status part: idle, working, waiting, connecting, no_model
	// waiting are the commands whose results a caller waits on (Complete),
	// by command id.
	waiting map[string]chan api.Event
	nextCmd int
}

// OpenSession starts a session core for a folder and a conversation.
func (d *Desktop) OpenSession(req api.OpenSessionRequest) (api.SessionInfo, error) {
	folder, err := filepath.Abs(strings.TrimSpace(req.Folder))
	if err != nil || req.Folder == "" {
		return api.SessionInfo{}, errors.New("no folder given")
	}
	if st, err := os.Stat(folder); err != nil || !st.IsDir() {
		return api.SessionInfo{}, fmt.Errorf("%s is not a folder", folder)
	}
	d.mu.Lock()
	if d.quitting {
		d.mu.Unlock()
		return api.SessionInfo{}, errors.New("Kyro Desktop is closing")
	}
	// A conversation open in a session already: that session.
	if c := req.Conversation; c != "" && c != "new" && c != "continue" {
		for _, s := range d.sessions {
			if s.info.State != "ended" && (sameFile(s.info.Conversation, c) || strings.HasSuffix(s.info.Conversation, c+".jsonl")) {
				info := s.info
				d.mu.Unlock()
				return info, nil
			}
		}
	}
	d.next++
	id := "s" + strconv.Itoa(d.next)
	d.mu.Unlock()

	if _, err := os.Stat(d.Paths.CoreExe); err != nil {
		return api.SessionInfo{}, fmt.Errorf("the session core is missing (%s): reinstall Kyro Desktop", d.Paths.CoreExe)
	}
	logPath := filepath.Join(d.Paths.Logs, time.Now().Format("2006-01-02T15-04-05")+"-"+id+".log")
	s := &session{info: api.SessionInfo{ID: id, Folder: folder, State: "starting", Started: time.Now().UnixMilli(), Log: logPath},
		waiting: map[string]chan api.Event{}}
	args := coreArgs(folder, req)
	first, err := d.firstFile(id, req.Message)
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
		return api.SessionInfo{}, err
	}
	d.mu.Lock()
	s.core = core
	s.info.PID = core.PID()
	d.sessions[id] = s
	info := s.info
	d.mu.Unlock()
	d.emit(api.EvSession, api.SessionEvent{Session: id, What: "started", Info: info})
	return info, nil
}

// coreArgs are a core's flags for a request: kyro's own start flags.
func coreArgs(folder string, req api.OpenSessionRequest) []string {
	args := []string{"-C", folder}
	switch c := req.Conversation; c {
	case "", "new":
	case "continue":
		args = append(args, "-c")
	default:
		args = append(args, "--resume", c)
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
	if d.Paths.Isolated {
		env = append(env, "KYRO_DESKTOP_HOME="+d.Paths.Home)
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
		info := s.info
		d.mu.Unlock()
		d.emit(api.EvSession, api.SessionEvent{Session: s.info.ID, What: "ready", Info: info})
	case wire.Events:
		d.take(s, f.Events)
	case wire.Alert:
		d.alert(s, f.Title, f.Body)
	}
	d.emit(api.EvFrame, api.FrameEvent{Session: s.info.ID, Frame: json.RawMessage(bytes.TrimSpace(line))})
}

// take reads what the window itself needs from a session's events: its
// state, its conversation, the results a caller waits on.
func (d *Desktop) take(s *session, events []json.RawMessage) {
	for _, raw := range events {
		var ev api.Event
		if json.Unmarshal(raw, &ev) != nil {
			continue
		}
		var state json.RawMessage
		switch ev.Type {
		case "state":
			state = raw
		case "snapshot":
			state = ev.State
		case "command_ack":
			d.mu.Lock()
			ch := s.waiting[ev.CommandID]
			delete(s.waiting, ev.CommandID)
			d.mu.Unlock()
			if ch != nil {
				ch <- ev
			}
		}
		if len(state) > 0 {
			var parts struct {
				Status *struct {
					State string `json:"state"`
				} `json:"status"`
			}
			if json.Unmarshal(state, &parts) == nil && parts.Status != nil {
				d.mu.Lock()
				s.state = parts.Status.State
				d.mu.Unlock()
			}
		}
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
	if err != nil {
		s.info.Why = err.Error()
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
	d.emit(api.EvSession, api.SessionEvent{Session: s.info.ID, What: "ended", Info: info})
}

// Sessions are the sessions running now.
func (d *Desktop) Sessions() ([]api.SessionInfo, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := []api.SessionInfo{}
	for i := 1; i <= d.next; i++ {
		if s := d.sessions["s"+strconv.Itoa(i)]; s != nil && s.info.State != "ended" {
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

// busySessions are the sessions that work or wait for an answer.
func (d *Desktop) busySessions() []api.SessionInfo {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []api.SessionInfo
	for _, s := range d.sessions {
		if s.info.State != "ended" && (s.state == "working" || s.state == "waiting") {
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
	busy := s.state == "working" || s.state == "waiting"
	d.mu.Unlock()
	if busy && !force {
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
	raw, err := json.Marshal(cmd)
	if err != nil {
		return err
	}
	return s.core.Send(wire.In{T: wire.Cmd, Cmd: raw, Files: files})
}

// Complete asks a session for completions and waits for them.
func (d *Desktop) Complete(id string, what, query string) ([]api.Completion, error) {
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
	if err := s.core.Send(wire.In{T: wire.Cmd, Cmd: raw}); err != nil {
		return nil, err
	}
	select {
	case ev, ok := <-ch:
		if !ok {
			return nil, errors.New("the session ended")
		}
		if ev.Status == "refused" {
			return nil, errors.New(ev.Message)
		}
		return ev.Completions, nil
	case <-time.After(3 * time.Second):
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
	return s.core.Send(wire.In{T: wire.Focus, Focused: focused})
}

func sameFile(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}
