package tui

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/product"
	"github.com/sirxsniper/kyro-harness/internal/remote"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// A page's commands (the console's kyro-harness-remote.md, section 6) come
// into Update as rcCmdMsg and run through the functions the keys call, so
// the permission checks and modes decide, never the page. Each gets one
// result: accepted, refused (set where Kyro refuses), or prompt (it opened
// a prompt, added before the result). The terminal's own message box is
// never touched.

// rcCommands is what the page's commands wait on.
type rcCommands struct {
	res     *rcResult  // the command being run now
	pending *rcPending // one whose prompt is still to open
}

// rcResult is a command's result as it is being made.
type rcResult struct {
	id, by  string
	refused bool
	message string
	what    string
	lines   []remote.Line
	text    *string
	files   []remote.FileResult
	wait    bool // its prompt opens later (a list read in the background)
	// desk: Kyro Desktop's window sent it (its own commands, and what only
	// it may run). result is a desktop command's result; deferred: it is
	// sent later, by the work the command started (rcAck).
	desk     bool
	result   any
	deferred bool
}

// rcPending is a result that waits for the prompt its command opens.
type rcPending struct {
	res   *rcResult
	until time.Time
}

// refuse marks the command refused with its line, which the terminal
// shows too.
func (r *rcResult) refuse(line string) tea.Cmd {
	r.refused, r.message = true, product.Say(line)
	return nil
}

// said keeps a line the screen says while the command runs.
func (r *rcResult) said(text, level string) {
	if len(r.lines) < 50 {
		r.lines = append(r.lines, remote.Line{Level: levelOf(level), Text: remote.Clean(product.Say(text))})
	}
}

// rcCommand runs a page's command.
func (m *model) rcCommand(c rcCmdMsg) tea.Cmd {
	if !m.rcOn() {
		return nil
	}
	res := &rcResult{id: c.ID, by: c.By, desk: m.desk != nil && m.rc.view != nil && m.rc.view.Owns(c.ID)}
	m.rc.cmd.res = res
	before := m.rc.ask.id
	var cmd tea.Cmd
	switch c.Type {
	case "send_message":
		cmd = m.rcSend(c, res)
	case "run_command":
		cmd = m.rcRun(c, res)
	case "set_control":
		cmd = m.rcSet(c, res)
	case "answer":
		cmd = m.rcAnswer(c, res)
	case "stop":
		cmd = m.rcStopWork(c, res)
	case "take_back":
		back := m.takeBack()
		if back == "" {
			cmd = res.refuse("Nothing to take back.")
			break
		}
		res.what, res.text = "taken_back", &back
		if res.desk {
			cmd = m.say(deskBackNotice, "info")
			break
		}
		cmd = m.say("Taken back from the console: what Kyro had not read yet.", "info")
	case "answer_now":
		if cmd = m.answerNow(); cmd == nil {
			res.refuse("There is no thinking to cut short now.")
		} else {
			res.what = "asked"
		}
	case "cancel_queued":
		cmd = res.refuse("Kyro takes back what it has not read as a whole.")
	default:
		if strings.HasPrefix(c.Type, "desktop.") && res.desk {
			cmd = m.deskCommand(c, res) // Kyro Desktop's own (desktop_state.go)
			break
		}
		cmd = res.refuse("Kyro does not know that command.")
	}
	m.rc.cmd.res = nil
	opened := m.rcWatchPrompts()
	if opened == "" && m.rc.ask.id != before && m.rc.ask.id != "" {
		opened = m.rc.ask.id
	}
	switch {
	case res.refused:
		if res.message != "" && len(res.lines) == 0 {
			res.said(res.message, "warn")
		}
	case opened != "" && opened != before:
		m.rcAck(res, opened)
		return tea.Batch(cmd, m.rcStateNow())
	case res.wait:
		m.rc.cmd.pending = &rcPending{res: res, until: time.Now().Add(8 * time.Second)}
		return tea.Batch(cmd, m.rcStateNow())
	case res.deferred:
		return tea.Batch(cmd, m.rcStateNow()) // the work it started answers
	}
	m.rcAck(res, "")
	return tea.Batch(cmd, m.rcStateNow())
}

