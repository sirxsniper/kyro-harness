package tui

import (
	"fmt"
	"maps"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// keyBox is keyMain's work for every key but undo, redo and yank.
func (m *model) keyBox(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if handled, cmd := m.keyMention(msg); handled {
		return m, cmd
	}
	if msg.Paste {
		// A file dropped on the terminal arrives as its path: attach it.
		if imgs := pastedImages(m.o.Root, string(msg.Runes)); len(imgs) > 0 {
			return m, m.insertMentions(imgs)
		}
		// Pasted text is text, never keys, however short.
		return m, m.pasteText(string(msg.Runes))
	}
	// Text that arrives in one burst (a paste without bracketed paste, or
	// fast typing over a slow link) comes as one run of letters. Its words
	// are text, never keys: "end", "up" or "enter" must not act as keys.
	if msg.Type == tea.KeyRunes && !msg.Alt && len(msg.Runes) > 1 {
		m.ta.InsertString(string(msg.Runes))
		m.fitInput()
		return m, m.refreshMention()
	}
	switch m.keys.resolve(msg.String()) {
	case "action:copy_reply":
		return m, m.cmdCopy("")
	case "ctrl+r":
		if !m.running || m.ta.Value() == "" {
			return m, m.cmdHistorySearch()
		}
	case "ctrl+c":
		if m.running {
			if m.stopping {
				return m, tea.Quit
			}
			return m, m.stop()
		}
		if v := m.ta.Value(); v != "" {
			// Cleared, not lost: Up brings it back. An earlier message
			// shown from the history is in the history still; the draft
			// put aside for it is what comes back.
			if m.histIdx < 0 {
				m.draft = v
			}
			m.clearInput()
			m.histIdx = -1
			if m.draftBack = m.draft != ""; m.draftBack {
				m.noteInBox("Cleared · ↑ brings it back")
			}
			return m, nil
		}
		if what, _ := m.workRunning(); what != "" || time.Since(m.quitArmed) < 2*time.Second {
			return m, m.quitOrWarn("ctrl+c")
		}
		m.quitArmed = time.Now()
		return m, m.emit(static(sDim.Render("  Press Ctrl+C again to quit.")))
	case "ctrl+d":
		if m.ta.Value() == "" {
			return m, m.quitOrWarn("ctrl+d")
		}
	case "esc":
		if m.running {
			if m.stopping {
				return m, nil
			}
			return m, m.stop()
		}
		if strings.HasPrefix(m.ta.Value(), "/") {
			m.clearInput()
			m.escAt = time.Time{}
			return m, nil
		}
		if time.Since(m.escAt) < escRewindGap {
			m.escAt = time.Time{}
			return m, m.cmdRewind()
		}
		m.escAt = time.Now()
		return m, nil
	case "ctrl+v":
		return m, m.pasteImage()
	case answerNowKey:
		if cmd := m.answerNow(); cmd != nil {
			return m, cmd
		}
	case "backspace":
		// A pasted-text token goes in one piece.
		rs, cur := []rune(m.ta.Value()), m.cursorOffset()
		if start, ok := tokenBefore(rs, cur, m.pastes); ok {
			m.setInput(append(rs[:start:start], rs[cur:]...), start)
			return m, m.refreshMention()
		}
	case "shift+tab": // Ask → Auto → Bypass → Ask
		next := map[permission.Mode]permission.Mode{permission.Ask: permission.Auto, permission.Auto: permission.Full, permission.Full: permission.Ask}[m.a.Mode()]
		return m, m.setMode(next)
	case "ctrl+t":
		return m, m.reasonToggle()
	case "ctrl+g":
		return m, m.openEditor()
	case "ctrl+l":
		return m, m.reflow()
	case "ctrl+o":
		return m, m.openOutput()
	case "tab":
		if m.completeCommand() {
			return m, nil
		}
		if v := m.boxTells(); v != "" {
			// Enter tells Kyro at its next step; Tab keeps it for after this
			// turn, its secrets kept out as Enter keeps them.
			v, kept := m.keepSecrets(v)
			m.queued = append(m.queued, v)
			m.clearInput()
			m.edits.reset()
			cmd := m.emit(func(w int) string {
				return renderUserWith(v, "· after this turn", w)
			})
			if len(kept) > 0 {
				cmd = tea.Sequence(cmd, m.say(keptNotice(kept), "info"))
			}
			return m, cmd
		}
		if m.ta.Value() == "" && m.suggest != "" && len(m.workItems()) == 0 {
			m.takeSuggest()
			return m, nil
		}
		if m.ta.Value() == "" && len(m.workItems()) > 0 {
			return m, m.openWork()
		}
	case "alt+up":
		if cmd, ok := m.takeBackToBox(); ok {
			return m, cmd
		}
	case "right":
		if m.ta.Value() == "" && m.suggest != "" {
			m.takeSuggest()
			return m, nil
		}
	case "ctrl+left", "alt+left", "alt+b":
		// A word at a time, as text fields on Windows and macOS move:
		// an address or a path is many words. The @ list follows the
		// cursor, as it does for the arrows.
		m.cursorTo(wordLeft([]rune(m.ta.Value()), m.cursorOffset()))
		return m, m.refreshMention()
	case "ctrl+right", "alt+right", "alt+f":
		m.cursorTo(wordRight([]rune(m.ta.Value()), m.cursorOffset()))
		return m, m.refreshMention()
	case "up":
		if items := m.menuItems(); len(items) > 0 {
			m.menuSel = clampSel(m.menuSel-1, len(items))
			return m, nil
		}
		if m.draftBack && m.ta.Value() == "" {
			// What Ctrl+C cleared comes back first.
			m.draftBack, m.histIdx = false, -1
			m.restoreDraft()
			return m, nil
		}
		// In an empty box, what was sent while Kyro works and it has not
		// read yet comes back next, to change or drop; past messages after.
		if m.ta.Value() == "" && m.histIdx < 0 && m.unread() {
			if cmd, ok := m.takeBackToBox(); ok {
				return m, cmd
			}
		}
		// Up goes to an earlier message only from the first row; inside a
		// longer message it moves the cursor.
		if m.ta.Line() == 0 && m.ta.LineInfo().RowOffset == 0 && len(m.history) > 0 {
			if m.histIdx < 0 {
				m.draft, m.draftBack = m.ta.Value(), false
				m.histIdx = len(m.history)
			}
			m.histIdx = max(m.histIdx-1, 0)
			m.showHistory()
			return m, nil
		}
	case "down":
		if items := m.menuItems(); len(items) > 0 {
			m.menuSel = clampSel(m.menuSel+1, len(items))
			return m, nil
		}
		// Down goes to a later message only from the last row.
		if li := m.ta.LineInfo(); m.histIdx >= 0 && m.ta.Line() == m.ta.LineCount()-1 && li.RowOffset >= li.Height-1 {
			m.histIdx++
			if m.histIdx >= len(m.history) {
				// Past the newest: the message that was being written.
				m.histIdx = -1
				m.restoreDraft()
			} else {
				m.showHistory()
			}
			return m, nil
		}
	case "enter":
		if v := m.ta.Value(); strings.HasSuffix(v, "\\") && !strings.HasSuffix(v, "\\\\") {
			// A backslash before Enter is a new line, in every terminal.
			r := []rune(strings.TrimSuffix(v, "\\") + "\n")
			m.setInput(r, len(r))
			if m.tipNewline || !shiftEnterSettable(runtime.GOOS, os.Getenv) {
				return m, nil
			}
			m.tipNewline = true
			return m, m.emit(static(sDim.Render("  Tip: /terminal-setup makes Shift+Enter a new line in this terminal.")))
		}
		text := strings.TrimSpace(m.ta.Value())
		if items := m.menuItems(); len(items) > 0 && !strings.Contains(text, " ") {
			text = "/" + items[clampSel(m.menuSel, len(items))].Name
		}
		if !saysSomething(text, m.pastes) {
			// A paste of only spaces, tabs and line ends says nothing, as
			// an empty box does.
			return m, nil
		}
		// A password or key typed in goes no further than this: the model,
		// the session file and the history see only its name.
		text, kept := m.keepSecrets(text)
		if len(kept) == 0 {
			return m.sendText(text)
		}
		m.keptNote = keptNotice(kept)
		mm, cmd := m.sendText(text)
		if note := m.keptNote; note != "" { // not shown with the message
			m.keptNote = ""
			cmd = tea.Sequence(cmd, m.say(note, "info"))
		}
		return mm, cmd
	}
	var cmd tea.Cmd
	m.ta, cmd = m.ta.Update(msg)
	m.fitInput()
	if !strings.HasPrefix(m.ta.Value(), "/") {
		m.menuSel = 0
	}
	return m, tea.Batch(cmd, m.refreshMention())
}

// keptNotice says what was kept out of a message.
func keptNotice(kept []tools.Kept) string {
	var names []string
	kinds := map[string]bool{}
	for _, k := range kept {
		if !slices.Contains(names, "$"+k.Name) {
			names = append(names, "$"+k.Name)
			kinds[k.Kind] = true
		}
	}
	what := "password"
	if !kinds["password"] || len(kinds) > 1 {
		what = "secret"
	}
	if len(names) > 1 {
		what += "s"
	}
	n := "1 "
	if len(names) > 1 {
		n = fmt.Sprint(len(names), " ")
	}
	return n + what + " kept out of the chat as " + strings.Join(names, ", ") + ": the commands that need it get it, the model never sees it, and Kyro forgets it when you close this session."
}

// sendText sends what the user typed: a command, a shell command, or a
// message for Kyro.
func (m *model) sendText(text string) (tea.Model, tea.Cmd) {
	m.sentAt = time.Now()
	m.scrollEnd() // what is sent, and what comes of it, is read at the end
	m.clearInput()
	m.edits.reset()
	m.menuSel = 0
	m.histIdx = -1
	m.draft, m.draftBack = "", false
	// The history keeps what was pasted, not the token that stood for it;
	// what the box held comes back when the message is recalled.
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
	if strings.HasPrefix(text, "/") {
		// A work command needs the model: while it connects, the
		// command waits for it, as a message does, kept as the box held
		// it so that it comes back that way if the server never answers.
		name, _, _ := strings.Cut(strings.TrimPrefix(text, "/"), " ")
		if _, work := m.o.Commands[name]; work && m.connecting {
			m.afterConnect = box
			return m, m.emit(static(sDim.Render("  Connecting to the model server; /" + name + " starts as soon as it answers.")))
		}
		return m, m.slashTyped(box)
	}
	if strings.HasPrefix(text, "!") {
		text = full // a command gets the text itself
		// !! runs it for you alone: Kyro is not told.
		private := strings.HasPrefix(text, "!!")
		command := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(text, "!"), "!"))
		switch {
		case command == "":
			return m, m.say("Type a command after !, for example !git status (!! keeps its output from Kyro)", "info")
		case m.running:
			m.setInput([]rune(box), len([]rune(box)))
			return m, m.say("Kyro is working; your command is kept in the input box. Send it when this step finishes, or press Esc first.", "warn")
		}
		return m, m.startShellAs(command, private)
	}
	m.noWake = false
	if m.running && m.agentTurn {
		// Kyro reads it at its next step, and stops waiting for a
		// subagent or a job to answer it.
		m.a.Tell(full)
		m.keepTold(full, text)
		return m, m.emit(func(w int) string {
			return renderUserWith(text, "· Kyro reads it at its next step", w)
		})
	}
	if m.running {
		m.queued = append(m.queued, text)
		return m, m.emit(func(w int) string {
			return sDim.Render("  Queued for when this step finishes: " + truncate(text, w-40))
		})
	}
	if m.connecting {
		m.afterConnect = text
		return m, m.emit(static(sDim.Render("  Connecting to the model server; your message goes as soon as it answers.")))
	}
	if !m.a.HasModel() {
		if m.o.Reconnect != nil && len(m.o.Settings.Providers) > 0 {
			if mm, err := m.o.Reconnect(); err == nil {
				m.a.SetModel(mm)
				m.stats = m.a.Stats()
				return m, tea.Batch(m.say("Connected to "+mm.Provider+" · "+mm.Info.ID+".", "ok"), m.startTurn(text), m.weekRefresh(true))
			} else {
				m.setInput([]rune(text), len([]rune(text)))
				still := strings.Replace(strings.TrimSuffix(err.Error(), "."), " does not answer", " still does not answer", 1)
				return m, m.say(still+". Your message is kept in the input box; change the server in /settings → Servers and keys.", "error")
			}
		}
		m.setInput([]rune(text), len([]rune(text)))
		m.pick = m.connectPicker()
		return m, m.say("No model connected yet. Pick a server first; your message is kept.", "warn")
	}
	return m, m.startTurn(text)
}

