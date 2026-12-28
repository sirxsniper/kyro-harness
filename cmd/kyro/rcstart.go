package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/sirxsniper/kyro-harness/internal/bg"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/remote"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/tools"
	"github.com/sirxsniper/kyro-harness/internal/tui"
)

// kyro --rc (--remote-control) starts a session with remote control on in
// the background: this process settles everything a start may ask (the
// sign-in, the folder's trust, the model, which conversation), starts the
// session detached from the terminal, waits until it is connected, prints
// the page's address and gives the terminal back. With --fg the same
// session runs in this process instead (runHeadlessRemote).

// rcPlan is what a remote start settled before anything runs.
type rcPlan struct {
	root      string
	sessDir   string
	log       string // the conversation's file ("" with --new until makeNew)
	isNew     bool
	title     string
	turns     int
	note      string // which conversation, in words
	remoteID  string
	runID     string
	model     string // as people say it
	mode      permission.Mode
	already   *bg.Entry // the conversation already runs with remote control on there
	console   string    // the console's name, for the words
	noPointer bool      // no conversation had remote control in this folder
}

// Refusals a remote start gives, in the words the person reads.
const (
	rcNoConsole = "Remote control works with your Kyro console: sign in to it with kyro login, then run this again."
	rcNoModel   = "No model is chosen, and none is loaded now. Run kyro and pick one with /model, or pass --model <name>."
	rcUntrusted = "This folder is not trusted yet: run kyro here once, or pass --trust."
)

// prepareRemote settles a remote start: the console, the trust, the model
// and the conversation, refusing in words when one cannot be had. Nothing
// is started and nothing is left behind when it refuses.
func prepareRemote(f *startFlags) (*rcPlan, error) {
	root, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	s, err := config.Load()
	if err != nil {
		return nil, err
	}
	plan := &rcPlan{root: root}
	// The console: the one /remote-control would use.
	current := s.Model.Provider
	if f.model != "" {
		current = parseModelFlag(f.model, s).Provider
	}
	p, why := tui.RemoteServer(s, current)
	switch {
	case why == remote.NeedsSignIn:
		return nil, errors.New(strings.Replace(remote.NeedsSignIn, "turn it on again", "run this again", 1))
	case why != "":
		return nil, errors.New(rcNoConsole)
	}
	plan.console = p.Name
	// The folder's trust: a background session can ask nothing.
	if !config.IsTrusted(root) {
		switch {
		case f.trust:
			config.Trust(root)
		case term.IsTerminal(int(os.Stdin.Fd())) && term.IsTerminal(int(os.Stdout.Fd())):
			if err := askTrust(root); err != nil {
				return nil, err
			}
		default:
			return nil, errors.New(rcUntrusted)
		}
	}
	// The model: the one a start uses; a background session never loads one.
	if len(s.Providers) == 0 {
		return nil, errors.New(rcNoConsole)
	}
	ref := s.Model
	switch {
	case f.model != "":
		ref = parseModelFlag(f.model, s)
	case !config.UsableModel(s):
		if ref, err = chooseStart(s); err != nil {
			if errors.Is(err, config.ErrNoModel) {
				return nil, errors.New(rcNoModel)
			}
			return nil, err
		}
	}
	m, err := connectModel(s, ref)
	if err != nil {
		if errors.Is(err, config.ErrNoModel) {
			return nil, errors.New(rcNoModel)
		}
		return nil, headlessConnectError(err)
	}
	plan.model = m.Info.Shown()
	if m.Info.NotLoaded() {
		return nil, fmt.Errorf("%s is not loaded on the console. A background session never loads a model: load it with /model in kyro (it asks first), then run this again.", plan.model)
	}
	plan.mode = permission.Ask
	if md, ok := permission.ParseMode(s.Mode); ok && md != permission.Full {
		plan.mode = md
	}
	if f.mode != "" {
		md, ok := permission.ParseMode(f.mode)
		if !ok {
			return nil, fmt.Errorf("unknown mode %q (ask, auto, bypass)", f.mode)
		}
		plan.mode = md
	}
	// The conversation.
	config.MoveProjectData(root)
	plan.sessDir = config.Path("sessions", config.ProjectSlug(root))
	if err := plan.pick(f); err != nil {
		return nil, err
	}
	if plan.isNew {
		return plan, nil
	}
	return plan, plan.check()
}