// rcAck sends a command's result.
func (m *model) rcAck(res *rcResult, prompt string) {
	a := remote.Ack{CommandID: res.id, Status: remote.Accepted, What: res.what, Lines: res.lines, Text: res.text, Files: res.files, Result: res.result}
	switch {
	case res.refused:
		a.Status, a.Message = remote.Refused, firstOf(res.message, 300)
		if a.What == "" {
			a.What = "refused"
		}
	case prompt != "":
		a.Status, a.PromptID = remote.Prompted, prompt
	}
	if a.What == "" && a.Status == remote.Accepted {
		a.What = "done"
	}
	m.mirror().Ack(a)
}

// rcPromptOpened settles a result that waited for its prompt.
func (m *model) rcPromptOpened(id string) {
	if p := m.rc.cmd.pending; p != nil {
		m.rc.cmd.pending = nil
		m.rcAck(p.res, id)
	}
}

// rcPendingDue settles a waiting result whose prompt never came.
func (m *model) rcPendingDue() tea.Cmd {
	if p := m.rc.cmd.pending; p != nil && time.Now().After(p.until) {
		m.rc.cmd.pending = nil
		m.rcAck(p.res, "")
	}
	return nil
}

// rcStateNow sends the state at once after a command changed it.
func (m *model) rcStateNow() tea.Cmd {
	m.rcState(false)
	return nil
}

// rcDeliver is a page message on its way through deliver.
type rcDeliver struct {
	res       *rcResult
	afterTurn bool
}

// rcSend sends a page's message as a message typed and sent with Enter (Tab
// with after_turn): its pasted texts become Kyro's own paste tokens, its
// pictures and files @ mentions of where they were saved, its secrets kept
// out. It is never run as a command.
func (m *model) rcSend(c rcCmdMsg, res *rcResult) tea.Cmd {
	text := c.Text
	var pastes, atts []any
	for i, p := range c.Pastes {
		token := fmt.Sprintf("[pasted text %d]", i+1)
		data, err := readPage(p)
		if err != nil {
			res.files = append(res.files, remote.FileResult{Blob: p.Blob, Status: "refused", Message: firstOf(err.Error(), 300)})
			text = strings.Replace(text, token, "", 1)
			continue
		}
		s := normalPaste(string(data))
		tok := pasteToken(m.keepPaste(s), s)
		if strings.Contains(text, token) {
			text = strings.Replace(text, token, tok, 1)
		} else {
			text = strings.TrimRight(text, "\n") + "\n" + tok
		}
		pastes = append(pastes, remote.Upload(p, pasteLineCount(s)))
		res.files = append(res.files, remote.FileResult{Blob: p.Blob, Status: "attached"})
	}
	var mentions, notes []string
	for _, a := range c.Attachments {
		if a.Err != nil || a.Path == "" {
			why := "The file could not be downloaded."
			if a.Err != nil {
				why = "The file could not be downloaded: " + a.Err.Error()
			}
			res.files = append(res.files, remote.FileResult{Blob: a.Blob, Status: "refused", Message: firstOf(why, 300)})
			continue
		}
		if a.Other {
			if h := m.a.Host(); h != nil {
				os.Remove(a.Path)
				res.files = append(res.files, remote.FileResult{Blob: a.Blob, Status: "refused",
					Message: firstOf("This session works on "+h.Label()+": only pictures and texts reach it from the page.", 300)})
				continue
			}
			notes = append(notes, uploadNote(m.o.Root, a))
			atts = append(atts, remote.Upload(a, 0))
			res.files = append(res.files, remote.FileResult{Blob: a.Blob, Status: "attached"})
			continue
		}
		if why := attachable(a.Path); why != "" {
			res.files = append(res.files, remote.FileResult{Blob: a.Blob, Status: "refused", Message: why})
			continue
		}
		mentions = append(mentions, mentionFor(m.o.Root, a.Path))
		atts = append(atts, remote.Upload(a, 0))
		res.files = append(res.files, remote.FileResult{Blob: a.Blob, Status: "attached"})
	}
	// The files' mentions and notes go on lines of their own under what was
	// written (no empty first line when nothing was).
	under := func(s, more string) string {
		if s = strings.TrimRight(s, " \n"); s == "" {
			return more
		}
		return s + "\n" + more
	}
	written := strings.TrimRight(text, " \n")
	if len(mentions) > 0 {
		text = under(text, strings.Join(mentions, " "))
	}
	if len(notes) > 0 {
		text = under(text, strings.Join(notes, "\n"))
	}
	if !saysSomething(text, m.pastes) {
		return res.refuse("There is nothing to send.")
	}
	files := text[len(written):] // the lines naming the files ("" when none)
	text, kept := m.keepSecrets(text)
	if len(kept) > 0 {
		m.keptNote = keptNotice(kept)
	}
	from := &rcFrom{id: c.ID, by: c.By, attachments: atts, pastes: pastes, afterTurn: c.AfterTurn}
	if m.desk != nil && len(mentions)+len(notes) > 0 && written != "" && strings.HasSuffix(text, files) {
		// Kyro Desktop shows the message as written; its files are the
		// chips under it.
		from.shown = strings.TrimSuffix(text, files)
	}
	m.rc.items.from = from
	defer func() { m.rc.items.from = nil }()
	m.sentAt = time.Now()
	cmd := m.deliver(text, &rcDeliver{res: res, afterTurn: c.AfterTurn})
	if note := m.keptNote; note != "" {
		m.keptNote = ""
		cmd = tea.Sequence(cmd, m.say(note, "info"))
	}
	m.rcSyncHistory()
	return cmd
}

