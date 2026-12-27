package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/bg"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/remote"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// A session without a screen (kyro --rc, kyro --rc --fg) runs the same
// model as the screen: the same agent, extensions and command path, with
// remote control on from the start. Nothing is drawn, the terminal is
// never asked anything, and the page is the only way in: its messages,
// answers and commands come in through the same functions as the keys.
// What it does goes to session.log in its run folder, written from the
// items the page gets.

// headlessOn is set while a session without a screen runs: termWrite then
// writes nothing.
var headlessOn atomic.Bool

// Headless is what a session without a screen needs besides the options.
type Headless struct {
	RunID      string    // its id, as kyro ps shows it
	Dir        string    // its run folder: session.log, ended.json, stop.json
	Foreground bool      // kyro --rc --fg: in a terminal, which gets the log lines too
	Echo       io.Writer // where the log lines also go (nil: nowhere)
	Machine    string    // this computer's name, for the page
	// Idle is how long it may go without reaching the console before it
	// ends itself (0: 24 hours).
	Idle time.Duration
}

// Ended is how a session without a screen ended.
type Ended struct {
	Why  string // in words
	By   string // stop, console, idle, signed_out, off, refused, too_many, replaced, offline, error
	Exit int    // the exit code: 0 for a stop, End, idle or sign-out; 1 for a refusal or error
	URL  string // the page's address it had
	Bye  bool   // the bye went out to the console as it ended
}

// headless is the model's part while it runs without a screen.
type headless struct {
	h        Headless
	log      *sessionLog
	started  time.Time
	stopping bool
	stopAt   time.Time
	stopBy   string
	end      *Ended
	shown    bool      // connected once: the address was logged and the page told
	lastUp   time.Time // when it was last connected (or started)
	lastRC   string    // the remote state last logged
	logged   map[string]bool
	waitAsk  string       // what the page is asked now, for the registry
	bye      bool         // the bye went out as it ended
	cut      *remote.Link // the link the page's sign-out or removal stopped
	downAt   time.Time    // when the connection was lost (zero while connected)
	tries    int          // the tries since then
}

// The messages of a session without a screen.
type hlMsg interface{ hlMsg() }

type hlStartMsg struct{}
type hlTickMsg struct{}
type hlWaitMsg struct{}

// hlStopMsg asks the session to stop: by says who asked; force skips the
// wait for the running turn (a second Ctrl+C).
type hlStopMsg struct {
	by    string
	force bool
}

func (hlStartMsg) hlMsg() {}
func (hlTickMsg) hlMsg()  {}
func (hlWaitMsg) hlMsg()  {}
func (hlStopMsg) hlMsg()  {}

// prepareHeadless settles the colours without asking the terminal: no
// colours, a dark background. prepareTerminal is a no-op from then on.
func prepareHeadless() {
	bgOnce.Do(func() {
		termMu.Lock()
		coloursAre = "no colours (without a screen)"
		termMu.Unlock()
		lipgloss.SetColorProfile(termenv.Ascii)
		lipgloss.SetHasDarkBackground(true)
		buildStyles()
	})
}

