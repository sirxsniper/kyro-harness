package tui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/config"
	memstore "github.com/sirxsniper/kyro-harness/internal/memory"
)

// /memory: what Kyro remembers between conversations, as memory keeps it
// (internal/memory): your notes for every project, this project's, and the
// machines Kyro worked on with what it did there; to search, add to,
// change, move or delete, and the two switches (memory, automatic saving).
// Memory is never in the system prompt, so a change here needs no reload:
// the model finds it when a message names it or when it searches.

// memRow is a row of /memory.
type memRow struct {
	act  string // "add", "search", "memory", "auto"; "" for a note or a machine
	note *memstore.Note
	host *memstore.Host
}

// memScopeWords name a note's scope.
var memScopeWords = map[memstore.Scope]string{memstore.User: "yours (every project)", memstore.Project: "this project's"}

// memoryHead is /memory's first line: the counts.
func (m *model) memoryHead() string {
	u, p, h := m.o.Memory.Count(m.o.MemProject)
	return fmt.Sprintf("Memory · %d yours · %d this project · %s · search, add, change or delete", u, p, plural(h, "machine"))
}

// memoryOn and memoryAutoOn are the two switches as this session has them.
func (m *model) memoryOn() bool { return m.o.Settings.MemoryOn() && !m.o.NoMemory }
func (m *model) memoryAutoOn() bool {
	return m.memoryOn() && m.o.Settings.MemoryAutoOn()
}

// memorySwitchLine says a switch's state, for /memory and /settings.
func (m *model) memorySwitchLine(auto bool) string {
	if !auto {
		switch {
		case m.o.NoMemory:
			return "off for this session (--no-memory)"
		case m.o.Settings.MemoryOn():
			return "on"
		}
		return "off"
	}
	switch {
	case !m.memoryOn():
		return "off (memory is off)"
	case m.o.Settings.MemoryAutoOn():
		return "on"
	}
	return "off"
}

// cmdMemory is /memory.
func (m *model) cmdMemory() tea.Cmd { return m.memoryPicker(0) }

// memoryPicker opens /memory on the row at sel.
func (m *model) memoryPicker(sel int) tea.Cmd {
	st := m.o.Memory
	if st == nil {
		return m.say("This session keeps no memory.", "info")
	}
	switchMemory, switchAuto := "enter switches it · off: Kyro neither finds nor saves memory", "enter switches it · machines recorded, a reminder to save"
	if m.o.NoMemory {
		switchMemory, switchAuto = "started with --no-memory: off until this session ends", "started with --no-memory: off until this session ends"
	}
	items := []pickItem{
		{Label: "+ Add a memory", Detail: "a fact Kyro should know later: yours, or this project's", Value: memRow{act: "add"}},
		{Label: "Search memory…", Detail: "notes and machines, every project's too", Value: memRow{act: "search"}},
		{Label: "Memory: " + m.memorySwitchLine(false), Detail: switchMemory, Value: memRow{act: "memory"}},
		{Label: "Automatic saving: " + m.memorySwitchLine(true), Detail: switchAuto, Value: memRow{act: "auto"}},
	}
	groups := map[int]string{}
	add := func(group string, scope memstore.Scope, notes []memstore.Note) {
		if len(notes) == 0 {
			return
		}
		groups[len(items)] = group
		for i := range notes {
			n := notes[i]
			items = append(items, pickItem{Label: memNoteLabel(n), Detail: memWhen(n.When()), Value: memRow{note: &n}})
		}
	}
	add("Yours (every project)", memstore.User, st.Notes(memstore.User, ""))
	add("This project", memstore.Project, st.Notes(memstore.Project, m.o.MemProject))
	if hosts := st.Hosts(); len(hosts) > 0 {
		groups[len(items)] = "Machines"
		for i := range hosts {
			h := hosts[i]
			items = append(items, pickItem{Label: h.Label(), Detail: memHostLine(h), Value: memRow{host: &h}})
		}
	}
	note := ""
	if !m.memoryOn() {
		note = "Memory is off: Kyro neither finds nor saves memory; the notes stay."
	}
	m.pick = &picker{title: m.memoryHead(), items: items, groups: groups, labelMax: 72, sel: min(max(sel, 0), len(items)-1), note: note,
		onPick: func(it pickItem) tea.Cmd {
			r := it.Value.(memRow)
			switch {
			case r.act == "add":
				return m.memoryAdd("")
			case r.act == "search":
				return m.memorySearchAsk()
			case r.act == "memory" || r.act == "auto":
				return tea.Sequence(m.memorySwitch(r.act == "auto"), m.memoryPicker(indexOf(items, it)))
			case r.note != nil:
				return m.memoryActions(*r.note)
			case r.host != nil:
				return m.machineActions(*r.host)
			}
			return nil
		}}
	return nil
}