// slashTyped runs a command as the box held it: the command gets the text
// itself, its pastes whole, while the line that shows it keeps each paste
// as its token, as a message's does.
func (m *model) slashTyped(box string) tea.Cmd {
	full := expandPastes(box, m.pastes)
	if full != box {
		m.slashShown = box
		defer func() { m.slashShown = "" }()
	}
	return m.slash(full)
}

// clearInput empties the input box.
func (m *model) clearInput() {
	m.ta.Reset()
	m.ta.SetHeight(1)
	m.mention.on = false
}

// completeCommand fills in a command after "/": one match completes it, several
// complete their common start, and each further Tab moves to the next match.
func (m *model) completeCommand() bool {
	// Tab fills in the command the menu has selected: the top one, or the
	// one chosen with the arrows.
	items := m.menuItems()
	if len(items) == 0 {
		return false
	}
	it := items[clampSel(m.menuSel, len(items))]
	m.ta.SetValue("/" + it.Name + " ")
	m.ta.CursorEnd()
	return true
}

// pasteText puts pasted text in the box at the cursor. A long one, or one
// holding a tab, goes in as one token and is kept aside exactly as pasted;
// the message carries the text itself when it is sent.
func (m *model) pasteText(s string) tea.Cmd {
	s = normalPaste(s)
	if len([]rune(s)) > 1 && longPaste(s) {
		s = pasteToken(m.keepPaste(s), s)
	}
	m.ta.InsertString(s)
	m.fitInput()
	return m.refreshMention()
}