// RunHeadless runs the session without a screen until it is stopped, its
// remote control ends, or it fails. The agent in o must have been created
// with b as its UI, and its model connected. It returns how it ended.
func RunHeadless(b *Bridge, o Options, h Headless) (Ended, error) {
	headlessOn.Store(true)
	defer headlessOn.Store(false)
	prepareHeadless()
	o.Headless, o.FullWindow, o.UpdateCheck = true, false, nil
	o.Untrusted, o.NeedsModel, o.OpenResume = false, false, false
	if h.Idle <= 0 {
		h.Idle = 24 * time.Hour
	}
	if h.Machine == "" {
		h.Machine, _ = os.Hostname()
	}
	m := newModel(o)
	m.bridge = b
	m.pics = newPicStore(picTerm{never: true}, o.Settings)
	m.hl = &headless{h: h, started: time.Now(), lastUp: time.Now(), logged: map[string]bool{}}
	m.hl.log = openSessionLog(h.Dir, h.Echo)
	m.mirror().Observe(m.hl.observe)
	m.hlStarted()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := tea.NewProgram(m, tea.WithoutRenderer(), tea.WithInput(nil), tea.WithOutput(io.Discard),
		tea.WithoutSignalHandler(), tea.WithContext(ctx))
	b.p = p
	done := make(chan struct{})
	go func() {
		for {
			select {
			case msg := <-b.q:
				p.Send(msg)
			case <-done:
				return
			}
		}
	}()
	// Stop requests: kyro stop and kyro --kill (Windows' stop event,
	// SIGTERM elsewhere), Ctrl+C in the terminal of --fg, and on Windows
	// the console's close, logoff and shutdown events (SIGTERM to Go). A
	// request from outside leaves the programs the session started running
	// (the running command and the jobs); Ctrl+C ends them as Esc does.
	stopEvent := bg.ListenStopEvent(func() {
		tools.LeaveRunning()
		b.send(hlStopMsg{by: m.hl.askedBy("")})
	})
	sigs := make(chan os.Signal, 4)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM)
	if runtime.GOOS != "windows" && h.Foreground {
		signal.Notify(sigs, syscall.SIGHUP) // the terminal closed: stop as asked
	}
	go func() {
		var lastInt time.Time
		for {
			select {
			case s := <-sigs:
				switch s {
				case os.Interrupt:
					force := time.Since(lastInt) < 3*time.Second
					lastInt = time.Now()
					b.send(hlStopMsg{by: m.hl.askedBy("Ctrl+C"), force: force})
				default:
					if s == syscall.SIGTERM {
						tools.LeaveRunning()
					}
					b.send(hlStopMsg{by: m.hl.askedBy("a stop signal")})
				}
			case <-done:
				return
			}
		}
	}()
	_, err := p.Run()
	signal.Stop(sigs)
	stopEvent()
	close(done)
	m.hl.bye = m.rcQuit() // bye to the console, up to two seconds
	if c := m.hl.cut; c != nil && c.SaidBye() {
		m.hl.bye = true // said by the sign-out or removal that ended it
	}
	end := m.hlFinish(err)
	return end, nil
}

// askedBy is who asked the session to stop: the stop note kyro stop or
// kyro --kill wrote in its run folder, else what.
func (hl *headless) askedBy(what string) string {
	if n, ok := bg.ReadStopNote(hl.h.RunID); ok && time.Since(n.At) < time.Minute {
		by := n.By
		if n.PID > 0 {
			by += fmt.Sprintf(" (PID %d)", n.PID)
		}
		return by
	}
	if what == "" {
		what = "another Kyro Code"
	}
	return what
}

// hlUpdate takes the messages of a session without a screen.
func (m *model) hlUpdate(msg hlMsg) tea.Cmd {
	if m.hl == nil {
		return nil
	}
	switch msg := msg.(type) {
	case hlStartMsg:
		// A fixed size first: it starts what the screen starts on its
		// first size (the reopened conversation's history, Bypass's line).
		_, sized := m.update(tea.WindowSizeMsg{Width: 120, Height: 40})
		cmds := []tea.Cmd{sized, m.rcStart(), m.hlTick()}
		if t := strings.TrimSpace(m.o.FirstMessage); t != "" && m.hl.end == nil {
			cmds = append(cmds, func() tea.Msg { return firstMsg{text: t} })
		}
		return tea.Batch(cmds...)
	case hlTickMsg:
		return m.hlOnTick()
	case hlWaitMsg:
		if m.hl.end != nil {
			return nil
		}
		if !m.running || time.Since(m.hl.stopAt) > 5*time.Second {
			return m.hlEnd("Stopped by "+m.hl.stopBy+".", "stop", 0)
		}
		return tea.Tick(100*time.Millisecond, func(time.Time) tea.Msg { return hlWaitMsg{} })
	case hlStopMsg:
		return m.hlStop(msg.by, msg.force)
	}
	return nil
}

