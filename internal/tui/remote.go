package tui

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/bg"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/product"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/remote"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/signin"
	"github.com/sirxsniper/kyro-harness/internal/version"
)

// Remote control (/remote-control) shares this session with the Kyro
// console, so it can be watched and driven from a browser or a phone: what
// the screen shows goes out as items and state (remote_items.go,
// remote_state.go), its prompts as items a page answers
// (remote_prompts.go), and the page's commands come back into Update and
// run through the same functions as the keys (remote_input.go). The only
// credential is the Kyro account sign-in of the console's server; an API
// key is refused by the console, and Kyro says so before it tries.

// rcState is remote control's part of the screen.
type rcState struct {
	mirror  *remote.Mirror // the transcript, kept while remote control is on (rcKeep)
	link    *remote.Link   // nil while it is off
	view    *remote.View   // Kyro Desktop's window, which watches for the whole session (desktop.go)
	server  string         // the server whose sign-in it uses
	base    string         // and its address
	status  remote.Status
	gen     int    // the link's number: news of an earlier link that is still ending is not its
	session string // the remote's session id: the same URL each time for this conversation
	// sessionFor is the log path session was made from: another log (after
	// /new or /resume while off) makes it again.
	sessionFor string
	linkID     string         // the session id the running link was started with
	lock       *bg.RemoteLock // that id's lock, held while the link runs (nil: none)
	recorded   string         // the remote id and address last recorded in the conversation's log
	shownAt    string         // the address last shown with its QR code
	ticking    bool           // its state timer runs
	logFile    *os.File       // remote.log
	files      rcFiles        // the project's files, for the page's @ list
	histMu     sync.Mutex
	hist       []string // the messages sent, for the page's recall (read off the screen's loop)

	cover int // > 0 while the screen prints what an item already shows

	items  rcItems
	ask    rcPrompts
	cmd    rcCommands
	models rcModels // the model list the page's model controls offer
}

// rcStatusMsg is a change of the status of link gen.
type rcStatusMsg struct {
	gen int
	st  remote.Status
}

// rcCmdMsg is a command from a page.
type rcCmdMsg remote.Command

// rcTickMsg is remote control's state timer.
type rcTickMsg struct{}

// mirror is the transcript, made on first use.
func (m *model) mirror() *remote.Mirror {
	if m.rc.mirror == nil {
		m.rc.mirror = remote.NewMirror()
	}
	return m.rc.mirror
}

// rcOn reports whether anything watches the mirror: remote control's
// link, or Kyro Desktop's window. The items, state and prompts are kept
// and the page's commands run while it does.
func (m *model) rcOn() bool { return m.rc.link != nil || m.rc.view != nil }

// rcLinked reports whether remote control (the console link) is on.
func (m *model) rcLinked() bool { return m.rc.link != nil }

// cmdRemote is /remote-control: on (no word or "on"), off, or status.
func (m *model) cmdRemote(args string) tea.Cmd {
	switch strings.ToLower(strings.TrimSpace(args)) {
	case "", "on", "start":
		if m.rcLinked() {
			return m.rcShow(true)
		}
		return m.rcStart()
	case "off", "stop", "end":
		if !m.rcLinked() {
			return m.say("Remote control is not on.", "info")
		}
		return m.rcStop("off", "Remote control is off: the page shows the session has ended.")
	case "status":
		if !m.rcLinked() {
			return m.say("Remote control is off. /remote-control turns it on.", "info")
		}
		return m.rcShow(true)
	}
	return m.say("Use /remote-control to turn it on, /remote-control off, or /remote-control status.", "warn")
}

// rcServer is the Kyro console server remote control uses (RemoteServer
// for the model in use).
func (m *model) rcServer() (p config.Provider, why string) {
	return RemoteServer(m.o.Settings, m.a.Model().Provider)
}

// RemoteServer is the Kyro console server remote control uses: the one the
// model runs on (current) when it is signed in, else the first one signed
// in. why is what to say when there is none. kyro --rc picks with it too,
// so both paths use the same console.
func RemoteServer(s *config.Settings, current string) (p config.Provider, why string) {
	if s == nil {
		return p, remoteNoConsole
	}
	var kyro []config.Provider
	for _, sp := range s.Providers {
		if sp.Preset == kyroPreset {
			kyro = append(kyro, sp)
		}
	}
	if len(kyro) == 0 {
		return p, remoteNoConsole
	}
	for _, sp := range kyro {
		if sp.Name == current && signin.SignedIn(sp.Name) {
			return sp, ""
		}
	}
	for _, sp := range kyro {
		if signin.SignedIn(sp.Name) {
			return sp, ""
		}
	}
	return p, remote.NeedsSignIn
}

