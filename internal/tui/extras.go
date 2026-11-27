package tui

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sirxsniper/kyro-harness/internal/session"
)

// ---- Ctrl+G: write the message in your own editor ---------------------------

type editorDoneMsg struct {
	path string
	err  error
}

// editorCommand is the user's editor: $VISUAL, then $EDITOR, then one that
// is there (Notepad on Windows).
func editorCommand() []string {
	for _, v := range []string{os.Getenv("VISUAL"), os.Getenv("EDITOR")} {
		if f := strings.Fields(v); len(f) > 0 {
			return f
		}
	}
	if runtime.GOOS == "windows" {
		return []string{"notepad"}
	}
	for _, e := range []string{"nano", "vim", "vi"} {
		if _, err := exec.LookPath(e); err == nil {
			return []string{e}
		}
	}
	return nil
}

// openEditor opens the message being written in the user's editor; what is
// saved there comes back to the input box when the editor closes.
func (m *model) openEditor() tea.Cmd {
	if m.running {
		// The editor holds the screen; Kyro's events would pile up unread.
		return m.say("Kyro is working; open the editor when it finishes, or press Esc first.", "info")
	}
	ed := editorCommand()
	if ed == nil {
		return m.say("No editor found: set EDITOR (for example EDITOR=nano).", "warn")
	}
	f, err := os.CreateTemp("", "kyro-message-*.md")
	if err != nil {
		return m.say("Cannot open an editor: "+err.Error(), "error")
	}
	f.WriteString(m.ta.Value())
	f.Close()
	c := exec.Command(ed[0], append(ed[1:], f.Name())...)
	return tea.ExecProcess(c, func(err error) tea.Msg { return editorDoneMsg{path: f.Name(), err: err} })
}

func (m *model) editorDone(msg editorDoneMsg) tea.Cmd {
	defer os.Remove(msg.path)
	if msg.err != nil {
		return m.say("The editor ended with an error: "+msg.err.Error(), "warn")
	}
	b, err := os.ReadFile(msg.path)
	if err != nil {
		return m.say("Cannot read what the editor saved: "+err.Error(), "error")
	}
	text := strings.TrimRight(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") // Notepad writes \r\n
	m.setInput([]rune(text), len([]rune(text)))
	return nil
}

// ---- /copy: the last reply to the clipboard ---------------------------------

// lastReply is the text of the model's last reply.
func (m *model) lastReply() string {
	msgs := m.a.Messages()
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role != "assistant" {
			continue
		}
		if t := strings.TrimSpace(session.StripNotes(session.FlatText(msgs[i].Content))); t != "" {
			return t
		}
	}
	return ""
}