// hlTick is the registry's timer: every 2 seconds.
func (m *model) hlTick() tea.Cmd {
	return tea.Tick(2*time.Second, func(time.Time) tea.Msg { return hlTickMsg{} })
}

func (m *model) hlOnTick() tea.Cmd {
	hl := m.hl
	if hl.end != nil {
		return nil
	}
	m.regSync(false)
	if m.rc.status.State == remote.Connected {
		hl.lastUp = time.Now()
	} else if time.Since(hl.lastUp) > hl.h.Idle {
		return m.hlEnd("Not connected to the console for "+sinceWords(hl.h.Idle)+": ended. kyro --rc brings it back in the same chat.", "offline", 0)
	}
	return m.hlTick()
}

// sinceWords is a duration as the end of a session says it.
func sinceWords(d time.Duration) string {
	if d >= time.Hour && d%time.Hour == 0 {
		h := int(d / time.Hour)
		if h == 1 {
			return "1 hour"
		}
		return fmt.Sprintf("%d hours", h)
	}
	return d.Round(time.Second).String()
}

// hlStop is a stop request: the running turn stops as Esc stops it, the
// page is told, then the session ends (the bye, then the closing path). A
// second request soon after (Ctrl+C twice) does not wait for the turn.
func (m *model) hlStop(by string, force bool) tea.Cmd {
	hl := m.hl
	if hl.end != nil {
		return nil
	}
	if hl.stopping {
		if force {
			return m.hlEnd("Stopped by "+hl.stopBy+".", "stop", 0)
		}
		return nil
	}
	hl.stopping, hl.stopBy, hl.stopAt = true, by, time.Now()
	m.o.Registry.Set(func(e *bg.Entry) { e.State = bg.StateStopping })
	hl.log.line("stop", "asked by "+by)
	m.rcNotice("Stopped by "+by+" on "+hl.h.Machine+".", "info", nil)
	if m.running {
		return tea.Batch(m.stop(), func() tea.Msg { return hlWaitMsg{} })
	}
	return m.hlEnd("Stopped by "+by+".", "stop", 0)
}

// hlEnd ends the session: why in words, by in a word, and the exit code.
// The first end said is the one kept.
func (m *model) hlEnd(why, by string, exit int) tea.Cmd {
	hl := m.hl
	if hl == nil {
		return nil
	}
	if hl.end == nil {
		hl.end = &Ended{Why: why, By: by, Exit: exit, URL: m.rc.status.URL}
		if by == "refused" || exit != 0 {
			m.o.Registry.Set(func(e *bg.Entry) { e.State, e.Error = bg.StateError, why })
		} else {
			m.o.Registry.Set(func(e *bg.Entry) { e.State = bg.StateStopping })
		}
	}
	return tea.Quit
}

// hlStarted writes the first line of the session's log.
func (m *model) hlStarted() {
	hl := m.hl
	parts := []string{m.o.Root}
	if name := m.a.Model().Info.Shown(); name != "" {
		parts = append(parts, name)
	}
	parts = append(parts, modeWord(m.a.Mode()), "Kyro Code "+m.o.Version, fmt.Sprintf("PID %d", os.Getpid()))
	hl.log.line("started", strings.Join(parts, " · "))
}

// modeWord is a mode as a person says it.
func modeWord(md permission.Mode) string {
	switch md {
	case permission.Full:
		return "Bypass"
	case permission.Auto:
		return "Auto"
	}
	return "Ask"
}

// hlConnected tells the page, once, that this Kyro Code runs without a
// screen and how it ends.
func (m *model) hlConnected() tea.Cmd {
	hl := m.hl
	if hl == nil || hl.shown {
		return nil
	}
	hl.shown = true
	where := "in the background"
	if hl.h.Foreground {
		where = "without its screen, in a terminal"
	}
	text := "This Kyro Code runs " + where + " on " + hl.h.Machine + ". End here also ends it; it is saved, and kyro --rc in " +
		m.o.Root + " brings it back in this chat."
	m.mirror().Add("n", "notice", "", remote.Fields{"text": text, "level": "info"})
	return nil
}