// remoteNoConsole is said when no Kyro console is set up.
const remoteNoConsole = "Remote control works with your Kyro console: sign in to it with kyro login (or /connect › Sign in with your Kyro account), then turn it on again."

// rcTokens is the sign-in remote control sends: the account's access
// token, only to the console that gave it.
type rcTokens struct {
	s    *signin.Session
	base string
}

func (t rcTokens) Token(ctx context.Context) (string, error) { return t.s.TokenFor(ctx, t.base) }
func (t rcTokens) Renew(ctx context.Context, used string) (string, error) {
	return t.s.Renew(ctx, used)
}

// Fatal: no new try mends a missing or ended sign-in, a disabled account,
// or a refresh the console refused.
func (t rcTokens) Fatal(err error) bool {
	var ended *signin.EndedError
	var oe *signin.OAuthError
	return errors.Is(err, signin.ErrNotSignedIn) || errors.Is(err, signin.ErrDisabled) || errors.As(err, &ended) ||
		errors.As(err, &oe) && (oe.Code == "invalid_grant" || oe.Code == "invalid_client")
}

// rcSessionID is the remote id of the conversation open now: the one it
// was last shown under (its log's remote record), else one made from its
// log's path, so a conversation reopened later, here or in a background
// session, gets the same address. It is worked out again when the
// conversation is another one than it was made for (after /new or /resume
// while remote control was off). A session without a log gets one of its
// own for this run.
func (m *model) rcSessionID() string {
	p := m.a.LogPath()
	if p == "" {
		if m.rc.session == "" || m.rc.sessionFor != "" {
			var b [12]byte
			rand.Read(b[:])
			m.rc.session, m.rc.sessionFor = "kyro-"+hex.EncodeToString(b[:]), ""
		}
		return m.rc.session
	}
	if abs, err := filepath.Abs(p); err == nil {
		p = filepath.Clean(abs)
	}
	if m.rc.session == "" || m.rc.sessionFor != p {
		m.rc.session, m.rc.sessionFor = session.RemoteID(p), p
	}
	return m.rc.session
}

// RemoteInUse is what remote control says when another Kyro Code holds
// the chat of remote id id: who holds it, then here, what to do.
func RemoteInUse(id, here string) string {
	e, ok := bg.Holder(id)
	if !ok {
		return "This conversation's chat is in use by another " + product.Name() + ". " + here
	}
	who := fmt.Sprintf("%s PID %d", product.Name(), e.PID)
	if e.ID != "" && e.Kind == bg.KindRemote {
		who = fmt.Sprintf("the background session %s (PID %d)", e.ID, e.PID)
	}
	return "This conversation's chat is in use by " + who + ", which went on to another conversation in it with /new. " + here
}

