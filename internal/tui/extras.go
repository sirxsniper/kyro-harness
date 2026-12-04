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
	"time"
	"unicode"

	"github.com/atotto/clipboard"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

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
	return m.mouseBack(m.editorRead(msg))
}

func (m *model) editorRead(msg editorDoneMsg) tea.Cmd {
	defer os.Remove(msg.path)
	if msg.err != nil {
		return m.say("The editor ended with an error: "+msg.err.Error(), "warn")
	}
	b, err := os.ReadFile(msg.path)
	if err != nil {
		return m.say("Cannot read what the editor saved: "+err.Error(), "error")
	}
	text := strings.TrimRight(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") // Notepad writes \r\n
	before := m.boxState()
	m.setInput([]rune(text), len([]rune(text)))
	m.boxReplaced(before)
	return nil
}

// mouseBack turns the mouse on again after an editor had the terminal:
// handing it back turns the mouse off, and the full window and the work
// view turned it on themselves. The classic screen is redrawn instead: an
// editor that wrote on the normal screen (emacsclient's "Waiting for
// Emacs...", vim or nano in a terminal with no alternate screen) scrolled
// the window, and the next frame would start below the old view's top
// row, leaving it above the new one.
func (m *model) mouseBack(c tea.Cmd) tea.Cmd {
	if m.full || m.work != nil {
		return tea.Batch(c, tea.EnableMouseCellMotion)
	}
	return tea.Sequence(c, m.reflow())
}

// ---- /copy: a reply or its code to the clipboard -----------------------------

// lastReply is the text of the model's last reply.
func (m *model) lastReply() string {
	if r := m.replies(1); len(r) > 0 {
		return r[0]
	}
	return ""
}

// replies is the text of the model's last n replies, newest first.
func (m *model) replies(n int) []string {
	var out []string
	msgs := m.a.Messages()
	for i := len(msgs) - 1; i >= 0 && len(out) < n; i-- {
		if msgs[i].Role != "assistant" {
			continue
		}
		if t := strings.TrimSpace(session.StripNotes(session.FlatText(msgs[i].Content))); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// codeBlocks is the fenced code of a reply, each block as it was written,
// without its fences.
func codeBlocks(text string) []string {
	var blocks []string
	var cur []string
	in := false
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			if in {
				blocks = append(blocks, strings.Join(cur, "\n"))
				cur = nil
			}
			in = !in
			continue
		}
		if in {
			cur = append(cur, l)
		}
	}
	if in && len(cur) > 0 { // a block the reply never closed
		blocks = append(blocks, strings.Join(cur, "\n"))
	}
	return blocks
}

// clipRoutes are the ways text can reach the clipboard, as copy uses them.
type clipRoutes struct {
	ssh, tmux bool                     // over SSH; inside tmux
	local     func(text string) string // the system's own clipboard: the tool that took it, or ""
	osc52     func(text string)        // the terminal's clipboard sequence
	tmuxLoad  func(text string) bool   // tmux load-buffer -w
}

// copy puts text on the clipboard and says how: the system's own tool
// when there is one here (over SSH it would copy on the remote machine),
// else the terminal's sequence ("terminal"), which tmux also gets
// ("terminal+tmux").
func (r clipRoutes) copy(text string) string {
	if !r.ssh && r.local != nil {
		if how := r.local(text); how != "" {
			return how
		}
	}
	r.osc52(text)
	if r.tmux && r.tmuxLoad != nil && r.tmuxLoad(text) {
		return "terminal+tmux"
	}
	return "terminal"
}

// sentToTerminal says whether a copy only went to the terminal, which may
// not accept it.
func sentToTerminal(how string) bool { return strings.HasPrefix(how, "terminal") }

// copyText puts text on the clipboard and says which way it went (see
// clipRoutes.copy); a variable, so tests do not touch the real clipboard.
var copyText = func(text string) string {
	return clipRoutes{
		ssh:  os.Getenv("SSH_CONNECTION") != "",
		tmux: os.Getenv("TMUX") != "",
		local: func(text string) string {
			if runtime.GOOS == "windows" {
				// clip.exe reads the console code page and garbles UTF-8.
				if clipboard.WriteAll(text) == nil {
					return "clipboard"
				}
				return ""
			}
			var tools [][]string
			switch runtime.GOOS {
			case "darwin":
				tools = [][]string{{"pbcopy"}}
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
			return ""
		},
		osc52: func(text string) {
			termWrite("\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte(text)) + "\x07")
		},
		tmuxLoad: func(text string) bool {
			c := exec.Command("tmux", "load-buffer", "-w", "-")
			c.Stdin = strings.NewReader(text)
			return c.Run() == nil
		},
	}.copy(text)
}

// selectHint is the mouse gesture that makes the terminal's own selection
// in the full window, where a plain drag is Kyro's.
func selectHint() string {
	return selectHintFor(runtime.GOOS, os.Getenv("TERM_PROGRAM"), os.Getenv("LC_TERMINAL"))
}

// selectHintFor is selectHint for a system and terminal: the modifier
// that bypasses the mouse capture differs between terminals.
func selectHintFor(goos, termProgram, lcTerminal string) string {
	switch {
	case termProgram == "Apple_Terminal":
		return "fn+drag"
	case termProgram == "iTerm.app" || lcTerminal == "iTerm2":
		return "option+drag"
	case termProgram == "vscode" && goos == "darwin":
		return "option+click (turn on terminal.integrated.macOptionClickForcesSelection)"
	case goos == "darwin" && (termProgram == "" || termProgram == "tmux"):
		return "shift+drag (option+drag in iTerm2, fn+drag in Terminal)"
	}
	return "shift+drag"
}

// cmdCopy copies to the clipboard: the last reply; with a number, the
// reply that many back ("/copy 2" is the one before the last); "code",
// the last reply's code blocks; "code N", its Nth block.
func (m *model) cmdCopy(args string) tea.Cmd {
	f := strings.Fields(strings.ToLower(args))
	code := len(f) > 0 && f[0] == "code"
	if code {
		f = f[1:]
	}
	n := 0
	if len(f) > 1 {
		return m.say(copyUsage, "info")
	}
	if len(f) == 1 {
		v, err := strconv.Atoi(f[0])
		if err != nil || v < 1 {
			return m.say(copyUsage, "info")
		}
		n = v
	}
	var text, what string
	if code {
		r := m.lastReply()
		if r == "" {
			return m.say("No reply to copy yet.", "info")
		}
		blocks := codeBlocks(r)
		switch {
		case len(blocks) == 0:
			return m.say("The last reply has no code block.", "info")
		case n > len(blocks) && len(blocks) == 1:
			return m.say("The last reply has 1 code block: /copy code copies it.", "info")
		case n > len(blocks):
			return m.say(fmt.Sprintf("The last reply has %d code blocks: /copy code 1 to %d.", len(blocks), len(blocks)), "info")
		case n > 0:
			text, what = blocks[n-1], fmt.Sprintf("code block %d of the last reply", n)
		case len(blocks) == 1:
			text, what = blocks[0], "the code of the last reply"
		default:
			text, what = strings.Join(blocks, "\n\n"), fmt.Sprintf("the code of the last reply (%d blocks)", len(blocks))
		}
	} else {
		back := max(n, 1)
		rs := m.replies(back)
		switch {
		case len(rs) == 0:
			return m.say("No reply to copy yet.", "info")
		case len(rs) < back:
			return m.say(fmt.Sprintf("There %s only %s to copy.", map[bool]string{true: "is", false: "are"}[len(rs) == 1], plural1(len(rs), "reply", "replies")), "info")
		}
		text = rs[back-1]
		switch back {
		case 1:
			what = "the last reply"
		case 2:
			what = "the reply before the last"
		default:
			what = fmt.Sprintf("the reply %d back", back)
		}
	}
	lines := plural1(strings.Count(text, "\n")+1, "line", "lines")
	if sentToTerminal(copyText(text)) {
		return m.say(fmt.Sprintf("Sent %s (%s) to your terminal's clipboard. If nothing arrived, your terminal does not accept it: Terminal.app never does; in iTerm2 allow \"Applications in terminal may access clipboard\"; in tmux set -g set-clipboard on.", what, lines), "info")
	}
	return m.say(fmt.Sprintf("Copied %s (%s) to the clipboard.", what, lines), "ok")
}

// copyUsage says what /copy takes.
const copyUsage = "/copy copies the last reply; /copy 2 the one before it; /copy code its code blocks; /copy code 2 its second block."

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
	enter := "enter shows it again"
	if m.full {
		enter = "enter goes to it"
	}
	m.pick = &picker{title: fmt.Sprintf("“%s” · %d found, newest first · %s", drawableLine(strings.Join(words, " ")), len(items), enter), items: items, labelMax: 90, onPick: func(it pickItem) tea.Cmd {
		t := turns[it.Value.(int)]
		if m.full {
			// The full window has no scrollback: the view goes to the
			// message, on a band for a moment.
			if line := m.searchLine(turns, it.Value.(int)); line >= 0 {
				m.fv.top, m.fv.follow = line, false
				m.cv.flashLine, m.cv.flashUntil = line, time.Now().Add(time.Second)
				return tea.Tick(time.Second+50*time.Millisecond, func(time.Time) tea.Msg {
					return funcMsg(func(*model) tea.Cmd { return nil }) // the band goes
				})
			}
		}
		if t.role == "user" {
			return m.emit(func(w int) string { return renderUser(t.text, w) })
		}
		return m.emit(func(w int) string { return renderDoc(t.text, w-2) })
	}}
	return nil
}

// searchLine is the line of the full window's conversation where a
// message starts (-1: not found): the user's at the mark their messages
// carry, a reply at its ◆. Both are matched by their letters and digits,
// whatever Markdown did to them; a message said twice is counted from the
// end.
func (m *model) searchLine(turns []exportTurn, i int) int {
	lines := m.fullLines(m.contentWidth())
	t := turns[i]
	key := searchKey(t.text)
	if key == "" {
		return -1
	}
	later := 0
	for _, u := range turns[i+1:] {
		if u.role == t.role && keysMatch(searchKey(u.text), key) {
			later++
		}
	}
	for l := len(lines) - 1; l >= 0; l-- {
		if t.role == "user" && !strings.Contains(lines[l], promptMark) {
			continue
		}
		plain := ansi.Strip(lines[l])
		if t.role != "user" && !strings.HasPrefix(plain, glyphAgent+" ") {
			continue
		}
		if keysMatch(searchKey(plain), key) {
			if later == 0 {
				return l
			}
			later--
		}
	}
	return -1
}

// searchKey is the start of a text as its letters and digits, lower case.
func searchKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			if b.Len() >= 48 {
				break
			}
		}
	}
	return b.String()
}

// keysMatch says whether one key starts the other, by at least three
// characters (a line on screen holds only the start of a long message).
func keysMatch(a, b string) bool {
	n := min(len(a), len(b))
	return (n >= 3 || len(a) == len(b)) && n > 0 && a[:n] == b[:n]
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
