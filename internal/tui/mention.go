package tui

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode"

	"github.com/atotto/clipboard"
	tea "github.com/charmbracelet/bubbletea"
	rw "github.com/mattn/go-runewidth"
	"github.com/rivo/uniseg"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

// The @ list: typing @ and part of a path lists matching project files;
// Tab or Enter puts the chosen one into the message.

type mentionState struct {
	files   []fileEntry
	builtAt time.Time
	loading bool

	on         bool // the cursor is in an @ mention
	start, end int  // the mention's place in the input, in runes
	query      string
	hits       []string
	sel        int
	hidden     string // the input as it was when the list was closed with Esc
}

// mentionShown reports whether the @ list is on screen.
func (m *model) mentionShown() bool {
	return m.mention.on && (len(m.mention.hits) > 0 || m.mention.loading)
}

// cursorOffset is the cursor's place in the input, in runes.
func (m *model) cursorOffset() int {
	rows := strings.Split(m.ta.Value(), "\n")
	row := m.ta.Line()
	li := m.ta.LineInfo()
	off := 0
	for i := 0; i < row && i < len(rows); i++ {
		off += len([]rune(rows[i])) + 1
	}
	return off + li.StartColumn + li.ColumnOffset
}

// setInput replaces the input and puts the cursor at rune offset cur. The
// box is sized to the text and shows it from its first row, or down to the
// cursor when the message is taller than the box.
func (m *model) setInput(rs []rune, cur int) {
	w := max(m.ta.Width(), 1)
	rows := textRows(string(rs), w)
	m.fitRows, m.fitWidth = rows, w
	m.ta.SetHeight(min(max(rows, 1), inputRows))
	m.ta.SetValue(string(rs)) // from the top
	cur = min(max(cur, 0), len(rs))
	before := string(rs[:cur])
	row := strings.Count(before, "\n")
	col := len([]rune(before[strings.LastIndexByte(before, '\n')+1:]))
	// Each step goes up one wrapped row, so the text's rows bound the walk.
	for i := 0; m.ta.Line() > row && i <= rows; i++ {
		m.ta.CursorUp()
	}
	m.ta.SetCursor(col)
	// The textarea scrolls only to keep the cursor in view, and only over
	// the rows it last drew: draw them first.
	_ = m.ta.View()
	m.ta, _ = m.ta.Update(nil)
}

// cursorTo moves the input's cursor to rune offset to by the textarea's
// own moves, so the box scrolls as it does for the arrows: a step over
// each line end between, then straight to the column.
func (m *model) cursorTo(to int) {
	rs := []rune(m.ta.Value())
	to = min(max(to, 0), len(rs))
	before := string(rs[:to])
	row := strings.Count(before, "\n")
	for i := 0; m.ta.Line() > row && i <= len(rs); i++ {
		m.ta.CursorStart()
		m.ta, _ = m.ta.Update(tea.KeyMsg{Type: tea.KeyLeft})
	}
	for i := 0; m.ta.Line() < row && i <= len(rs); i++ {
		m.ta.CursorEnd()
		m.ta, _ = m.ta.Update(tea.KeyMsg{Type: tea.KeyRight})
	}
	m.ta.SetCursor(len([]rune(before[strings.LastIndexByte(before, '\n')+1:])))
	_ = m.ta.View()
	m.ta, _ = m.ta.Update(nil)
}

// inputRows is the most rows the input box grows to; a longer message
// scrolls inside it.
const inputRows = 10

// fitInput sizes the input box to the rows its text takes once wrapped, up
// to inputRows. A key that changes the text scrolls the textarea for the
// size it had before, so a box that grew would keep its first row out of
// sight and a blank row at the bottom: whenever the rows change, the text
// is seated again at the new size.
func (m *model) fitInput() {
	w := max(m.ta.Width(), 1)
	rows := textRows(m.ta.Value(), w)
	if rows == m.fitRows && w == m.fitWidth && m.ta.Height() == min(max(rows, 1), inputRows) {
		return
	}
	m.setInput([]rune(m.ta.Value()), m.cursorOffset())
}

