package tui

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/atotto/clipboard"
	tea "github.com/charmbracelet/bubbletea"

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

// setInput replaces the input and puts the cursor at rune offset cur.
func (m *model) setInput(rs []rune, cur int) {
	m.ta.SetValue(string(rs))
	cur = min(max(cur, 0), len(rs))
	before := string(rs[:cur])
	row := strings.Count(before, "\n")
	col := len([]rune(before[strings.LastIndexByte(before, '\n')+1:]))
	for i := 0; m.ta.Line() > row && i < 1000; i++ {
		m.ta.CursorUp()
	}
	m.ta.SetCursor(col)
	m.fitInput()
}

func (m *model) fitInput() {
	m.ta.SetHeight(min(max(m.ta.LineCount(), 1), 10))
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
		shown := truncate("@"+p, m.width-12)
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

// pasteImage attaches a picture from the clipboard (Ctrl+V on an empty
// input); without one it pastes the clipboard's text.
func (m *model) pasteImage() tea.Cmd {
	dir := config.Path("tmp")
	root := m.o.Root
	return func() tea.Msg {
		p, err := clipboardImage(dir)
		var text string
		if err != nil {
			text, _ = clipboard.ReadAll()
		}
		return funcMsg(func(m *model) tea.Cmd {
			if err == nil {
				return m.insertMentions([]string{p})
			}
			if strings.TrimSpace(text) != "" {
				if imgs := pastedImages(root, text); len(imgs) > 0 {
					return m.insertMentions(imgs)
				}
				m.ta.InsertString(text)
				m.fitInput()
				return m.refreshMention()
			}
			if errors.Is(err, errNoImage) {
				return m.say("No image found on the clipboard.", "info")
			}
			return m.say(err.Error(), "warn")
		})
	}
}