// pasteBehindBox takes a paste that an open box would otherwise put in the
// message as raw text, and says whether it did: one while the box holds
// (just after it appeared, or while the message is being typed) goes on
// into the message being written while the box stays. It goes in as any
// paste does, so a long one becomes a token and a dropped picture attaches;
// a paste never answers the box.
func (m *model) pasteBehindBox(msg tea.KeyMsg) (tea.Cmd, bool) {
	if !msg.Paste || !((m.perm != nil || m.ask != nil) && m.holding()) {
		return nil, false
	}
	m.lastActive = time.Now()
	m.statusAt = time.Time{}
	return m.holdKey(msg), true
}

// keepPaste keeps text aside for a token and returns the token's number.
func (m *model) keepPaste(s string) int {
	if m.pastes == nil {
		m.pastes = map[int]string{}
	}
	n := len(m.pastes) + 1
	m.pastes[n] = s
	return n
}

// keepSecrets takes the passwords and keys out of a message about to go,
// whether typed, pasted or split between the two, and says which it kept.
func (m *model) keepSecrets(text string) (string, []tools.Kept) {
	text, kept := m.a.KeepSecrets(text)
	kept = append(kept, m.keepPasteSecrets(text)...)
	text, across := m.keepAcross(text)
	return text, append(kept, across...)
}