// readPage reads a page's text upload, at most 200 KB (Kyro reads the
// first 200 KB of a text, as it does of an attached file).
func readPage(f remote.FileRef) ([]byte, error) {
	if f.Err != nil {
		return nil, f.Err
	}
	if f.Path == "" {
		return nil, fmt.Errorf("the pasted text could not be downloaded")
	}
	b, err := os.ReadFile(f.Path)
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(b) {
		return nil, fmt.Errorf("a pasted text that is not text")
	}
	return b, nil
}

// attachable says why a downloaded file cannot be attached ("" when it
// can): a picture or a text file only, as at the terminal.
func attachable(path string) string {
	if imageMIME(path) != "" {
		return ""
	}
	fh, err := os.Open(path)
	if err != nil {
		return "The file could not be read."
	}
	head := make([]byte, 8192)
	n, _ := io.ReadFull(fh, head)
	fh.Close()
	head = head[:n]
	for i := 0; i < 3 && len(head) > 0 && !utf8.Valid(head); i++ {
		head = head[:len(head)-1] // a character cut at the end
	}
	if !utf8.Valid(head) || strings.ContainsRune(string(head), 0) {
		return "Kyro takes pictures (PNG, JPEG, GIF, WebP) and text files."
	}
	return ""
}

// remoteNote is the terminal's note under a page's message.
func (m *model) remoteNote(note string) string {
	fr := m.rc.items.from
	if fr == nil {
		return note
	}
	by := "from the console"
	if fr.by != "" {
		by += " (" + fr.by + ")"
	}
	if note == "" {
		return "· " + by
	}
	return note + " · " + by
}

// commandsOffPage are the commands a page never runs: what acts only on
// the terminal, quitting, and remote control itself.
// commandsOnDesk are those of commandsOffPage that Kyro Desktop's window
// runs: remote control (its link beside the window), and worktrees (a new
// one goes on in a session of its own: the window opens it).
var commandsOnDesk = map[string]bool{"remote-control": true, "rc": true, "worktree": true, "worktrees": true}

var commandsOffPage = map[string]bool{"copy": true, "terminal-setup": true, "exit": true, "quit": true, "remote-control": true, "rc": true, "hotkeys": true, "keys": true, "worktree": true, "worktrees": true}

// rcRun runs a page's command as /name args typed with Enter.
func (m *model) rcRun(c rcCmdMsg, res *rcResult) tea.Cmd {
	name := strings.TrimSpace(c.Name)
	if res.desk && commandsOnDesk[name] {
		res.what = "ran"
		line := "/" + name
		if a := strings.TrimSpace(c.Args); a != "" {
			line += " " + a
		}
		return m.slash(line)
	}
	if name == "" || commandsOffPage[name] || strings.ContainsAny(name, " \n") {
		return res.refuse("/" + name + " is only run in the terminal.")
	}
	if _, work := m.o.Commands[name]; work && m.running {
		return res.refuse("Kyro is working; wait for it to finish or press Esc first.")
	}
	res.what = "ran"
	line := "/" + name
	if a := strings.TrimSpace(c.Args); a != "" {
		line += " " + a
	}
	switch name {
	case "model", "connect", "resume", "sessions", "history", "effort", "rewind", "fork", "settings", "config", "permissions", "bench", "search", "find":
		res.wait = true // its picker may come after a list is read
	}
	m.rcSyncHistory()
	return m.slash(line)
}