// pick chooses the conversation (section 1.2): --new, --resume X,
// --continue, else the folder's last remote conversation, else a new one.
func (p *rcPlan) pick(f *startFlags) error {
	switch {
	case f.newConv:
		p.isNew, p.note = true, "A new conversation."
		return nil
	case f.resumeName != "":
		info, err := session.Find(p.sessDir, f.resumeName)
		if err != nil {
			return err
		}
		p.use(info, "Continuing")
		return nil
	case f.cont:
		list := session.List(p.sessDir)
		if len(list) == 0 {
			p.isNew, p.note = true, "A new conversation: none here yet."
			return nil
		}
		last := list[0]
		// As kyro -c, back to the session that holds a workflow or a goal
		// a copy left with it; never into a copy of its own.
		if from, work, _ := copiedFrom(last.Path); from != "" && work != "" {
			for _, in := range list {
				if in.Path == from {
					last = in
				}
			}
		}
		p.use(last, "Continuing")
		return nil
	}
	if l, ok := bg.ReadLast(p.root); ok {
		if _, err := os.Stat(l.Log); err == nil {
			info := session.Info{Path: l.Log}
			for _, in := range session.List(p.sessDir) {
				if samePathName(in.Path, l.Log) {
					info = in
				}
			}
			p.use(info, "Continuing")
			p.note += " in the same chat as before"
			return nil
		}
		p.isNew, p.note = true, "A new conversation: the last one remote control ran here is gone."
		return nil
	}
	// No record of the folder's last one (it was never written, or was
	// removed): the newest conversation here whose log says it was shown on
	// the console.
	for i, in := range session.List(p.sessDir) {
		if i >= shownLookBack {
			break
		}
		if _, _, ok := session.LastRemote(in.Path); ok {
			p.use(in, "Continuing")
			p.note += " in the same chat as before"
			return nil
		}
	}
	p.isNew, p.noPointer = true, true
	p.note = "A new conversation: none had remote control in this folder yet. --continue takes the newest one instead (also one shared with /rc before v0.1.69, which comes back in its chat)."
	return nil
}

// shownLookBack is how many of the newest conversations a start looks
// through for one shown on the console.
const shownLookBack = 20

// use takes info as the conversation.
func (p *rcPlan) use(info session.Info, verb string) {
	p.log, p.title, p.turns = absPath(info.Path), info.Title, info.Turns
	p.remoteID = session.RemoteID(p.log)
	title := p.title
	if title == "" {
		title = "the conversation"
	} else {
		title = "“" + title + "”"
	}
	p.note = fmt.Sprintf("%s %s (%s)", verb, title, plural(p.turns, "turn"))
}

// plural is n with a word, in the singular for one.
func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return strconv.Itoa(n) + " " + word + "s"
}

// samePathName compares two file paths as the system does.
func samePathName(a, b string) bool {
	a, b = absPath(a), absPath(b)
	if a == b {
		return true
	}
	fa, err1 := os.Stat(a)
	fb, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(fa, fb)
}