// hlStatus logs a change of remote control's status. A connection lost is
// one line however long it takes to come back, and its coming back says
// after how long and how many tries: the log keeps what the session did.
func (m *model) hlStatus(s remote.Status) {
	hl := m.hl
	if hl == nil {
		return
	}
	if s.State == remote.Retrying && !hl.downAt.IsZero() {
		hl.tries++ // still not connected
		return
	}
	if s.State == hl.lastRC {
		return
	}
	prev := hl.lastRC
	hl.lastRC = s.State
	switch s.State {
	case remote.Connected:
		hl.lastUp = time.Now()
		dev := ""
		if s.Device != "" {
			dev = " (" + s.Device + ")"
		}
		switch {
		case !hl.downAt.IsZero():
			hl.log.line("remote", fmt.Sprintf("connected again after %s (%s): %s%s", downWords(time.Since(hl.downAt)), plural1(hl.tries, "try", "tries"), s.URL, dev))
		case prev == "" || prev == remote.Connecting && !hl.shown:
			hl.log.line("remote", "connected: "+s.URL+dev)
		default:
			hl.log.line("remote", "connected again: "+s.URL+dev)
		}
		hl.downAt, hl.tries = time.Time{}, 0
	case remote.Retrying:
		hl.downAt, hl.tries = time.Now(), 1
		why := s.Why
		if why == "" {
			why = "the connection dropped"
		}
		hl.log.line("remote", "not connected ("+why+"); trying again until it is")
	case remote.Ended:
		why := s.Why
		if why == "" {
			why = "ended"
		}
		hl.log.line("remote", why)
	}
}

// downWords is how long the connection was lost, in whole seconds.
func downWords(d time.Duration) string {
	return d.Round(time.Second).String()
}

// hlFinish is the end of the closing path that is the session's own: the
// last lines of its log, its entry taken out of the registry and how it
// ended written for kyro ps. The rest (the closed record, the jobs, the
// language servers, the conversation's log) is closed by the caller.
func (m *model) hlFinish(runErr error) Ended {
	hl := m.hl
	end := Ended{Why: "Ended.", By: "stop"}
	if hl.end != nil {
		end = *hl.end
	}
	if runErr != nil && hl.end == nil {
		end = Ended{Why: "Kyro Code stopped: " + runErr.Error(), By: "error", Exit: 1}
	}
	if end.URL == "" {
		end.URL = m.rc.shownAt
	}
	end.Bye = hl.bye
	if end.By == "stop" {
		if hl.bye {
			hl.log.line("stop", "said bye to the console")
		} else {
			hl.log.line("stop", "not connected to the console, so no bye")
		}
	}
	again := "kyro --rc in " + m.o.Root + " goes on in the same chat"
	if hl.h.RunID != "" {
		again = "kyro --rc --resume " + hl.h.RunID + " goes on in the same chat"
	}
	switch {
	case end.By == "stop" || end.By == "console" || end.By == "idle":
		hl.log.line("ended", "saved: "+again)
	case end.Exit == 0 && !strings.Contains(end.Why, "kyro --rc"):
		// Ended from outside without a refusal (the device signed out on
		// the console): why, and how it comes back.
		hl.log.line("ended", strings.TrimSuffix(end.Why, ".")+"; saved: "+again)
	default:
		hl.log.line("ended", end.Why)
	}
	title := m.rcTitle()
	log := m.a.LogPath()
	m.o.Registry.Close()
	if hl.h.RunID != "" && hl.h.Dir != "" {
		bg.WriteEnded(hl.h.RunID, bg.Ended{Why: end.Why, By: end.By, At: time.Now(), Exit: end.Exit, Bye: end.Bye,
			Conversation: log, Title: title, URL: end.URL, Folder: m.o.Root})
	}
	hl.log.close()
	return end
}