// rcSet changes a setting through the setter its picker calls.
func (m *model) rcSet(c rcCmdMsg, res *rcResult) tea.Cmd {
	var s string
	var b bool
	json.Unmarshal(c.Value, &s)
	isBool := json.Unmarshal(c.Value, &b) == nil
	res.what = "changed"
	switch c.Name {
	case "mode":
		md, ok := permission.ParseMode(s)
		if !ok {
			return res.refuse("Unknown mode " + s + ".")
		}
		if m.perm != nil && md == nextMode(m.a.Mode()) {
			return m.permShiftTab() // what Shift+Tab does with a box open
		}
		return m.setMode(md)
	case "effort":
		for _, it := range m.effortItems() {
			if v, _ := it.Value.(string); v == s || s == "default" && v == "" || s == "off" && v == "none" {
				line := m.setEffort(v)
				return tea.Batch(m.say(line, "ok"), m.waveOn())
			}
		}
		return res.refuse("Unknown level " + s + ". This model takes: " + strings.Join(m.effortNames(), ", ") + ".")
	case "ultracode", "filters":
		if !isBool {
			return res.refuse("Use on or off.")
		}
		if !m.offers(c.Name) {
			return res.refuse(switchNames[c.Name] + " is not available for " + m.modelName() + ".")
		}
		return m.setSwitch(c.Name, b)
	case "model", "submodel", "vision":
		return m.rcSetModel(c.Name, c.Value, res)
	case "agents":
		if _, why, ok := m.consoleAgents(); ok {
			return res.refuse("The Kyro console sets the subagents here (" + why + ").")
		}
		if s == "" {
			var n float64
			if json.Unmarshal(c.Value, &n) == nil {
				s = fmt.Sprint(int(n))
			}
		}
		return m.cmdAgents(s)
	}
	return res.refuse("Kyro has no setting " + c.Name + " to change from a page.")
}

// rcStopWorkflow stops the running workflow for the user (a page's "Stop
// the workflow", target "workflow"): the turn it runs in, when one runs,
// and its agents and jobs, also those it waits for between turns; the
// files stay as they are, and it is kept as stopped in its phase.
func (m *model) rcStopWorkflow(res *rcResult) tea.Cmd {
	if s := m.a.State(); s == nil {
		return res.refuse("No workflow is running.")
	} else if _, wf := s.Snapshot(); wf == nil || wf.Phase == "done" {
		return res.refuse("No workflow is running.")
	}
	var stop tea.Cmd
	if m.running {
		stop = m.stop()
	}
	res.what = "stopping"
	a := m.a
	return tea.Batch(stop, m.say("Stopping the workflow: its agents and jobs stop; the files stay as they are.", "ok"), func() tea.Msg {
		a.StopWorkflow("the user stopped it")
		return nil
	})
}

