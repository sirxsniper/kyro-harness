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
	path string
	err  error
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

func (m *model) cmdInstructions() tea.Cmd {
	user, project := m.instrPaths()
	items := []pickItem{{Label: "Your instructions", Detail: "every project · " + instrInfo(user), Value: user}}
	if !m.o.Untrusted {
		items = append(items, pickItem{Label: "This project's instructions", Detail: "KYRO.md · " + instrInfo(project), Value: project})
	}
	m.pick = &picker{title: "Instructions Kyro follows · Kyro asks you before it changes them", items: items, onPick: func(it pickItem) tea.Cmd {
		return m.instrActions(it.Label, it.Value.(string))
	}}
	return nil
}

func (m *model) instrActions(label, path string) tea.Cmd {
	editor := "your editor"
	if ed := editorCommand(); ed != nil {
		editor = filepath.Base(ed[0])
	}
	m.pick = &picker{title: label + " · " + drawableLine(path), items: []pickItem{
		{Label: "Add a line", Detail: "written at the end", Value: "add"},
		{Label: "Open in " + editor, Detail: "change anything; saved when you close it", Value: "edit"},
		{Label: "Show", Detail: "what Kyro reads", Value: "show"},
		{Label: "Back", Value: "back"},
	}, onPick: func(it pickItem) tea.Cmd {
		switch it.Value.(string) {
		case "add":
			m.input = &inputState{label: "Add to " + label, hint: "one instruction, as you would tell a colleague · enter adds · esc cancels", onSubmit: func(v string) tea.Cmd {
				if v == "" {
					return m.instrActions(label, path)
				}
				if err := addInstruction(path, v); err != nil {
					return m.say("Cannot add it: "+err.Error(), "error")
				}
				m.noteInstrFile(path)
				return m.say("Added to "+label+": "+truncate(v, 80)+". Kyro follows it from your next message.", "ok")
			}}
			return nil
		case "edit":
			if m.running {
				return m.say("Kyro is working; open the file when it finishes, or press Esc first.", "info")
			}
			ed := editorCommand()
			if ed == nil {
				return m.say("No editor found: set EDITOR (for example EDITOR=nano).", "warn")
			}
			if err := ensureInstrFile(path); err != nil {
				return m.say("Cannot open it: "+err.Error(), "error")
			}
			c := exec.Command(ed[0], append(ed[1:], path)...)
			return tea.ExecProcess(c, func(err error) tea.Msg { return instrEditedMsg{path: path, err: err} })
		case "show":
			b, _ := os.ReadFile(path)
			t := agent.StripNoteComments(string(b))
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
	m.noteInstrFile(msg.path)
	return m.mouseBack(m.say("Saved "+msg.path+". Kyro follows it from your next message.", "ok"))
}

// noteInstrFile updates the status bar's instruction file name once a
// project's KYRO.md exists.
func (m *model) noteInstrFile(path string) {
	if _, project := m.instrPaths(); path == project && !strings.Contains(m.o.NotesName, "KYRO.md") {
		if m.o.NotesName == "" {
			m.o.NotesName = "KYRO.md"
		} else {
			m.o.NotesName = "KYRO.md + " + m.o.NotesName
		}
	}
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