// regSync writes what kyro ps shows into this process's entry: at once
// (now), or at most every 2 seconds.
func (m *model) regSync(now bool) {
	r := m.o.Registry
	if r == nil {
		return
	}
	f := func(e *bg.Entry) {
		if p := m.a.LogPath(); p != "" {
			if abs, err := filepath.Abs(p); err == nil {
				p = abs
			}
			e.Conversation.Log = p
		}
		e.Conversation.Title = m.rcTitle()
		e.Conversation.Turns = len(m.a.Turns())
		md := m.a.Model()
		if md.Provider != "" {
			e.Model = md.Provider + "/" + md.Info.ID
			e.ModelName = md.Info.Shown()
		}
		e.Mode = m.a.Mode().String()
		if m.rcLinked() || m.rc.linkID != "" {
			s := m.rc.status
			rr := &bg.Remote{Session: m.rc.linkID, URL: s.URL, Server: m.rc.server, State: s.State, Viewers: s.Viewers, Why: s.Why}
			if rr.URL == "" {
				rr.URL = m.rc.shownAt
			}
			if s.State == remote.Retrying && !s.RetryAt.IsZero() {
				t := s.RetryAt.UTC()
				rr.RetryAt = &t
			}
			e.Remote = rr
		} else {
			e.Remote = nil
		}
		var jobs []string
		for _, it := range m.a.Background() {
			if it.Running && it.Kind != tools.KindAgent {
				jobs = append(jobs, it.Name())
			}
		}
		e.Jobs = jobs
		if e.State == bg.StateStopping || e.State == bg.StateError {
			return
		}
		e.Waiting = ""
		switch {
		case m.perm != nil || m.ask != nil:
			e.State = bg.StateWaiting
			e.Waiting = m.hlAsked()
		case m.running:
			e.State = bg.StateWorking
		case m.rcLinked() && m.rc.status.State == remote.Connecting:
			e.State = bg.StateConnecting
		case m.rcLinked() && m.rc.status.State == remote.Retrying:
			e.State = bg.StateRetrying
		default:
			e.State = bg.StateIdle
		}
	}
	if now {
		r.Set(f)
	} else {
		r.Update(f)
	}
}

// hlAsked is what the page is asked now, in a few words.
func (m *model) hlAsked() string {
	switch {
	case m.perm != nil:
		r := m.perm.req
		return "Allow " + r.Tool + " " + quoteShort(r.Summary) + "?"
	case m.ask != nil:
		return firstOf(m.ask.q.Text, 100)
	}
	return ""
}

func quoteShort(s string) string {
	s = firstOf(s, 80)
	if s == "" {
		return ""
	}
	return "“" + s + "”"
}

// observe writes the items the page gets into session.log as they
// complete: a message, a reply once done, a tool call once it ended, a
// notice, a question and its answer, a turn's end.
func (hl *headless) observe(it remote.Item) {
	f := it.Fields
	once := func(key string) bool {
		if hl.logged[key] {
			return false
		}
		hl.logged[key] = true
		return true
	}
	switch it.Kind {
	case "user_message":
		if !once(it.ID) {
			return
		}
		from := "from the terminal"
		if s, _ := f["from"].(string); s == "remote" {
			from = "from the page"
		}
		hl.log.line("message", from+": "+cutReply(fieldText(f["text"])))
	case "assistant_message":
		done, _ := f["done"].(bool)
		if !done || !once(it.ID) {
			return
		}
		if r := fieldText(f["refusal"]); r != "" {
			hl.log.line("reply", "declined: "+cutReply(r))
			return
		}
		if t := fieldText(f["text"]); strings.TrimSpace(t) != "" {
			hl.log.line("reply", cutReply(t))
		}
	case "tool_call":
		st, _ := f["status"].(string)
		if st == "" || st == "writing" || st == "running" || !once(it.ID) {
			return
		}
		line := "▸ " + fieldText(f["name"])
		if s := fieldText(f["summary"]); s != "" {
			line += " " + firstOf(s, 160)
		}
		if d := fieldText(f["display"]); d != "" {
			line += " · " + firstOf(d, 80)
		}
		if st != "done" {
			line += " · " + st
		}
		hl.log.line("tool", line)
	case "notice":
		if !once(it.ID) {
			return
		}
		hl.log.line("notice", firstOf(fieldText(f["text"]), 400))
	case "turn_end":
		if !once(it.ID) {
			return
		}
		took := ""
		if ms, ok := number(f["duration_ms"]); ok {
			took = " · " + time.Duration(ms*float64(time.Millisecond)).Round(time.Second).String()
		}
		out, _ := f["outcome"].(string)
		if out == "" {
			out = "done"
		}
		hl.log.line("turn", out+took)
	case "permission", "question", "field", "picker":
		if res, ok := f["resolved"].(map[string]any); ok {
			if !once(it.ID + "/answer") {
				return
			}
			by, _ := res["by"].(string)
			ans := fieldText(res["label"])
			if ans == "" {
				ans = fieldText(res["text"])
			}
			if ans == "" {
				ans = fieldText(res["option_id"])
			}
			switch by {
			case "remote":
				ans += ", from the page"
			case "terminal":
				ans += ", from here"
			default:
				ans = "none: " + by
			}
			hl.log.line("answer", strings.TrimSpace(ans))
			return
		}
		if !once(it.ID) {
			return
		}
		what := fieldText(f["title"])
		if s := fieldText(f["summary"]); s != "" {
			what += " " + quoteShort(s)
		}
		if t := fieldText(f["text"]); t != "" && what == "" {
			what = firstOf(t, 160)
		}
		hl.log.line("waiting", "for an answer on the page: "+strings.TrimSpace(what))
	}
}