// memNoteLabel is a note's row: its kind and subject, then its text.
func memNoteLabel(n memstore.Note) string {
	head := n.Kind
	if n.Subject != "" {
		head += " · " + n.Subject
	}
	return truncate(drawableLine(head+": "+firstLineOf(n.Text)), 72)
}

// memWhen is when a note or a visit was, as /memory shows it.
func memWhen(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	if t.Year() != time.Now().Year() {
		return t.Format("2 Jan 2006 15:04")
	}
	return t.Format("2 Jan 15:04")
}

// memHostLine is a machine's detail: when it was used last, and where from.
func memHostLine(h memstore.Host) string {
	line := "last used " + memWhen(h.Last)
	if n := len(h.Activity); n > 0 {
		if p := h.Activity[n-1].Project; p != "" {
			line += " in " + filepath.Base(p)
		}
	} else if len(h.Projects) > 0 {
		line += " in " + filepath.Base(h.Projects[len(h.Projects)-1])
	}
	return line
}

// memorySwitch turns memory (auto false) or automatic saving on or off,
// saved to the user's settings; this session follows at once.
func (m *model) memorySwitch(auto bool) tea.Cmd {
	s := m.o.Settings
	if m.o.NoMemory {
		// Off for this session whatever the setting: switching the setting
		// here would change only the sessions after it, unseen.
		cmd, what := "kyro memory on|off", "Memory"
		if auto {
			cmd, what = "kyro memory auto on|off", "Automatic saving"
		}
		on := map[bool]bool{false: s.MemoryOn(), true: s.MemoryAutoOn()}[auto]
		return m.say("This session was started with --no-memory, so memory stays off until it ends; nothing changed. "+what+" is "+onOff(on)+" for your other sessions ("+cmd+" in a terminal changes that).", "info")
	}
	var line string
	if auto {
		on := !s.MemoryAutoOn()
		s.MemoryAuto = map[bool]string{true: "", false: "off"}[on]
		line = "Automatic saving is " + onOff(on) + ": " + map[bool]string{true: "Kyro records the machines it works on and reminds the model to save what a later conversation needs.", false: "memory is saved only when you ask; it is found as before."}[on]
	} else {
		on := !s.MemoryOn()
		s.Memory = map[bool]string{true: "", false: "off"}[on]
		line = "Memory is " + onOff(on) + ": " + map[bool]string{true: "Kyro finds and saves memory.", false: "Kyro neither finds nor saves memory; the notes stay."}[on]
	}
	if err := s.Save(); err != nil {
		return m.say("Could not save: "+err.Error(), "error")
	}
	return m.say(line+" The start of the prompt does not change.", "ok")
}

// memoryAdd asks for a new note's text, then whose it is.
func (m *model) memoryAdd(hosts string) tea.Cmd {
	m.input = &inputState{label: "New memory", hint: "one fact in one or two sentences · enter saves · esc cancels", onSubmit: func(v string) tea.Cmd {
		v = strings.TrimSpace(v)
		if v == "" {
			return m.cmdMemory()
		}
		if hosts != "" { // a note about a machine is yours: every project may work on it
			return m.memorySave(memstore.Note{Text: v, Kind: "host", Hosts: strings.Split(hosts, ", "), Scope: memstore.User})
		}
		m.pick = &picker{title: "Whose is it?", items: []pickItem{
			{Label: "Yours", Detail: "every project: about you, your machines, accounts and setup", Value: memstore.User},
			{Label: "This project's", Detail: "only conversations in this project", Value: memstore.Project},
		}, onPick: func(it pickItem) tea.Cmd {
			sc := it.Value.(memstore.Scope)
			k := "project"
			if sc == memstore.User {
				k = "user"
			}
			return m.memorySave(memstore.Note{Text: v, Kind: k, Scope: sc})
		}}
		return nil
	}}
	return nil
}