// keepPasteSecrets keeps passwords and keys out of the pastes a message's
// tokens stand for, as for what was typed.
func (m *model) keepPasteSecrets(text string) []tools.Kept {
	var kept []tools.Kept
	for _, n := range pasteNumbers(text, m.pastes) {
		var k []tools.Kept
		m.pastes[n], k = m.a.KeepSecrets(m.pastes[n])
		kept = append(kept, k...)
	}
	return kept
}

// keepAcross keeps the secrets that only the message as a whole shows,
// which neither what was typed nor a paste shows alone: a name typed and its
// value pasted, or a name at the end of a paste and its value typed after
// it. Where each value lies inside a paste or a stretch of typing, it is
// written there as its name and the pastes stay tokens; otherwise the kept
// text as a whole becomes one paste, behind the command that runs it, so
// its tabs survive the box when it is recalled or given back. A short one
// with no tab goes as its text. Either way the history, the model and a
// command see only the name.
func (m *model) keepAcross(text string) (string, []tools.Kept) {
	full := expandPastes(text, m.pastes)
	if full == text {
		return text, nil
	}
	whole, kept := m.a.KeepSecrets(full)
	if len(kept) == 0 {
		return text, nil
	}
	pastes := maps.Clone(m.pastes)
	var box strings.Builder
	last := 0
	for _, loc := range pasteTokenRe.FindAllStringSubmatchIndex(text, -1) {
		box.WriteString(m.a.ScrubSecrets(text[last:loc[0]]))
		box.WriteString(text[loc[0]:loc[1]])
		if n, _ := strconv.Atoi(text[loc[2]:loc[3]]); pastes[n] != "" {
			pastes[n] = m.a.ScrubSecrets(pastes[n])
		}
		last = loc[1]
	}
	box.WriteString(m.a.ScrubSecrets(text[last:]))
	if expandPastes(box.String(), pastes) != whole {
		head := commandHead(whole)
		if body := whole[len(head):]; longPaste(body) {
			return head + pasteToken(m.keepPaste(body), body), kept
		}
		return whole, kept
	}
	maps.Copy(m.pastes, pastes)
	return box.String(), kept
}