// number is a numeric item field.
func number(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	}
	return 0, false
}

// fieldText is an item field as plain text.
func fieldText(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case map[string]any:
		if t, ok := x["text"].(string); ok {
			return t
		}
		if t, ok := x["preview"].(string); ok {
			return t
		}
	case nil:
		return ""
	}
	return fmt.Sprint(v)
}

// replyMax is how much of a reply the log keeps.
const replyMax = 2000

// cutReply is a reply on one line, cut at 2,000 characters.
func cutReply(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > replyMax {
		s = string(r[:replyMax]) + "... (the rest is in the conversation)"
	}
	return s
}

// sessionLog is a background session's session.log: one plain line for
// each thing it did, moved to session.1.log at 10 MB.
type sessionLog struct {
	mu   sync.Mutex
	f    *os.File
	path string
	echo io.Writer
	day  string
	size int64
	// triedMove is when moving the log aside was last tried.
	triedMove time.Time
}

// logMax is the size at which session.log moves aside (a variable for the
// tests).
var logMax int64 = 10 << 20

func openSessionLog(dir string, echo io.Writer) *sessionLog {
	l := &sessionLog{echo: echo}
	if dir == "" {
		return l
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return l
	}
	l.path = filepath.Join(dir, "session.log")
	l.f, _ = os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if fi, err := os.Stat(l.path); err == nil {
		l.size = fi.Size()
	}
	return l
}

// line writes one line: when, what (a word), and the text.
func (l *sessionLog) line(kind, text string) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	stamp := now.Format("15:04:05")
	if d := now.Format("2006-01-02"); d != l.day {
		l.day = d
		stamp = d + " " + stamp
	}
	text = strings.ReplaceAll(text, "\n", " ")
	s := fmt.Sprintf("%s  %-9s %s\n", stamp, kind, text)
	if l.echo != nil {
		io.WriteString(l.echo, s)
	}
	if l.f == nil {
		return
	}
	if l.size+int64(len(s)) > logMax && time.Since(l.triedMove) > time.Minute {
		// Moved aside only when the rename works: on Windows a reader that
		// holds the file without sharing its deletion (an editor; kyro logs
		// -f shares it) keeps it in place, and the move is tried again a
		// minute later rather than starting over in the same file.
		l.triedMove = now
		l.f.Close()
		moved := os.Rename(l.path, filepath.Join(filepath.Dir(l.path), "session.1.log")) == nil
		l.f, _ = os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if moved {
			l.size = 0
		}
		if l.f == nil {
			return
		}
	}
	n, _ := l.f.WriteString(s)
	l.size += int64(n)
}

func (l *sessionLog) close() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f != nil {
		l.f.Close()
		l.f = nil
	}
}