// rcStopWork is Esc from a page: the turn stops, and the messages Kyro
// had not read go back to that page, not into the terminal's box. With a
// target, that background agent or job alone.
func (m *model) rcStopWork(c rcCmdMsg, res *rcResult) tea.Cmd {
	if c.Target == "workflow" {
		return m.rcStopWorkflow(res)
	}
	if t := c.Target; t != "" {
		var id int
		switch {
		case strings.HasPrefix(t, "job"):
			fmt.Sscan(strings.TrimPrefix(t, "job"), &id)
		case strings.HasPrefix(t, "run"):
			var run int
			fmt.Sscan(strings.TrimPrefix(t, "run"), &run)
			for _, r := range m.a.Runs() {
				if r.ID == run && r.BgID > 0 {
					id = r.BgID
				}
			}
			if id == 0 {
				return res.refuse("That agent works inside the turn: stop the turn to stop it.")
			}
		case strings.HasPrefix(t, "bg"):
			fmt.Sscan(strings.TrimPrefix(t, "bg"), &id)
		}
		if id == 0 {
			return res.refuse("Nothing to stop there.")
		}
		it, err := m.a.StopBackground(id)
		if err != nil {
			return res.refuse(err.Error() + ".")
		}
		if !it.Running {
			return res.refuse(fmt.Sprintf("%s had already ended (%s).", it.Name(), it.State))
		}
		res.what = "stopping"
		return m.say("Stopping "+it.Name()+" ("+it.Label+") from the console.", "ok")
	}
	if !m.running && m.noting == nil && m.loading == nil {
		return res.refuse("Nothing is running.")
	}
	var said tea.Cmd
	if back := m.takeBack(); back != "" {
		res.text = &back
		if res.desk {
			said = m.say(deskBackNotice, "info") // the window puts them back in its message box
		}
	}
	res.what = "stopping"
	// As ctrl+c on a box (keyPermission, keyAsk): the question on screen
	// goes unanswered with the turn, so neither the screen nor the page
	// keeps a box that nothing waits for.
	if m.perm != nil || m.ask != nil {
		p := &m.rc.ask
		p.remote = c.ID
		var wake tea.Cmd
		if m.perm != nil {
			wake = m.answerPerm(agent.PermissionAnswer{Allow: false})
			m.rcStoppedBox()
		} else {
			wake = m.answerAsk(tools.NoAnswer)
		}
		p.remote = ""
		if !m.running || m.stopping {
			return tea.Batch(said, wake)
		}
	}
	return tea.Batch(said, m.stop())
}

// deskBackNotice is Kyro Desktop's line when the messages Kyro had not read
// go back into its message box (taken back, or with a stop).
const deskBackNotice = "Your messages Kyro had not read are back in the message box."

// The agent events of a page's message, as an item's note: Kyro reads it at
// its next step, or after this turn.
const (
	noteTold      = "· Kyro reads it at its next step"
	noteAfterTurn = "· after this turn"
)