// textRows is how many rows the input box gives text at width, each of its
// lines wrapped.
func textRows(text string, width int) int {
	rows := 0
	for _, l := range strings.Split(text, "\n") {
		rows += taRows(l, width)
	}
	return rows
}

// taRows is how many rows the input box gives one line of text at width:
// the textarea's own word wrap, step for step, so the box is exactly as tall
// as what it shows.
func taRows(line string, width int) int {
	var (
		lines  = [][]rune{{}}
		word   []rune
		row    int
		spaces int
	)
	for _, r := range []rune(line) {
		if unicode.IsSpace(r) {
			spaces++
		} else {
			word = append(word, r)
		}
		if spaces > 0 {
			if uniseg.StringWidth(string(lines[row]))+uniseg.StringWidth(string(word))+spaces > width {
				row++
				lines = append(lines, []rune{})
			}
			lines[row] = append(lines[row], word...)
			lines[row] = append(lines[row], []rune(strings.Repeat(" ", spaces))...)
			spaces, word = 0, nil
			continue
		}
		// A word whose last character is double width may not fit the row
		// it is on.
		last := rw.RuneWidth(word[len(word)-1])
		if uniseg.StringWidth(string(word))+last > width {
			if len(lines[row]) > 0 {
				row++
				lines = append(lines, []rune{})
			}
			lines[row] = append(lines[row], word...)
			word = nil
		}
	}
	// The last row keeps room for the cursor after it.
	if uniseg.StringWidth(string(lines[row]))+uniseg.StringWidth(string(word))+spaces >= width {
		return len(lines) + 1
	}
	return len(lines)
}

// refreshMention updates the @ list after the input changed.
func (m *model) refreshMention() tea.Cmd {
	mt := &m.mention
	v := m.ta.Value()
	if mt.hidden != "" && v == mt.hidden {
		mt.on = false
		return nil
	}
	mt.hidden = ""
	start, end, q, ok := mentionAt([]rune(v), m.cursorOffset())
	if !ok {
		mt.on = false
		return nil
	}
	wasOn := mt.on
	if !wasOn || q != mt.query {
		mt.sel = 0
	}
	mt.on, mt.start, mt.end, mt.query = true, start, end, q
	var cmd tea.Cmd
	if !wasOn && !mt.loading && (mt.files == nil || time.Since(mt.builtAt) > 20*time.Second) {
		mt.loading = true
		root := m.o.Root
		cmd = func() tea.Msg {
			files := listProjectFiles(root, maxIndexFiles)
			return funcMsg(func(m *model) tea.Cmd {
				m.mention.files, m.mention.builtAt, m.mention.loading = files, time.Now(), false
				if m.mention.on {
					m.mention.hits = matchFiles(files, m.mention.query, 50)
				}
				return nil
			})
		}
	}
	mt.hits = matchFiles(mt.files, q, 50)
	return cmd
}

// keyMention handles keys while the @ list is shown.
func (m *model) keyMention(msg tea.KeyMsg) (bool, tea.Cmd) {
	mt := &m.mention
	if !m.mentionShown() {
		return false, nil
	}
	switch msg.String() {
	case "esc":
		mt.hidden, mt.on = m.ta.Value(), false
		return true, nil
	}
	if len(mt.hits) == 0 {
		return false, nil
	}
	sel := clampSel(mt.sel, len(mt.hits))
	switch msg.String() {
	case "up":
		mt.sel = clampSel(sel-1, len(mt.hits))
		return true, nil
	case "down":
		mt.sel = clampSel(sel+1, len(mt.hits))
		return true, nil
	case "enter":
		if mt.hits[sel] == mt.query {
			return false, nil // already complete: send
		}
		fallthrough
	case "tab":
		out, cur := completeMention([]rune(m.ta.Value()), mt.start, mt.end, mt.hits[sel])
		m.setInput(out, cur)
		mt.on = false
		return true, nil
	}
	return false, nil
}