// memorySave keeps a note the user wrote.
func (m *model) memorySave(n memstore.Note) tea.Cmd {
	n.Source = "user"
	if n.Scope == memstore.Project {
		n.Project = m.o.MemProject
		m.o.Memory.SetFolder(m.o.MemProject, config.ProjectFolder(m.o.Root))
	}
	saved, err := m.o.Memory.Add(n)
	if err != nil {
		return m.say("Cannot save it: "+memErr(err), "error")
	}
	return m.memoryChanged("Memory saved (" + memScopeWords[saved.Scope] + "): " + truncate(saved.Text, 80))
}

// memErr says a store's error plainly.
func memErr(err error) string {
	switch {
	case errors.Is(err, memstore.ErrSecret):
		return "it looks like it holds a password, key or token, and memory never keeps those. Save how to get in instead (for example: key login as root)."
	case errors.Is(err, memstore.ErrTooLong):
		return "a memory note holds one fact in at most 600 characters: split it into notes of their own."
	case errors.Is(err, memstore.ErrFull):
		return "memory holds 1,000 notes there, the most it keeps: delete or merge some first."
	}
	return err.Error()
}

// memoryActions asks what to do with one note.
func (m *model) memoryActions(n memstore.Note) tea.Cmd {
	other := n.Scope == memstore.Project && n.Project != "" && n.Project != m.o.MemProject
	items := []pickItem{}
	if !other {
		items = append(items, pickItem{Label: "Change it", Detail: "edit the text", Value: "edit"})
		if n.Previous != "" {
			items = append(items, pickItem{Label: "Undo the last change", Detail: "back to: " + firstLineOf(n.Previous), Value: "undo"})
		}
		if n.Scope == memstore.User {
			items = append(items, pickItem{Label: "Move to this project", Detail: "only conversations here find it", Value: "toproject"})
		} else {
			items = append(items, pickItem{Label: "Move to yours", Detail: "every project finds it", Value: "touser"})
		}
		items = append(items, pickItem{Label: "Move to KYRO.md", Detail: "for a rule of how to work: read in every conversation (asks first)", Value: "kyromd"},
			pickItem{Label: "Delete it", Detail: "Kyro forgets it", Value: "delete"})
	}
	items = append(items, pickItem{Label: "Back", Detail: "to the list", Value: "back"})
	title := "Memory · " + truncate(drawableLine(n.Text), max(m.width-20, 30))
	if other {
		title += " · another project's: change it from that project"
	}
	m.pick = &picker{title: title, items: items, onPick: func(it pickItem) tea.Cmd {
		st, slug := m.o.Memory, m.o.MemProject
		switch it.Value.(string) {
		case "edit":
			return m.memoryEdit(n)
		case "undo":
			up, err := st.Undo(n.Scope, slug, n.ID)
			if err != nil {
				return m.say("Cannot undo it: "+memErr(err), "error")
			}
			return m.memoryChanged("Memory back to: " + truncate(up.Text, 80))
		case "touser", "toproject":
			to := memstore.User
			if it.Value == "toproject" {
				to = memstore.Project
				st.SetFolder(slug, config.ProjectFolder(m.o.Root))
			}
			up, _, err := st.Update(n.Scope, slug, n.ID, memstore.Patch{Scope: &to})
			if err != nil {
				return m.say("Cannot move it: "+memErr(err), "error")
			}
			return m.memoryChanged("Memory moved to " + memScopeWords[up.Scope] + ": " + truncate(up.Text, 80))
		case "kyromd":
			return m.memoryToKyroMD(n)
		case "delete":
			m.pick = &picker{title: "Delete this memory? " + truncate(drawableLine(n.Text), max(m.width-30, 30)), items: []pickItem{
				{Label: "Delete it", Value: true}, {Label: "Keep it", Value: false},
			}, onPick: func(it pickItem) tea.Cmd {
				if !it.Value.(bool) {
					return m.cmdMemory()
				}
				if _, err := st.Forget(n.Scope, slug, n.ID); err != nil {
					return m.say("Cannot delete it: "+memErr(err), "error")
				}
				return m.memoryChanged("Memory deleted: " + truncate(n.Text, 80))
			}}
			return nil
		}
		return m.cmdMemory()
	}}
	return nil
}