// deliver sends a message: as a turn, told to Kyro at its next step while
// it works, kept for after this step, or for once the model is connected.
// rd is a page's message, which never touches the box: where the terminal
// would put text back into the box, it is refused instead.
func (m *model) deliver(text string, rd *rcDeliver) tea.Cmd {
	full := expandPastes(text, m.pastes)
	if len(m.history) == 0 || m.history[len(m.history)-1] != full {
		m.history = append(m.history, full)
		if len(m.history) > historyKeep {
			m.history = m.history[len(m.history)-historyKeep:]
		}
		saveHistory(m.histPath, full, m.history)
	}
	if m.histBox == nil {
		m.histBox = map[string]string{}
	}
	m.histBox[full] = text
	box := text
	if strings.HasPrefix(text, "/") && rd == nil {
		// A work command needs the model: while it connects, the
		// command waits for it, as a message does, kept as the box held
		// it so that it comes back that way if the server never answers.
		name, _, _ := strings.Cut(strings.TrimPrefix(text, "/"), " ")
		if _, work := m.o.Commands[name]; work && m.connecting {
			m.afterConnect = box
			return m.emit(static(sDim.Render("  Connecting to the model server; /" + name + " starts as soon as it answers.")))
		}
		return m.slashTyped(box)
	}
	refuse := func(line string) tea.Cmd {
		rd.res.refuse(line)
		return m.say(line, "warn")
	}
	if strings.HasPrefix(text, "!") {
		text = full // a command gets the text itself
		// !! runs it for you alone: Kyro is not told.
		private := strings.HasPrefix(text, "!!")
		command := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(text, "!"), "!"))
		switch {
		case command == "":
			if rd != nil {
				rd.res.refuse("Type a command after !, for example !git status (!! keeps its output from Kyro)")
			}
			return m.say("Type a command after !, for example !git status (!! keeps its output from Kyro)", "info")
		case m.running && rd != nil:
			return refuse("Kyro is working; send the command when this step finishes, or stop Kyro first.")
		case m.running:
			m.setInput([]rune(box), len([]rune(box)))
			return m.say("Kyro is working; your command is kept in the input box. Send it when this step finishes, or press Esc first.", "warn")
		}
		if rd != nil {
			rd.res.what = "started"
		}
		return m.startShellAs(command, private)
	}
	m.noWake = false
	if rd != nil && rd.afterTurn && m.running {
		// Tab while Kyro works: kept for after this turn.
		m.queued = append(m.queued, text)
		rd.res.what = "queued"
		if m.desk == nil {
			// Kyro Desktop's queue strip shows it; the next turn's own
			// message is its place in the conversation.
			m.rcUser(text, noteAfterTurn, false, false)
			m.rc.items.queued = append(m.rc.items.queued, m.rc.items.lastUser)
		}
		m.rc.cover++
		defer func() { m.rc.cover-- }()
		note := m.remoteNote(noteAfterTurn)
		return m.emit(func(w int) string { return renderUserWith(text, note, w) })
	}
	if m.running && m.agentTurn {
		// Kyro reads it at its next step, and stops waiting for a
		// subagent or a job to answer it.
		m.a.Tell(full)
		kept := len(m.told)
		m.keepTold(full, text)
		if rd != nil {
			rd.res.what = "told"
		}
		if m.desk != nil && len(m.told) > kept {
			// Kyro Desktop's queue strip shows it until Kyro reads it; the
			// conversation from then on (deskToldRead), never when taken
			// back.
			m.told[len(m.told)-1].item = m.rcUserFields(text, noteTold, false, false)
		} else {
			m.rcUser(text, noteTold, false, false)
			m.rc.items.told = append(m.rc.items.told, m.rc.items.lastUser)
		}
		m.rc.cover++
		defer func() { m.rc.cover-- }()
		note := m.remoteNote(noteTold)
		return m.emit(func(w int) string { return renderUserWith(text, note, w) })
	}
	if m.running {
		m.queued = append(m.queued, text)
		if rd != nil {
			rd.res.what = "queued"
		}
		if m.desk == nil {
			m.rcUser(text, "· after this step", false, false) // Kyro Desktop: its queue strip, then the next turn
			m.rc.items.queued = append(m.rc.items.queued, m.rc.items.lastUser)
		}
		m.rc.cover++
		defer func() { m.rc.cover-- }()
		return m.emit(func(w int) string {
			return sDim.Render("  Queued for when this step finishes: " + truncate(text, w-40))
		})
	}
	if m.connecting {
		if rd != nil {
			rd.res.what = "waiting_for_connection"
			if m.afterConnect != "" {
				text = m.afterConnect + "\n\n" + text // added to, never replaced
			}
		}
		m.afterConnect = text
		return m.emit(static(sDim.Render("  Connecting to the model server; your message goes as soon as it answers.")))
	}
	if !m.a.HasModel() {
		noServer := m.o.Settings == nil || len(m.o.Settings.Providers) == 0
		if m.o.Reconnect != nil && !noServer {
			mm, err := m.o.Reconnect()
			switch {
			case err == nil:
				m.a.SetModel(mm)
				m.stats = m.a.Stats()
				if rd != nil {
					rd.res.what = "started"
				}
				return tea.Batch(m.say("Connected to "+mm.Provider+" · "+mm.Info.Shown()+".", "ok"), m.startTurn(text), m.weekRefresh(true), m.rcModelsRefresh())
			case !errors.Is(err, config.ErrNoModel):
				still := strings.Replace(strings.TrimSuffix(err.Error(), "."), " does not answer", " still does not answer", 1)
				if rd != nil {
					return refuse(still + ". Change the server in the terminal (/settings › Servers and keys).")
				}
				m.setInput([]rune(text), len([]rune(text)))
				return m.say(still+". Your message is kept in the input box; change the server in /settings → Servers and keys.", "error")
			}
		}
		if rd != nil {
			// The page has its own model menu: it chooses there.
			rd.res.what = "no_model"
			return refuse(noModelPage)
		}
		m.setInput([]rune(text), len([]rune(text)))
		if noServer {
			m.pick = m.connectPicker()
			return m.say("No model server is set up yet. Connect one first; your message is kept.", "warn")
		}
		return tea.Batch(m.say(noModelKept, "warn"), m.chooseToStart())
	}
	if rd != nil {
		rd.res.what = "started"
	}
	return m.startTurn(text)
}