// rcStart turns remote control on.
func (m *model) rcStart() tea.Cmd {
	p, why := m.rcServer()
	if why != "" {
		if m.o.Headless {
			return m.hlEnd(why, "refused", 1)
		}
		return m.say(why, "warn")
	}
	id := m.rcSessionID()
	// Only one process sends a remote id at once.
	lock, free, _ := bg.LockRemote(id)
	if !free {
		if m.o.Headless {
			return m.hlEnd(RemoteInUse(id, "End remote control there first, or --new here."), "refused", 1)
		}
		return m.say(RemoteInUse(id, "End remote control there first, or use /rc there."), "warn")
	}
	m.rc.lock, m.rc.linkID = lock, id
	s := signin.For(p.Name)
	b := m.bridge
	m.rc.gen++
	gen := m.rc.gen
	send := func(msg tea.Msg) {
		if b != nil {
			b.send(msg)
		}
	}
	dir := config.Path("tmp", "remote")
	if m.rc.logFile == nil {
		if err := os.MkdirAll(config.Path("logs"), 0o700); err == nil {
			m.rc.logFile, _ = os.OpenFile(config.Path("logs", "remote.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		}
	}
	host, _ := os.Hostname()
	folder := m.o.Root
	if h := m.a.Host(); h != nil {
		folder = h.Label()
	}
	cfg := remote.Config{
		Base:      p.BaseURL,
		Hello:     remote.Hello{Session: id, Title: m.rcTitle(), Folder: folder, Host: host, Version: m.o.Version, App: product.Name()},
		Tokens:    rcTokens{s: s, base: p.BaseURL},
		Transport: provider.Transport(),
		UserAgent: provider.UserAgent(version.Version, runtime.GOOS),
		Mirror:    m.mirror(),
		Deliver:   func(c remote.Command) { send(rcCmdMsg(c)) },
		Complete:  m.rcComplete,
		OnStatus:  func(st remote.Status) { send(rcStatusMsg{gen: gen, st: st}) },
		Dir:       dir,
		Uploads:   filepath.Join(m.o.Root, ".kyro", "uploads"),
	}
	if m.rc.logFile != nil {
		cfg.Log = m.rc.logFile
	}
	m.rc.server, m.rc.base, m.rc.shownAt = p.Name, p.BaseURL, ""
	m.rc.status = remote.Status{State: remote.Connecting}
	m.rcSyncHistory()
	m.rcIndexFiles()
	agent.SetMirrored(true)
	m.rcKeep()
	m.rcState(true)
	m.rc.link = remote.Start(cfg)
	m.statusAt = time.Time{}
	m.regSync(true)
	return tea.Batch(m.rcSay("Remote control: connecting to "+signin.Console(p.BaseURL)+" with "+p.Name+"'s Kyro sign-in…", "info"), m.rcTickOn(), m.rcModelsRefresh())
}

// rcKeep has the mirror keep the transcript from now on: remote control
// is turning on. Off, the screen keeps none of it (Run: a session's tool
// outputs run to 16 MB), so the conversation so far goes in first, in
// brief, as for a reopened session, and the items being written start
// afresh. A background session keeps it from its start, for its log.
func (m *model) rcKeep() {
	mr := m.mirror()
	if mr.Keeping() {
		return
	}
	mr.Keep(true)
	it := &m.rc.items
	it.text, it.reason, it.turnUser, it.lastUser, it.todo = "", "", nil, "", ""
	if h := m.rcHistory(); h != nil {
		mr.Add("h", "history", "", h)
	}
}

// rcMirrorOff is the mirror's side of every end of remote control (turned
// off, ended by the console, signed out): the agent stops mirroring, and a
// screen session drops the transcript it kept for the page. A session
// without a screen keeps it: it ends with its remote control.
func (m *model) rcMirrorOff() {
	if m.rc.view != nil {
		return // Kyro Desktop's window still watches
	}
	agent.SetMirrored(false)
	if !m.o.Headless {
		m.mirror().Keep(false)
	}
}

// rcStop turns remote control off: bye to the console, in the background.
// The transcript goes with it (the link has sent what it holds): kept only
// while remote control is on.
func (m *model) rcStop(why, line string) tea.Cmd {
	l := m.rc.link
	m.rc.link = nil
	rcUnlockWhenDone(l, m.rcLetGo())
	m.rcMirrorOff()
	m.rc.status = remote.Status{State: remote.Ended, EndedBy: why}
	m.statusAt = time.Time{}
	m.rcPromptsOff()
	var say tea.Cmd
	if line != "" {
		say = m.rcSay(line, "info")
	}
	m.regSync(true)
	stop := func() tea.Msg {
		if l != nil {
			l.Stop(why)
		}
		return nil
	}
	if m.o.Headless && m.hl != nil {
		// A session without a screen has no other way in: turned off from
		// the page, it ends once the bye is out.
		m.hl.cut = l
		return tea.Sequence(tea.Batch(say, stop), m.hlEnd("Remote control turned off from the page: ended. kyro --rc in "+m.o.Root+" brings it back in the same chat.", "off", 0))
	}
	return tea.Batch(say, stop)
}

// rcLetGo hands back the running link's lock, for the caller to give back
// once the link has ended, and forgets the link's id.
func (m *model) rcLetGo() *bg.RemoteLock {
	lock := m.rc.lock
	m.rc.lock, m.rc.linkID, m.rc.recorded = nil, "", ""
	return lock
}

// rcUnlockWhenDone gives lock back once link l has ended.
func rcUnlockWhenDone(l *remote.Link, lock *bg.RemoteLock) {
	if lock == nil {
		return
	}
	if l == nil {
		bg.UnlockRemote(lock)
		return
	}
	go func() {
		<-l.Done()
		bg.UnlockRemote(lock)
	}()
}

// rcQuit ends remote control as Kyro closes: bye, up to two seconds. It
// reports whether the bye went out (false: remote control was off, or not
// connected).
func (m *model) rcQuit() (saidBye bool) {
	lock := m.rcLetGo()
	if l := m.rc.link; l != nil {
		m.rcWorkflow(true) // a workflow still running ends with the session
		m.rc.link = nil
		l.Stop("quit")
		saidBye = l.SaidBye()
	}
	bg.UnlockRemote(lock)
	if m.rc.logFile != nil {
		m.rc.logFile.Close()
	}
	return saidBye
}

// rcSignedOut ends remote control before the server's sign-in ends: the
// link is handed back to stop it first, in the background (nil: it is not
// on, or uses another server). A session without a screen then has no way
// in: the caller ends it with hlCutOff once the sign-in has ended.
func (m *model) rcSignedOut(server string) *remote.Link {
	if m.rc.link == nil || m.rc.server != server {
		return nil
	}
	l := m.rc.link
	m.rc.link = nil
	rcUnlockWhenDone(l, m.rcLetGo())
	m.rcMirrorOff()
	m.rc.status = remote.Status{State: remote.Ended, EndedBy: "signed_out"}
	m.statusAt = time.Time{}
	m.rcPromptsOff()
	m.regSync(true)
	return l
}

// hlCutOff ends a session without a screen whose remote control was ended
// from the page by signing out of server or removing it: nothing could
// reach it any more. l is the link that was stopped, for its bye. nil for
// the screen.
func (m *model) hlCutOff(server, what string, l *remote.Link) tea.Cmd {
	if !m.o.Headless || m.hl == nil {
		return nil
	}
	m.hl.cut = l
	m.hl.log.line("remote", what+" "+server+" from the page")
	return m.hlEnd(what+" "+server+" from the page: ended. kyro login, then kyro --rc in "+m.o.Root+" brings it back in the same chat.", "signed_out", 0)
}

// rcOnStatus takes a change of the link's status: the address and its QR
// code the first time it connects, and why it ended when the console or
// the sign-in ended it.
func (m *model) rcOnStatus(s remote.Status) tea.Cmd {
	if m.rc.link == nil {
		return nil // a stopped link's last news
	}
	m.rc.status = s
	m.statusAt = time.Time{}
	m.hlStatus(s)
	switch s.State {
	case remote.Connected:
		m.rcRecord()
		m.regSync(true)
		if s.URL != "" && s.URL != m.rc.shownAt {
			m.rc.shownAt = s.URL
			return tea.Batch(m.rcShow(false), m.hlConnected())
		}
	case remote.Ended:
		l := m.rc.link
		m.rc.link = nil
		rcUnlockWhenDone(l, m.rcLetGo())
		m.rcMirrorOff()
		m.rcPromptsOff()
		m.regSync(true)
		level, why := "warn", s.Why
		switch {
		case why == "" && s.EndedBy == "off":
			why, level = "Remote control ended.", "info"
		case why == "":
			why = "Remote control ended."
		}
		if m.o.Headless {
			// Nothing can reach a session without a screen any more: it
			// ends too, with 1 when the console refused it.
			exit := 0
			if s.EndedBy == "refused" || s.EndedBy == "too_many" {
				exit = 1
			}
			return tea.Batch(m.rcSay(why, level), m.hlEnd(why, s.EndedBy, exit))
		}
		if m.desk != nil {
			// Kyro Desktop's window draws the conversation's items, never
			// the terminal's lines: why it ended is a notice there (the
			// switch in Settings says it too, deskPart), or the window
			// lost remote control without a word when the page's End, a
			// sign-out or the console ended it.
			return m.say(why, level)
		}
		return m.rcSay(why, level)
	}
	return nil
}

// rcRecord keeps where the conversation is shown: a remote record in its
// log (when it is not the last one there), so it goes back to this chat
// when it is opened again, and the folder's last remote conversation, so
// kyro --rc here goes on with it.
func (m *model) rcRecord() {
	id, url := m.rc.linkID, m.rc.status.URL
	p := m.a.LogPath()
	if id == "" || p == "" {
		return
	}
	if abs, err := filepath.Abs(p); err == nil {
		p = filepath.Clean(abs)
	}
	key := p + "\x00" + id + "\x00" + url
	if m.rc.recorded == key {
		return
	}
	m.rc.recorded = key
	if last, lurl, ok := session.LastRemote(p); !ok || last != id || url != "" && lurl != url {
		session.AddEvent(p, "remote", map[string]string{"session": id, "url": url})
	}
	// The conversation now open is the one this id stands for here.
	m.rc.session, m.rc.sessionFor = id, p
	bg.WriteLast(m.o.Root, bg.Last{Log: p, Session: id, URL: url})
}

// rcShow prints the page's address and its QR code; again: asked for by
// /remote-control while on, with how it stands.
func (m *model) rcShow(again bool) tea.Cmd {
	s := m.rc.status
	if s.URL == "" {
		line := "Remote control is connecting to " + signin.Console(m.rc.base) + "."
		if s.State == remote.Retrying && s.Why != "" {
			line = "Remote control is not connected (" + s.Why + "); it tries again by itself."
		}
		return m.rcSay(line, "info")
	}
	url := s.URL
	watching := ""
	switch s.Viewers {
	case 0:
		watching = "no page is open yet"
	case 1:
		watching = "watched from 1 page"
	default:
		watching = fmt.Sprintf("watched from %d pages", s.Viewers)
	}
	head := "Remote control is on"
	if !again {
		head = "Remote control is on: open this address on your phone or in a browser signed in to your Kyro account"
	}
	rows := remote.QR(url)
	device := ""
	if s.Device != "" {
		device = " · listed as " + s.Device
	}
	return m.rcPrint(func(w int) string {
		var b strings.Builder
		b.WriteString("  " + sAccent.Render("⌁ ") + sBold.Render(head) + "\n")
		b.WriteString("  " + hyperlink(url, sAccent.Underline(true).Render(drawableLine(url))) + "\n")
		b.WriteString("  " + sDim.Render(watching+device+" · /remote-control off ends it") + "\n")
		if len(rows) > 0 && w >= cells(rows[0])+4 && !again {
			b.WriteString("\n")
			for _, r := range rows {
				b.WriteString("  " + r + "\n")
			}
		}
		return b.String()
	})
}

// rcSay is a line about remote control itself: on the screen only, as the
// page has its own words for it.
func (m *model) rcSay(text, level string) tea.Cmd {
	return m.rcPrint(func(w int) string { return renderNotice(agent.Event{Text: text, Level: level}, w) })
}

// rcPrint prints a block the page does not get.
func (m *model) rcPrint(b block) tea.Cmd {
	m.rc.cover++
	defer func() { m.rc.cover-- }()
	return m.emit(b)
}

// rcChip is the status bar's chip while remote control is on ("" while
// off).
func (m *model) rcChip() string {
	if !m.rcLinked() {
		return ""
	}
	s := m.rc.status
	text := "⌁ remote"
	switch s.State {
	case remote.Connected:
		switch s.Viewers {
		case 0:
		case 1:
			text += " · 1 watching"
		default:
			text += fmt.Sprintf(" · %d watching", s.Viewers)
		}
		return chip(text, cLight, cInfoBG)
	case remote.Retrying:
		if left := time.Until(s.RetryAt); left > time.Second {
			text += fmt.Sprintf(" · not connected, again in %ds", int(left.Round(time.Second)/time.Second))
		} else {
			text += " · not connected"
		}
		return chip(text, cWarn, cWarnBG)
	}
	return chip(text+" · connecting…", cLight, cInfoBG)
}

// rcTickOn starts remote control's state timer, a quarter of a second.
func (m *model) rcTickOn() tea.Cmd {
	if m.rc.ticking {
		return nil
	}
	m.rc.ticking = true
	every := 250 * time.Millisecond
	if m.desk != nil && !m.running && !m.rcLinked() {
		// An idle session of Kyro Desktop's: its state is looked at every
		// 2 s while the window shows it (as often as the machine's figures
		// are sampled), every 5 s while it does not (a command or an event
		// sends it at once; a turn looks four times a second again).
		every = hwEvery
		if m.away() {
			every = 5 * time.Second
		}
	}
	return tea.Tick(every, func(time.Time) tea.Msg { return rcTickMsg{} })
}

// rcOnTick sends the state that changed and settles results that waited.
func (m *model) rcOnTick() tea.Cmd {
	m.rc.ticking = false
	if !m.rcOn() {
		return nil
	}
	m.deskToldRead() // a message Kyro read leaves the window's queue strip for its conversation
	m.rcState(false)
	m.rcWorkflow(false) // a stop from the screen, a new goal, a rewind
	m.rcJobTails()
	cmd := tea.Batch(m.rcPendingDue(), m.rcModelsDue())
	if m.rc.status.State == remote.Retrying {
		m.statusAt = time.Time{} // the countdown on the chip
	}
	return tea.Batch(cmd, m.rcTickOn())
}

// rcTitle is the session's title for the page.
func (m *model) rcTitle() string {
	if m.sessName != "" {
		return m.sessName
	}
	return sessionTitle(m)
}

// rcSyncHistory keeps a copy of the messages sent for the page's recall,
// which is read off the screen's loop.
func (m *model) rcSyncHistory() {
	m.rc.histMu.Lock()
	m.rc.hist = append(m.rc.hist[:0:0], m.history...)
	m.rc.histMu.Unlock()
}

// rcFiles is the project's file list for the page's @ list.
type rcFiles struct {
	mu    sync.Mutex
	files []fileEntry
	at    time.Time
}

// rcIndexFiles lists the project's files in the background.
func (m *model) rcIndexFiles() {
	root := m.o.Root
	f := &m.rc.files
	f.mu.Lock()
	fresh := f.files != nil && time.Since(f.at) < 20*time.Second
	f.mu.Unlock()
	if fresh || root == "" {
		return
	}
	go func() {
		files := listProjectFiles(root, maxIndexFiles)
		f.mu.Lock()
		f.files, f.at = files, time.Now()
		f.mu.Unlock()
	}()
}

// rcComplete answers a page's completion, off the screen's loop: files for
// its @ list, earlier messages for its recall.
func (m *model) rcComplete(c remote.Command) remote.Ack {
	var out []remote.Completion
	switch c.What {
	case "file":
		m.rc.files.mu.Lock()
		files := m.rc.files.files
		stale := time.Since(m.rc.files.at) > 20*time.Second
		m.rc.files.mu.Unlock()
		if stale && m.o.Root != "" {
			// Read the folder again now, so a file written since (by a turn,
			// or by hand) is in this very list.
			files = listProjectFiles(m.o.Root, maxIndexFiles)
			m.rc.files.mu.Lock()
			m.rc.files.files, m.rc.files.at = files, time.Now()
			m.rc.files.mu.Unlock()
		}
		for _, f := range matchEntries(files, c.Query, 50) {
			detail := f.rel
			if m.desk != nil {
				detail = deskFileDetail(f.rel, f.size) // Kyro Desktop's rows: the size, or "image"
			}
			out = append(out, remote.Completion{Value: f.rel, Label: filepath.Base(f.rel), Detail: detail})
		}
	case "history":
		m.rc.histMu.Lock()
		hist := append([]string(nil), m.rc.hist...)
		m.rc.histMu.Unlock()
		q := strings.ToLower(c.Query)
		for i := len(hist) - 1; i >= 0 && len(out) < 50; i-- {
			if q == "" || strings.HasPrefix(strings.ToLower(hist[i]), q) || strings.Contains(strings.ToLower(hist[i]), q) {
				out = append(out, remote.Completion{Value: hist[i], Label: firstOf(hist[i], 120)})
			}
		}
	default:
		return remote.Refuse(c.ID, "Kyro offers no completions of that kind.")
	}
	return remote.Ack{CommandID: c.ID, Status: remote.Accepted, What: "completed", Completions: out}
}

// firstOf is the first line of s, at most n characters.
func firstOf(s string, n int) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i] + " …"
	}
	if r := []rune(s); len(r) > n {
		s = string(r[:n-1]) + "…"
	}
	return s
}