// boxTells returns the message in the box that Enter tells Kyro at its next
// step, and Tab keeps for after this turn, while Kyro works: "" when Kyro is
// not working, when the box holds a command, and when it holds only spaces,
// tabs and line ends, typed or pasted.
func (m *model) boxTells() string {
	v := strings.TrimSpace(m.ta.Value())
	if !m.running || strings.HasPrefix(v, "/") || strings.HasPrefix(v, "!") || !saysSomething(v, m.pastes) {
		return ""
	}
	return v
}

// showHistory puts the history entry histIdx in the box, the cursor at its
// end.
func (m *model) showHistory() { m.recall(m.history[m.histIdx]) }

// recall puts a message sent earlier in the box, the cursor at its end, so
// that Enter sends it again exactly. One sent in this session comes back as
// the box held it, its pastes as tokens. One from an earlier session comes
// back as text to change, unless it holds a tab, many lines or a very long
// text (recallFolds): then it comes back as one token, behind the command
// that runs it (/btw, !) so that Enter still runs that command. Mentions in
// such a token attach, as typed ones do.
func (m *model) recall(text string) {
	if box, ok := m.histBox[text]; ok {
		text = box
	} else if recallFolds(text) {
		head := commandHead(text)
		if body := text[len(head):]; body != "" {
			n := 0
			for k, p := range m.pastes {
				if m.recalled[k] && p == body {
					n = k // recalled before: the same token again
					break
				}
			}
			if n == 0 {
				n = m.keepPaste(body)
			}
			if m.recalled == nil {
				m.recalled = map[int]bool{}
			}
			m.recalled[n] = true
			text = head + pasteToken(n, body)
		}
	}
	rs := []rune(text)
	m.setInput(rs, len(rs))
	m.mention.on = false
}

// toldMsg is a message told to Kyro while it works: the text its inbox
// keeps for it, and what the box held.
type toldMsg struct{ inbox, box string }

// keepTold remembers what the box held for a message told to Kyro while it
// works, under the text Kyro's inbox keeps for it. A message that is only
// spaces and line ends is not kept by the inbox, so nothing stands for it.
func (m *model) keepTold(full, box string) {
	key := agent.ToldText(full)
	if key == "" {
		return
	}
	m.told = append(m.told, toldMsg{inbox: key, box: box})
}

// toldInBox writes the messages Kyro had not read, taken from its inbox, as
// the box held them: each paste a token again, so a message given back is
// sent again exactly, tabs and all, and the box stays quick. Kyro takes its
// inbox whole, so what it had not read is always the last messages told,
// joined; they are matched whole, never inside another message. What
// matches no such run is given back as it is. The inbox is empty after, so
// what was told is forgotten.
func (m *model) toldInBox(unread string) string {
	told := m.told
	m.told = nil
	if unread == "" {
		return unread
	}
	inbox, box := "", ""
	for i := len(told) - 1; i >= 0; i-- {
		if i == len(told)-1 {
			inbox, box = told[i].inbox, told[i].box
		} else {
			inbox, box = told[i].inbox+"\n\n"+inbox, told[i].box+"\n\n"+box
		}
		if len(inbox) > len(unread) {
			break
		}
		if inbox == unread {
			return box
		}
	}
	return unread
}

// restoreDraft puts the message that was being written back in the box,
// the cursor at its end.
func (m *model) restoreDraft() {
	rs := []rune(m.draft)
	m.draft = ""
	m.setInput(rs, len(rs))
	m.mention.on = false
}