// memoryEdit asks for a note's new text.
func (m *model) memoryEdit(n memstore.Note) tea.Cmd {
	m.input = &inputState{label: "Change this memory", hint: "one or two sentences · enter saves · esc cancels", text: drawableLine(n.Text), onSubmit: func(v string) tea.Cmd {
		v = strings.TrimSpace(v)
		if v == "" || v == n.Text {
			return m.cmdMemory()
		}
		if _, _, err := m.o.Memory.Update(n.Scope, m.o.MemProject, n.ID, memstore.Patch{Text: &v}); err != nil {
			return m.say("Cannot save it: "+memErr(err), "error")
		}
		return m.memoryChanged("Memory changed: " + truncate(v, 80))
	}}
	return nil
}

// kyroMDFor is the instructions file a note moves to: your KYRO.md for
// yours, the project's for this project's.
func (m *model) kyroMDFor(n memstore.Note) (path, words string) {
	if n.Scope == memstore.User || m.o.Root == "" {
		return config.Path("KYRO.md"), "your KYRO.md (every project)"
	}
	return filepath.Join(m.o.Root, "KYRO.md"), "this project's KYRO.md"
}

// memoryToKyroMD moves a note that says how to work into the instructions
// Kyro reads in every conversation (memory is read only when a message
// names it), after asking with the whole note shown and who saved it: a
// note the model saved may come from what it read. A project's note goes to
// the instructions file the project uses: its KYRO.md, or, in a project
// whose instructions are its CLAUDE.md, CLAUDE.md itself or a new KYRO.md
// that starts with CLAUDE.md's text (a KYRO.md alone would take CLAUDE.md's
// place). In a folder that is not trusted no project file is read, so the
// note stays.
func (m *model) memoryToKyroMD(n memstore.Note) tea.Cmd {
	path, words := m.kyroMDFor(n)
	line := strings.Join(strings.Fields(n.Text), " ")
	project := n.Scope != memstore.User && m.o.Root != ""
	if project && m.o.Untrusted {
		return tea.Sequence(m.say("This folder is not trusted, so Kyro reads none of its instruction files: the note stays in memory. Trust the folder first to move it to the project's KYRO.md.", "warn"), m.cmdMemory())
	}
	who := map[string]string{"user": "You saved it", "model": "The model saved it, maybe from something it read"}[n.Source]
	if who == "" {
		who = "Saved before Kyro kept who saved it"
	}
	moved := func(to, words, more string) tea.Cmd {
		if _, err := m.o.Memory.Forget(n.Scope, m.o.MemProject, n.ID); err != nil {
			return m.say("Added to "+tildify(to)+", but the note stays: "+memErr(err), "warn")
		}
		m.o.NotesName = m.notesInUse()
		return m.memoryChanged("Moved to " + words + ": " + truncate(line, 80) + " New conversations read it; this one is told now." + more)
	}
	items := []pickItem{{Label: "Move it", Detail: "added as this line of " + tildify(path) + "; the memory note goes", Value: "kyro"}}
	claude := filepath.Join(m.o.Root, "CLAUDE.md")
	if project && m.claudeInUse() {
		words = "this project's instructions"
		items = []pickItem{
			{Label: "Add it to CLAUDE.md", Detail: "the instructions Kyro reads for this project now (Claude Code reads them too); the memory note goes", Value: "claude"},
			{Label: "Move it to a new KYRO.md", Detail: "a KYRO.md takes CLAUDE.md's place for Kyro: CLAUDE.md's text is copied into it first, so it all still holds; CLAUDE.md stays as it is", Value: "fromclaude"},
		}
	}
	items = append(items, pickItem{Label: "Keep it in memory", Value: "keep"})
	m.pick = &picker{title: "Move this to " + words + "? " + who + "; it is shown in full above. Instructions are read in every conversation.", items: items,
		onPick: func(it pickItem) tea.Cmd {
			switch it.Value.(string) {
			case "kyro":
				if err := appendInstruction(path, line); err != nil {
					return m.say("Cannot write "+tildify(path)+": "+err.Error(), "error")
				}
				_, w := m.kyroMDFor(n)
				return moved(path, w, "")
			case "claude":
				if err := appendInstruction(claude, line); err != nil {
					return m.say("Cannot write "+tildify(claude)+": "+err.Error(), "error")
				}
				return moved(claude, "this project's CLAUDE.md", "")
			case "fromclaude":
				if err := kyroMDFromClaude(path, claude, line); err != nil {
					return m.say("Cannot write "+tildify(path)+": "+err.Error(), "error")
				}
				return moved(path, "this project's new KYRO.md", " It starts with CLAUDE.md's text, which Kyro now reads from there; CLAUDE.md is left as it is.")
			}
			return m.cmdMemory()
		}}
	return m.emit(func(w int) string {
		return leftBar(sAccent.Bold(true).Render("MEMORY NOTE TO MOVE")+"\n"+wrap(drawable(line), max(w-4, 30)), cAccent)
	})
}