// copyText puts text on the clipboard: through the terminal (OSC 52, which
// works over SSH too), and with the system's own tool where there is one.
func copyText(text string) (how string) {
	os.Stdout.WriteString("\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte(text)) + "\x07")
	how = "the terminal"
	if os.Getenv("SSH_CONNECTION") != "" {
		return how // the system's tool would copy on the remote machine
	}
	var tools [][]string
	switch runtime.GOOS {
	case "darwin":
		tools = [][]string{{"pbcopy"}}
	case "windows":
		tools = [][]string{{"clip.exe"}}
	default:
		tools = [][]string{{"wl-copy"}, {"xclip", "-selection", "clipboard"}, {"xsel", "--clipboard", "--input"}}
	}
	for _, t := range tools {
		if _, err := exec.LookPath(t[0]); err != nil {
			continue
		}
		c := exec.Command(t[0], t[1:]...)
		c.Stdin = strings.NewReader(text)
		if c.Run() == nil {
			return t[0]
		}
	}
	return how
}

func (m *model) cmdCopy() tea.Cmd {
	r := m.lastReply()
	if r == "" {
		return m.say("No reply to copy yet.", "info")
	}
	copyText(r)
	lines := strings.Count(r, "\n") + 1
	return m.say(fmt.Sprintf("Copied the last reply (%d line%s) to the clipboard.", lines, map[bool]string{true: "", false: "s"}[lines == 1]), "ok")
}

// ---- @file#20-45: some lines of a file ---------------------------------------

var reLines = regexp.MustCompile(`^L?(\d+)(?:-L?(\d+))?$`)

// splitRange takes "a.go#20-45" apart: the path and the lines (0, 0: all).
func splitRange(p string) (string, int, int) {
	i := strings.LastIndex(p, "#")
	if i <= 0 {
		return p, 0, 0
	}
	m := reLines.FindStringSubmatch(p[i+1:])
	if m == nil {
		return p, 0, 0
	}
	from, _ := strconv.Atoi(m[1])
	to := from
	if m[2] != "" {
		to, _ = strconv.Atoi(m[2])
	}
	if from < 1 || to < from {
		return p, 0, 0
	}
	return p[:i], from, to
}

// pickLines keeps lines from..to of body (1-based, to past the end is the end).
func pickLines(body string, from, to int) (string, int) {
	lines := strings.Split(strings.TrimRight(body, "\n"), "\n")
	n := len(lines)
	if from > n {
		return "", n
	}
	if to > n {
		to = n
	}
	return strings.Join(lines[from-1:to], "\n") + "\n", n
}

// ---- /btw: a side question --------------------------------------------------

type asideDoneMsg struct {
	question, answer string
	err              error
}

// cmdAside asks a side question about the conversation; its answer shows
// apart and joins neither the conversation nor the model's context. It can
// be asked while Kyro works.
func (m *model) cmdAside(q string) tea.Cmd {
	q = strings.TrimSpace(q)
	if q == "" {
		return m.say("Ask it after /btw: /btw what was the file with the retry loop?", "info")
	}
	a := m.a
	return tea.Sequence(m.emit(func(w int) string { return renderUserWith(q, "· a side question, not kept", w) }), func() tea.Msg {
		ans, err := a.Aside(context.Background(), q)
		return asideDoneMsg{question: q, answer: ans, err: err}
	})
}

func (m *model) asideDone(msg asideDoneMsg) tea.Cmd {
	if msg.err != nil {
		return m.say("No answer to the side question: "+msg.err.Error(), "warn")
	}
	ans := msg.answer
	if strings.TrimSpace(ans) == "" {
		return m.say("No answer came back to the side question; ask it again, or in the conversation.", "warn")
	}
	return m.emit(func(w int) string {
		return renderAside(ans, w)
	})
}

// renderAside draws a side answer: set apart, so it is not taken for the
// conversation.
func renderAside(text string, w int) string {
	body := renderDoc(text, max(w-6, 20))
	var b strings.Builder
	b.WriteString(sDim.Render("  ┌ side answer · not in the conversation") + "\n")
	for _, l := range strings.Split(strings.TrimRight(body, "\n"), "\n") {
		b.WriteString(sDim.Render("  │ ") + l + "\n")
	}
	b.WriteString(sDim.Render("  └"))
	return b.String()
}

// ---- /search: find words in this conversation --------------------------------

// cmdSearch lists the messages of this conversation that hold every word;
// the one picked is shown again, whole.
func (m *model) cmdSearch(q string) tea.Cmd {
	words := strings.Fields(strings.ToLower(q))
	if len(words) == 0 {
		return m.say("Give the words: /search retry loop", "info")
	}
	turns := exportTurns(m.a.Messages())
	var items []pickItem
	for i := len(turns) - 1; i >= 0; i-- {
		t := turns[i]
		low := strings.ToLower(t.text)
		ok := t.text != ""
		for _, w := range words {
			ok = ok && strings.Contains(low, w)
		}
		if !ok {
			continue
		}
		who := "Kyro"
		if t.role == "user" {
			who = "You"
		}
		snippet := t.text
		// Where the first word is, counted in runes of the text itself:
		// lower-casing can change byte lengths.
		rs := []rune(t.text)
		lowRs := []rune(strings.ToLower(t.text))
		if at := runeIndex(lowRs, []rune(words[0])); at > 40 && len(lowRs) == len(rs) {
			snippet = "…" + string(rs[at-30:])
		}
		items = append(items, pickItem{Label: who + ": " + truncate(strings.Join(strings.Fields(snippet), " "), 80), Value: i})
	}
	if len(items) == 0 {
		return m.say("No message in this conversation has all of: "+strings.Join(words, " ")+". (/resume searches earlier sessions.)", "info")
	}
	m.pick = &picker{title: fmt.Sprintf("“%s” · %d found, newest first · enter shows it again", strings.Join(words, " "), len(items)), items: items, labelMax: 90, onPick: func(it pickItem) tea.Cmd {
		t := turns[it.Value.(int)]
		if t.role == "user" {
			return m.emit(func(w int) string { return renderUser(t.text, w) })
		}
		return m.emit(func(w int) string { return renderDoc(t.text, w-2) })
	}}
	return nil
}

// runeIndex finds sub in s, both as runes; -1 when it is not there.
func runeIndex(s, sub []rune) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		match := true
		for j := range sub {
			if s[i+j] != sub[j] {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}
