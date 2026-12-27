package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
)

// /instructions: your instructions for every project (~/.kyro/KYRO.md) and
// this project's (KYRO.md), to add a line to, edit in your own editor, or
// read as Kyro reads them. Kyro picks a change up at your next message.

type instrEditedMsg struct {
	path   string
	err    error
	claude bool // CLAUDE.md was in use before
}

func (m *model) instrPaths() (user, project string) {
	return config.Path("KYRO.md"), filepath.Join(m.o.Root, "KYRO.md")
}

// instrInfo says how much an instruction file holds.
func instrInfo(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return "none yet: adding to it makes it"
	}
	t := agent.StripNoteComments(string(b))
	if t == "" {
		return "empty"
	}
	return plural(strings.Count(t, "\n")+1, "line")
}

// claudeInUse reports whether the project's instructions come from its
// CLAUDE.md, which a KYRO.md with anything in it takes the place of.
func (m *model) claudeInUse() bool { return m.notesInUse() == "CLAUDE.md" }

// notesInUse names the project's instruction files Kyro reads now.
func (m *model) notesInUse() string {
	if m.o.Untrusted {
		return ""
	}
	name, _, _ := agent.ProjectNotes(m.o.Root, "")
	return name
}

func (m *model) cmdInstructions() tea.Cmd {
	user, project := m.instrPaths()
	items := []pickItem{{Label: "Your instructions", Detail: "every project · " + instrInfo(user), Value: user}}
	if !m.o.Untrusted {
		detail := "KYRO.md · " + instrInfo(project)
		if m.claudeInUse() {
			detail = "CLAUDE.md is in use · a line added here goes to a KYRO.md, which takes its place"
		}
		items = append(items, pickItem{Label: "This project's instructions", Detail: detail, Value: project})
	}
	m.pick = &picker{title: "Instructions Kyro follows · Kyro asks you before it changes them", items: items, onPick: func(it pickItem) tea.Cmd {
		return m.instrActions(it.Label, it.Value.(string))
	}}
	return nil
}

func (m *model) instrActions(label, path string) tea.Cmd {
	editor, saved := "your editor", "change anything; saved when you close it"
	if m.desk != nil {
		// Kyro Desktop opens it beside its window, in the editor it uses.
		saved = "change anything; Kyro reads it from your next message"
	} else if ed := editorCommand(); ed != nil {
		editor = filepath.Base(ed[0])
	}
	m.pick = &picker{title: label + " · " + drawableLine(path), items: []pickItem{
		{Label: "Add a line", Detail: "written at the end", Value: "add"},
		{Label: "Open in " + editor, Detail: saved, Value: "edit"},
		{Label: "Show", Detail: "what Kyro reads", Value: "show"},
		{Label: "Back", Value: "back"},
	}, onPick: func(it pickItem) tea.Cmd {
		switch it.Value.(string) {
		case "add":
			m.input = &inputState{label: "Add to " + label, hint: "one instruction, as you would tell a colleague · enter adds · esc cancels", onSubmit: func(v string) tea.Cmd {
				if v == "" {
					return m.instrActions(label, path)
				}
				claude := m.claudeInUse()
				if err := addInstruction(path, v); err != nil {
					return m.say("Cannot add it: "+err.Error(), "error")
				}
				m.o.NotesName = m.notesInUse()
				return m.say("Added to "+label+": "+truncate(v, 80)+". Kyro follows it from your next message."+m.claudeLeft(claude), "ok")
			}}
			return nil
		case "edit":
			if m.desk != nil && m.desk.edit != nil {
				// The window's editor opens beside it: the session goes on
				// meanwhile, and the next message reads what was saved.
				if err := ensureInstrFile(path); err != nil {
					return m.say("Cannot open it: "+err.Error(), "error")
				}
				m.desk.edit(path, 0)
				return m.say("Opened "+label+" in your editor ("+drawableLine(path)+"). Kyro follows what you save from your next message.", "ok")
			}
			if m.running {
				return m.say("Kyro is working; open the file when it finishes, or press Esc first.", "info")
			}
			ed := editorCommand()
			if ed == nil {
				return m.say("No editor found: set EDITOR (for example EDITOR=nano).", "warn")
			}
			claude := m.claudeInUse()
			if err := ensureInstrFile(path); err != nil {
				return m.say("Cannot open it: "+err.Error(), "error")
			}
			c := exec.Command(ed[0], append(ed[1:], path)...)
			return tea.ExecProcess(c, func(err error) tea.Msg { return instrEditedMsg{path: path, err: err, claude: claude} })
		case "show":
			b, _ := os.ReadFile(path)
			t := agent.StripNoteComments(string(b))
			if _, project := m.instrPaths(); path == project && m.claudeInUse() {
				_, t, _ = agent.ProjectNotes(m.o.Root, "")
			}
			if t == "" {
				return m.say(label+" hold nothing yet: add a line, or open the file.", "info")
			}
			return m.emit(func(w int) string { return renderDoc(t, w-2) })
		}
		return m.cmdInstructions()
	}}
	return nil
}

func (m *model) instrEdited(msg instrEditedMsg) tea.Cmd {
	if msg.err != nil {
		return m.mouseBack(m.say("The editor ended with an error: "+msg.err.Error(), "warn"))
	}
	m.o.NotesName = m.notesInUse()
	return m.mouseBack(m.say("Saved "+msg.path+". Kyro follows it from your next message."+m.claudeLeft(msg.claude), "ok"))
}

// claudeLeft says that a KYRO.md has just taken CLAUDE.md's place, when
// CLAUDE.md was in use before.
func (m *model) claudeLeft(before bool) string {
	if !before || m.claudeInUse() {
		return ""
	}
	return " CLAUDE.md is no longer read, now that there is a KYRO.md: copy over what should still hold."
}

// ensureInstrFile makes an instruction file with its hint when missing.
func ensureInstrFile(path string) error {
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	user := config.Path("KYRO.md")
	if path == user {
		config.EnsureFiles()
		return nil
	}
	return os.WriteFile(path, []byte(config.ProjectNotesHint), 0o644)
}

// addInstruction writes one instruction at the end of the file.
func addInstruction(path, text string) error {
	if err := ensureInstrFile(path); err != nil {
		return err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	line := strings.TrimSpace(text)
	if !strings.HasPrefix(line, "-") && !strings.HasPrefix(line, "#") {
		line = "- " + line
	}
	s := string(b)
	if s != "" && !strings.HasSuffix(s, "\n") {
		s += "\n"
	}
	st, _ := os.Stat(path)
	mode := os.FileMode(0o644)
	if st != nil {
		mode = st.Mode().Perm()
	}
	return os.WriteFile(path, []byte(s+line+"\n"), mode)
}