// appendInstruction adds a line to an instructions file, made if needed,
// with the file's own line ending.
func appendInstruction(path, text string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, _ := os.ReadFile(path)
	nl := lineEnd(b)
	line := "- " + strings.Join(strings.Fields(text), " ") + nl
	if len(b) > 0 && b[len(b)-1] != '\n' {
		line = nl + line
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(line); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// lineEnd is a file's line ending: CRLF when it has one, else LF.
func lineEnd(b []byte) string {
	if strings.Contains(string(b), "\r\n") {
		return "\r\n"
	}
	return "\n"
}

// kyroMDFromClaude makes the project's KYRO.md start with what its
// CLAUDE.md says (after anything KYRO.md held, its hint), then adds the
// line: Kyro reads KYRO.md in CLAUDE.md's place from then on.
func kyroMDFromClaude(kyro, claude, text string) error {
	c, err := os.ReadFile(claude)
	if err != nil {
		return err
	}
	k, _ := os.ReadFile(kyro)
	nl := lineEnd(append(append([]byte{}, k...), c...))
	out := string(k)
	if out != "" && !strings.HasSuffix(out, "\n") {
		out += nl
	}
	if out != "" {
		out += nl
	}
	out += string(c)
	if !strings.HasSuffix(out, "\n") {
		out += nl
	}
	if err := os.WriteFile(kyro, []byte(out), 0o644); err != nil {
		return err
	}
	return appendInstruction(kyro, text)
}

// machineActions asks what to do with a machine Kyro worked on.
func (m *model) machineActions(h memstore.Host) tea.Cmd {
	m.pick = &picker{title: "Machine · " + drawableLine(h.Label()) + " · " + memHostLine(h), items: []pickItem{
		{Label: "Show what was done", Detail: plural(len(h.Activity), "visit") + " recorded", Value: "show"},
		{Label: "Add a note about it", Detail: "what runs there, where its files are, how to deploy", Value: "note"},
		{Label: "Use it with /host", Detail: "the tools work there over ssh", Value: "host"},
		{Label: "Forget this machine", Detail: "its record and visits go; notes about it stay", Value: "forget"},
		{Label: "Back", Detail: "to the list", Value: "back"},
	}, onPick: func(it pickItem) tea.Cmd {
		switch it.Value.(string) {
		case "show":
			return tea.Sequence(m.machineShow(h), m.machineActions(h))
		case "note":
			names := []string{h.Address}
			if h.CT != "" {
				names = append(names, "CT "+h.CT)
			}
			for _, a := range h.Aliases {
				if !strings.HasPrefix(strings.ToUpper(a), "CT ") && !strings.HasPrefix(strings.ToUpper(a), "LXC ") {
					names = append(names, a)
				}
			}
			return m.memoryAdd(strings.Join(names, ", "))
		case "host":
			return m.cmdHost(hostTarget(h))
		case "forget":
			m.pick = &picker{title: "Forget " + drawableLine(h.Label()) + "?", items: []pickItem{
				{Label: "Forget it", Value: true}, {Label: "Keep it", Value: false},
			}, onPick: func(it pickItem) tea.Cmd {
				if !it.Value.(bool) {
					return m.cmdMemory()
				}
				if err := m.o.Memory.ForgetHost(h.Key); err != nil {
					return m.say("Cannot forget it: "+err.Error(), "error")
				}
				return m.memoryChanged("Kyro forgot the machine " + h.Label() + ".")
			}}
			return nil
		}
		return m.cmdMemory()
	}}
	return nil
}

// machineShow prints what Kyro did on a machine, newest first.
func (m *model) machineShow(h memstore.Host) tea.Cmd {
	return m.emit(func(w int) string {
		w = max(w-10, 30)
		var b strings.Builder
		b.WriteString(sAccent.Render(drawableLine(h.Label())) + sDim.Render(" · first "+memWhen(h.First)+", last "+memWhen(h.Last)) + "\n")
		if len(h.Projects) > 0 {
			var ps []string
			for _, p := range h.Projects {
				ps = append(ps, filepath.Base(p))
			}
			b.WriteString(sDim.Render("used in "+strings.Join(ps, ", ")) + "\n")
		}
		if len(h.Activity) == 0 {
			b.WriteString(sDim.Render("No visits recorded.") + "\n")
		}
		for i := len(h.Activity) - 1; i >= 0; i-- {
			a := h.Activity[i]
			head := memWhen(a.At)
			if a.Project != "" {
				head += " " + filepath.Base(a.Project)
			}
			if !a.OK {
				head += " · not every command ended well"
			}
			b.WriteString(sDim.Render(head) + "\n")
			for _, c := range a.Commands {
				b.WriteString("  " + truncate(drawableLine(c), w-2) + "\n")
			}
		}
		return boxLook{border: cLine, width: max(w+6, 40), padX: 2, padY: 1}.draw(strings.TrimRight(b.String(), "\n"))
	})
}

// memorySearchAsk asks for the words to search memory for.
func (m *model) memorySearchAsk() tea.Cmd {
	m.input = &inputState{label: "Search memory", hint: "words, a host, an IP or a container (CT 132) · enter searches · esc cancels", onSubmit: func(v string) tea.Cmd {
		if v = strings.TrimSpace(v); v == "" {
			return m.cmdMemory()
		}
		return m.memorySearch(v)
	}}
	return nil
}

// memorySearch lists what memory finds for q: yours, every project's
// notes and the machines.
func (m *model) memorySearch(q string) tea.Cmd {
	hits := m.o.Memory.Search(memstore.Query{Text: q, Project: m.o.MemProject, Scope: memstore.All, Limit: 30})
	if len(hits) == 0 {
		return tea.Sequence(m.say("Nothing in memory for “"+q+"”.", "info"), m.cmdMemory())
	}
	var items []pickItem
	for _, h := range hits {
		switch {
		case h.Note != nil:
			n := *h.Note
			where := "this project"
			switch {
			case n.Scope == memstore.User:
				where = "yours"
			case n.Project != "" && n.Project != m.o.MemProject:
				where = "project " + firstNonEmpty(filepath.Base(m.o.Memory.Folder(n.Project)), n.Project)
			}
			items = append(items, pickItem{Label: memNoteLabel(n), Detail: where + " · " + memWhen(n.When()), Value: memRow{note: &n}})
		case h.Host != nil:
			hh := *h.Host
			items = append(items, pickItem{Label: "machine " + hh.Label(), Detail: memHostLine(hh), Value: memRow{host: &hh}})
		}
	}
	m.pick = &picker{title: fmt.Sprintf("Memory · %s for “%s”", plural(len(items), "match"), truncate(drawableLine(q), 40)), items: items, labelMax: 72,
		onPick: func(it pickItem) tea.Cmd {
			r := it.Value.(memRow)
			if r.note != nil {
				return m.memoryActions(*r.note)
			}
			return m.machineActions(*r.host)
		}}
	return nil
}

// memoryChanged says what changed and updates the counts. Memory is in no
// prompt, so nothing is loaded again: the model finds the change when a
// message names it or when it searches.
func (m *model) memoryChanged(text string) tea.Cmd {
	m.o.MemoryCount = m.memoryCount()
	m.stats = m.a.Stats()
	return m.say(text, "ok")
}

// memoryCount is yours and this project's notes, for the sidebar.
func (m *model) memoryCount() int {
	if m.o.Memory == nil {
		return m.o.MemoryCount
	}
	u, p, _ := m.o.Memory.Count(m.o.MemProject)
	return u + p
}

// memoryCountsLine is /settings' notes row.
func (m *model) memoryCountsLine() string {
	if m.o.Memory == nil {
		return "none here"
	}
	u, p, h := m.o.Memory.Count(m.o.MemProject)
	return fmt.Sprintf("%d yours · %d this project · %s", u, p, plural(h, "machine"))
}