// check refuses a conversation another Kyro Code has open, unless it runs
// there with remote control on, which is not an error: already is set.
func (p *rcPlan) check() error {
	title := "This conversation"
	if p.title != "" {
		title = "“" + p.title + "”"
	}
	// A holder may be a start still on its way: it has the conversation
	// before its entry is written, and its entry before its remote control
	// is up. It is given a few seconds to say who it is.
	deadline := time.Now().Add(3 * time.Second)
	for {
		sessions, _ := bg.Clean()
		chat, conv := bg.RemoteHeld(p.remoteID), session.InUse(p.log)
		if !chat && !conv {
			p.runID = bg.RunID(p.remoteID, bg.RunningIDs(sessions))
			return nil
		}
		if e, ok := bg.Holder(p.remoteID); ok && samePathName(e.Conversation.Log, p.log) {
			p.alreadyRunning(e)
			return nil
		}
		e, ok := bg.HolderOf(p.log)
		switch {
		case ok && e.Kind == bg.KindRemote:
			p.alreadyRunning(e)
			return nil
		case ok:
			return fmt.Errorf("%s is open in Kyro Code in another window (PID %d, since %s). Turn remote control on there with /rc, or close it and run this again; --new starts a fresh conversation.",
				title, e.PID, e.Started.Local().Format("15:04"))
		}
		if chat {
			if _, ok := bg.Holder(p.remoteID); ok {
				// Another conversation runs in this one's chat (a /new
				// while remote control was on there).
				return errors.New(tui.RemoteInUse(p.remoteID, "End remote control there first, or --new here."))
			}
		}
		if time.Now().After(deadline) {
			if chat {
				return errors.New(tui.RemoteInUse(p.remoteID, "End remote control there first, or --new here."))
			}
			return fmt.Errorf("%s is open in another Kyro Code. Close it and run this again, or --new for a fresh conversation.", title)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// alreadyRunning notes that background session e runs the conversation
// already; a session still starting is given a few seconds to have its
// address.
func (p *rcPlan) alreadyRunning(e bg.Entry) {
	deadline := time.Now().Add(10 * time.Second)
	for (e.Remote == nil || e.Remote.URL == "") && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
		next, err := bg.Read(e.ID)
		if err != nil {
			break
		}
		e = next
	}
	p.already, p.runID = &e, e.ID
}

// makeNew makes the new conversation's file, closed at once so the
// session can take it. kyro -c elsewhere never picks it meanwhile: a file
// with no turns is not listed.
func (p *rcPlan) makeNew() error {
	if !p.isNew || p.log != "" {
		return nil
	}
	l, err := session.New(p.sessDir)
	if err != nil {
		return err
	}
	p.log = absPath(l.Path)
	l.Close()
	p.remoteID = session.DerivedRemoteID(p.log)
	sessions, _ := bg.Clean()
	p.runID = bg.RunID(p.remoteID, bg.RunningIDs(sessions))
	return nil
}

// runRemoteStart is kyro --rc: it starts the session in the background and
// gives the terminal back once it is connected (or still connecting after
// 20 seconds).
func runRemoteStart(f *startFlags) error {
	plan, err := prepareRemote(f)
	if err != nil {
		return err
	}
	if plan.already != nil {
		return printAlready(os.Stdout, plan, f)
	}
	if err := plan.makeNew(); err != nil {
		return err
	}
	bg.Sweep()
	id := plan.runID
	dir := bg.RunFolder(id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	for _, n := range []string{"ended.json", "stop.json", "first.txt"} {
		os.Remove(filepath.Join(dir, n))
	}
	if f.first != "" {
		if err := os.WriteFile(filepath.Join(dir, "first.txt"), []byte(f.first), 0o600); err != nil {
			return err
		}
	}
	out, err := os.OpenFile(filepath.Join(dir, "output.log"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	null, err := os.Open(os.DevNull)
	if err != nil {
		return err
	}
	defer null.Close()
	args := childArgs(f, plan)
	cmd, det, err := bg.StartDetached(func(inside bool) *exec.Cmd {
		c := exec.Command(exe, args...)
		c.Dir = plan.root
		c.Stdin, c.Stdout, c.Stderr = null, out, out
		c.Env = append(envWithout(os.Environ(), "KYRO_BG", "KYRO_BG_JOB"), "KYRO_BG="+id)
		if inside {
			c.Env = append(c.Env, "KYRO_BG_JOB=inside")
		}
		return c
	})
	if err != nil {
		os.RemoveAll(dir)
		return fmt.Errorf("cannot start the background session: %v", err)
	}
	if det.Inside {
		fmt.Fprintln(os.Stderr, "  ! This terminal ends the programs it started when it closes, so the background session ends with it. Start it from Windows Terminal or PowerShell instead.")
	}
	exited := make(chan struct{})
	go func() {
		cmd.Wait()
		close(exited)
	}()
	pid := cmd.Process.Pid
	e, state := waitStarted(id, pid, exited, 20*time.Second)
	asJSON := f.output == "json"
	why := ""
	switch state {
	case "connected", "connecting":
		return printStarted(os.Stdout, plan, e, state == "connected", asJSON)
	case "error":
		// The session says why in its entry; it ends by itself.
		<-waitOr(exited, 3*time.Second)
		why = e.Error
	default:
		// Gone without connecting: why from how it ended, else its output.
		if en, err := bg.ReadEnded(id); err == nil {
			why = en.Why
		}
		if why == "" {
			why = "The background session ended at once."
			if tail := lastLines(filepath.Join(dir, "output.log"), 12); tail != "" {
				why += " It printed:\n" + tail
			}
		}
	}
	// Another start on the same conversation may have won the race: its
	// session runs, and this one says so instead.
	if !plan.isNew {
		plan.already = nil
		if plan.check() == nil && plan.already != nil {
			return printAlready(os.Stdout, plan, f)
		}
	}
	if other, err := bg.Read(id); err != nil || other.PID == pid || !bg.Live(other) {
		os.RemoveAll(dir)
	}
	return fmt.Errorf("%s Nothing is left running.", tools.FullStop(why))
}

// envWithout is env without the variables named.
func envWithout(env []string, names ...string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		name, _, _ := strings.Cut(kv, "=")
		drop := false
		for _, n := range names {
			if strings.EqualFold(name, n) {
				drop = true
			}
		}
		if !drop {
			out = append(out, kv)
		}
	}
	return out
}

// waitOr is a channel closed when c is, or after d.
func waitOr(c <-chan struct{}, d time.Duration) <-chan struct{} {
	out := make(chan struct{})
	go func() {
		select {
		case <-c:
		case <-time.After(d):
		}
		close(out)
	}()
	return out
}

// childArgs are the background session's options: the user's, with the
// conversation and the mode settled (its first message goes in first.txt).
func childArgs(f *startFlags, plan *rcPlan) []string {
	args := []string{"--rc", "--bg-child", plan.runID, "--bg-log", plan.log, "--mode", plan.mode.String()}
	if f.model != "" {
		args = append(args, "--model", f.model)
	}
	if f.subModel != "" {
		args = append(args, "--sub-model", f.subModel)
	}
	if f.effort != "" {
		args = append(args, "--effort", f.effort)
	}
	if f.agents >= 0 {
		args = append(args, "--agents", strconv.Itoa(f.agents))
	}
	if f.host != "" {
		args = append(args, "--host", f.host)
	}
	if f.sandbox {
		args = append(args, "--sandbox")
	}
	if f.noMemory {
		args = append(args, "--no-memory")
	}
	return args
}

// waitStarted polls background session id's entry every 100 ms until it
// is connected, says it failed, or its process is gone; after wait it is
// still connecting. state is connected, connecting, error or gone.
func waitStarted(id string, pid int, exited <-chan struct{}, wait time.Duration) (bg.Entry, string) {
	deadline := time.Now().Add(wait)
	var last bg.Entry
	for {
		if e, err := bg.Read(id); err == nil && (pid == 0 || e.PID == pid) {
			last = e
			switch {
			case e.State == bg.StateError:
				return e, "error"
			case e.Remote != nil && e.Remote.State == remote.Connected && e.Remote.URL != "":
				return e, "connected"
			}
		}
		select {
		case <-exited:
			if e, err := bg.Read(id); err == nil && e.State == bg.StateError {
				return e, "error"
			}
			return last, "gone"
		case <-time.After(100 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			return last, "connecting"
		}
	}
}

// lastLines are the last n lines of a file.
func lastLines(path string, n int) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

// startedJSON is what kyro --rc --output json prints.
type startedJSON struct {
	ID           string `json:"id"`
	PID          int    `json:"pid"`
	URL          string `json:"url"`
	Session      string `json:"session"`
	Folder       string `json:"folder"`
	Conversation struct {
		ID        string `json:"id"`
		Title     string `json:"title"`
		Turns     int    `json:"turns"`
		Continued bool   `json:"continued"`
	} `json:"conversation"`
	Model string `json:"model"`
	Mode  string `json:"mode"`
	State string `json:"state"`
}

// printStarted prints what kyro --rc started: the address and its QR
// code, the session, which conversation, and how to see and end it.
func printStarted(w io.Writer, plan *rcPlan, e bg.Entry, connected, asJSON bool) error {
	url := ""
	if e.Remote != nil {
		url = e.Remote.URL
	}
	if asJSON {
		var j startedJSON
		j.ID, j.PID, j.URL, j.Folder, j.Model, j.Mode = plan.runID, e.PID, url, plan.root, e.Model, plan.mode.String()
		j.Session = plan.remoteID
		j.Conversation.ID = session.FileID(plan.log)
		j.Conversation.Title, j.Conversation.Turns, j.Conversation.Continued = plan.title, plan.turns, !plan.isNew
		j.State = "connected"
		if !connected {
			j.State = "connecting"
		}
		b, _ := json.Marshal(j)
		fmt.Fprintln(w, string(b))
		return nil
	}
	if !connected {
		fmt.Fprintf(w, "  Started %s. Remote control is still connecting to %s; it keeps trying by itself. kyro ps shows the address once it is connected.\n", plan.runID, consoleName(plan))
		return nil
	}
	printAddress(w, "Kyro Code runs in the background with remote control on", url)
	fmt.Fprintln(w, "  "+tui.Dim(fmt.Sprintf("Session %s · %s · %s · %s", plan.runID, plan.root, plan.model, modeName(plan.mode))))
	fmt.Fprintln(w, "  "+plan.note)
	fmt.Fprintln(w, "  "+tui.Dim(fmt.Sprintf("kyro logs %s shows what it does · kyro stop %s ends it · kyro ps lists them", plan.runID, plan.runID)))
	if plan.mode == permission.Full {
		fmt.Fprintln(w, "  "+tui.Dim("Bypass: tools and commands run unasked; questions and plans still come to the page; Kyro's own files and the disaster block stay protected. This session only."))
	}
	return nil
}

// consoleName is the console's address as people say it.
func consoleName(plan *rcPlan) string {
	s, err := config.Load()
	if err == nil {
		if p, ok := s.Provider(plan.console); ok {
			return strings.TrimPrefix(strings.TrimPrefix(strings.TrimSuffix(strings.TrimSuffix(p.BaseURL, "/v1"), "/"), "https://"), "http://")
		}
	}
	return "the console"
}

// modeName is a mode as people say it.
func modeName(m permission.Mode) string {
	switch m {
	case permission.Full:
		return "Bypass"
	case permission.Auto:
		return "Auto"
	}
	return "Ask"
}

// printAddress prints a heading, the page's address and, on a terminal
// wide enough, its QR code.
func printAddress(w io.Writer, head, url string) {
	fmt.Fprintln(w, "  "+tui.Accent("⌁ ")+tui.Bold(head))
	if url == "" {
		return
	}
	fmt.Fprintln(w, "  "+url)
	tty := w == io.Writer(os.Stdout) && term.IsTerminal(int(os.Stdout.Fd()))
	if !tty {
		return
	}
	rows := remote.QR(url)
	width, _, err := term.GetSize(int(os.Stdout.Fd()))
	if len(rows) == 0 || err != nil || width < len([]rune(rows[0]))+4 {
		return
	}
	fmt.Fprintln(w)
	for _, r := range rows {
		fmt.Fprintln(w, "  "+r)
	}
	fmt.Fprintln(w)
}

// printAlready says the conversation already runs with remote control on:
// its address, and since when. With a first message that would be dropped
// it is an error.
func printAlready(w io.Writer, plan *rcPlan, f *startFlags) error {
	e := *plan.already
	url := ""
	if e.Remote != nil {
		url = e.Remote.URL
	}
	who := "session " + e.ID
	if e.ID == "" || e.Kind != bg.KindRemote {
		who = fmt.Sprintf("Kyro Code PID %d", e.PID)
	}
	since := e.Started.Local()
	when := since.Format("15:04")
	if time.Since(since) > 20*time.Hour {
		when = since.Format("15:04 Mon 2 Jan")
	}
	if f.first != "" {
		id := e.ID
		if id == "" {
			id = strconv.Itoa(e.PID)
		}
		if e.Kind != bg.KindRemote || e.ID == "" {
			return fmt.Errorf("Already running: %s, since %s, at %s. Send the message from the page.", who, when, url)
		}
		return fmt.Errorf("Already running: %s, since %s, at %s. Send the message from the page, or kyro stop %s first.", who, when, url, id)
	}
	if f.output == "json" {
		var j startedJSON
		j.ID, j.PID, j.URL, j.Folder, j.Model, j.Mode, j.State = e.ID, e.PID, url, e.Folder, e.Model, e.Mode, "already_running"
		j.Session = plan.remoteID
		j.Conversation.ID, j.Conversation.Title, j.Conversation.Turns, j.Conversation.Continued = session.FileID(plan.log), plan.title, plan.turns, true
		b, _ := json.Marshal(j)
		fmt.Fprintln(w, string(b))
		return nil
	}
	printAddress(w, "Remote control is on for this conversation", url)
	fmt.Fprintf(w, "  Already running: %s, since %s.\n", who, when)
	return nil
}

// runHeadlessRemote runs the session without a screen in this process: a
// background session (the child kyro --rc started) or kyro --rc --fg.
func runHeadlessRemote(bridge *tui.Bridge, opts tui.Options, f *startFlags, runID string, plan *rcPlan) error {
	host, _ := os.Hostname()
	h := tui.Headless{RunID: runID, Dir: bg.RunFolder(runID), Foreground: f.foreground, Machine: host}
	stopPrint := make(chan struct{})
	if f.foreground && plan != nil {
		h.Echo = os.Stderr
		// The address and QR code once connected, as kyro --rc prints them.
		go func() {
			e, state := waitStarted(runID, os.Getpid(), stopPrint, 24*time.Hour)
			if state == "connected" {
				printStarted(os.Stdout, plan, e, true, f.output == "json")
				fmt.Fprintln(os.Stdout, "  "+tui.Dim("Ctrl+C ends it (twice: without waiting for the turn)."))
			}
		}()
	}
	end, err := tui.RunHeadless(bridge, opts, h)
	close(stopPrint)
	if err != nil {
		return err
	}
	if end.Exit != 0 {
		return &exitCode{code: end.Exit, err: errors.New(end.Why)}
	}
	return nil
}