func (m *model) viewMention() string {
	mt := &m.mention
	if len(mt.hits) == 0 {
		return " " + sDim.Render("Looking for files…")
	}
	sel := clampSel(mt.sel, len(mt.hits))
	const rows = 8
	start := 0
	if sel >= rows {
		start = sel - rows + 1
	}
	var b strings.Builder
	if start > 0 {
		b.WriteString(sDim.Render(fmt.Sprintf(" ↑ %d more", start)) + "\n")
	}
	for i := start; i < len(mt.hits) && i < start+rows; i++ {
		p := mt.hits[i]
		kind := ""
		if imageMIME(p) != "" {
			kind = "  image"
		}
		shown := truncate("@"+drawableLine(p), m.width-12) // a file's name may hold anything
		if i == sel {
			b.WriteString(withBG(" "+sAccent.Bold(true).Render(shown)+sDim.Render(kind)+" ", cSelBG, 0) + "\n")
		} else {
			b.WriteString(" " + shown + sDim.Render(kind) + "\n")
		}
	}
	if rest := len(mt.hits) - (start + rows); rest > 0 {
		b.WriteString(sDim.Render(fmt.Sprintf(" ↓ %d more", rest)) + "\n")
	}
	b.WriteString(sDim.Render(" ↑↓ choose · tab or enter attaches · esc closes"))
	return b.String()
}

func plural(n int, word string) string {
	switch {
	case n == 1:
		return "1 " + word
	case strings.HasSuffix(word, "ch"):
		return fmt.Sprintf("%d %ses", n, word)
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// insertMentions puts files into the input as @ mentions at the cursor.
func (m *model) insertMentions(paths []string) tea.Cmd {
	var toks []string
	for _, p := range paths {
		toks = append(toks, mentionFor(m.o.Root, p))
	}
	text := strings.Join(toks, " ") + " "
	rs := []rune(m.ta.Value())
	cur := m.cursorOffset()
	if cur > 0 && cur <= len(rs) && rs[cur-1] != ' ' && rs[cur-1] != '\n' {
		text = " " + text
	}
	m.ta.InsertString(text)
	m.fitInput()
	return m.refreshMention()
}

// The clipboard, as Ctrl+V reads it. Variables so tests can stand in for it.
var (
	clipImage = clipboardImage
	clipText  = clipboard.ReadAll
)

// pasteImage attaches a picture from the clipboard at the cursor (Ctrl+V);
// without one it pastes the clipboard's text there.
func (m *model) pasteImage() tea.Cmd {
	dir := config.Path("tmp")
	root := m.o.Root
	return func() tea.Msg {
		p, err := clipImage(dir)
		var text string
		if err != nil {
			text, _ = clipText()
		}
		return funcMsg(func(m *model) tea.Cmd {
			if err == nil {
				return m.insertMentions([]string{p})
			}
			if strings.TrimSpace(text) != "" {
				if imgs := pastedImages(root, text); len(imgs) > 0 {
					return m.insertMentions(imgs)
				}
				return m.pasteText(text)
			}
			if errors.Is(err, errNoImage) {
				return m.say(emptyClipboard(os.Getenv), "info")
			}
			return m.say(err.Error(), "warn")
		})
	}
}

// emptyClipboard says that the clipboard held nothing to paste. Over SSH
// the clipboard Kyro reads is the one of the machine it runs on, never the
// one of the computer in front of you, so it says what works instead.
func emptyClipboard(getenv func(string) string) string {
	s := "No picture or text found on the clipboard."
	if getenv("SSH_CONNECTION") != "" || getenv("SSH_TTY") != "" {
		s += " Over SSH Kyro reads the clipboard of the machine it runs on, not yours: save the screenshot and give Kyro its path, or run Kyro on your own computer."
	}
	return s
}