// noteInBox has the empty input box say what just happened, dim, until the
// next key.
func (m *model) noteInBox(text string) {
	m.boxNote = true
	m.ta.Placeholder = text
}

// workRunning says what work is still going on that quitting would stop
// ("" for none), and how many things that is: the turn, a workflow and its
// agents, other agents, the jobs Kyro started and the bench.
func (m *model) workRunning() (string, int) {
	var agents []tools.BackgroundItem
	var jobs []string
	for _, it := range backgroundOf(m.a) {
		switch {
		case !it.Running:
		case it.Kind == tools.KindAgent:
			agents = append(agents, it)
		case it.Owner == "":
			first, _, _ := strings.Cut(strings.TrimSpace(it.Label), "\n")
			jobs = append(jobs, truncate(first, 40))
		}
	}
	var parts []string
	n := len(agents) + len(jobs)
	_, wf := m.a.State().Snapshot()
	switch {
	case wf != nil && wf.Phase != "" && wf.Phase != "done":
		p := "workflow in " + phaseName[wf.Phase]
		var names []string
		for _, a := range agents {
			names = append(names, fmt.Sprintf("agent %d, %s", a.ID, a.Role))
		}
		if len(names) > 0 {
			p += " (" + strings.Join(names, "; ") + ")"
		}
		parts = append(parts, p)
		n++
	case len(agents) > 0:
		for _, a := range agents {
			parts = append(parts, fmt.Sprintf("agent %d (%s)", a.ID, a.Role))
		}
	case m.running:
		parts = append(parts, m.runningNow())
		n++
	}
	if len(jobs) > 0 {
		parts = append(parts, plural1(len(jobs), "job", "jobs")+" ("+strings.Join(jobs, ", ")+")")
	}
	if s, ok := m.benchNow(); ok && s.Running() {
		parts = append(parts, "the bench ("+s.Test.Name+")")
		n++
	}
	return strings.Join(parts, ", "), n
}

// runningNow names what runs in front: the compaction, a command the
// person ran with !, or Kyro's turn.
func (m *model) runningNow() string {
	switch {
	case m.compacting:
		return "the compaction"
	case m.noting != nil:
		return "the note for the rewind"
	case m.loading != nil:
		return "the model loading"
	case !m.agentTurn && m.activeTool != nil && m.activeTool.Tool == "run_shell_command":
		first, _, _ := strings.Cut(strings.TrimSpace(m.activeTool.Summary), "\n")
		return "your command (" + truncate(first, 40) + ")"
	}
	return "this turn"
}

// shiftEnterSettable reports whether /terminal-setup has the settings that
// make Shift+Enter a new line in this terminal. Not on Windows, where it is
// one already, nor in Apple's Terminal, which cannot tell it apart, nor in a
// terminal Kyro does not know.
func shiftEnterSettable(goos string, env func(string) string) bool {
	if goos == "windows" {
		return false
	}
	prog, term := env("TERM_PROGRAM"), env("TERM")
	switch {
	case prog == "vscode", prog == "iTerm.app", env("LC_TERMINAL") == "iTerm2", prog == "WezTerm",
		prog == "ghostty", term == "xterm-ghostty", term == "xterm-kitty", env("KITTY_WINDOW_ID") != "":
		return true
	}
	return false
}

// quitGuard is how long a warning that work is running holds: the same key
// again within it quits.
const quitGuard = 3 * time.Second

// quitOrWarn quits Kyro on key (ctrl+c, ctrl+d or /exit). While work runs,
// the first press says what quitting would stop, and only the same key
// again soon after quits.
func (m *model) quitOrWarn(key string) tea.Cmd {
	what, n := m.workRunning()
	if what == "" || key == m.quitWarnKey && time.Since(m.quitWarnAt) < quitGuard {
		return tea.Quit
	}
	m.quitWarnKey, m.quitWarnAt = key, time.Now()
	them := "them"
	if n == 1 {
		them = "it"
	}
	again := "Press " + key + " again to quit."
	if key == "/exit" {
		again = "Type /exit again to quit."
	}
	return m.say("Kyro is working: "+what+". Quitting stops "+them+". "+again, "warn")
}
