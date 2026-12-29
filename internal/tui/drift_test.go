package tui

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	memstore "github.com/sirxsniper/kyro-harness/internal/memory"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/snapshot"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// The full window must show exactly the frame Kyro drew, however long the
// session and whatever the model, the tools and the user write. These tests
// replay a long session through the real renderer into a model of the
// terminal (vt_test.go) and check every frame: as many rows as the window,
// none wider than the window on the terminal, nothing in a row that moves
// the cursor, the screen never scrolling, every row of a box in the bottom
// area ending on its border, and what the window shows after the frame is
// the frame.

// driftTexts are what replies, tool output, file names, tasks and agents'
// lines can hold that terminals and the screen's measure may not agree on.
var driftTexts = []string{
	"Done ✅ all 12 checks pass 🚀 and the build is green 🎉 ⭐ ⌛",
	"⚠\ufe0f Careful: the cache is stale ✔\ufe0f fixed ☑\ufe0f ❤\ufe0f ✳\ufe0f ℹ\ufe0f ↔\ufe0f 1\ufe0f\u20e3 2\ufe0f\u20e3 #\ufe0f\u20e3",
	"The team 👨\u200d👩\u200d👧\u200d👦 and 👩\u200d💻 at work, 🏳\ufe0f\u200d🌈 flag, 🧑🏽\u200d🚀 astronaut, 👍🏽 thumbs up",
	"Flags 🇬🇧 🇯🇵 🇺🇸 and a lone 🇬 letter",
	"漢字かな交じり文 한국어 텍스트 ＡＢＣ全角 「引用」 中文标点，。",
	"Ambiguous → \xe2\x80\x94 … · ° ± × ÷ ★ ① Ω α β ‘quotes’ “double” ■ □ ○ ● ▲",
	"Combining é ñ ǘ, Thai กำลังทำ, Devanagari क्षत्रिय नमस्ते कि, Tamil தமிழ்",
	"Tabs\tin\tthe\ttext\tafter\twords",
	"Controls: form\x0cfeed, vertical\x0btab, back\bspace, bell\x07, nul\x00, del\x7f end",
	"Escapes: \x1b[2J\x1b[H cleared \x1b[31mred\x1b[0m \x1b[1A up \x1b[3B down \x1bD index \x1bE next \x1b]0;title\x07 \x1b[10G col",
	"C1: \u0085next line \u0084index \u009b31m csi, separators \u2028line\u2029paragraph",
	"Soft\u00adhyphen, zero\u200bwidth, joiner\u200dhere, word\u2060joiner, \ufeffbom",
	"A very long word " + strings.Repeat("abcdefghij", 40),
	"See https://example.com/" + strings.Repeat("path/segment-", 24) + "?q=" + strings.Repeat("x", 60),
	"A line that ends on emoji " + strings.Repeat("· ", 70) + "🚀🚀🚀",
	"Arabic مرحبا بالعالم and Hebrew שלום עולם mixed with English",
	"Two lines\nin one field\r\nwith a CRLF and\ra carriage return",
	"Moves: \x1b[999Gfar right, \x1b[200C forward, \x1b[5;999H somewhere, \x1b[2;3r region, then the rest",
	"A link \x1b]8;;https://example.com/docs and no end to it",
	"VS16 inside joined emoji: 🤷\u200d♂\ufe0f shrug, 🕵\ufe0f\u200d♂\ufe0f detective, 👁\ufe0f\u200d🗨\ufe0f eye, 🧟\u200d♂\ufe0f zombie, 🧔\u200d♂\ufe0f, 👨\u200d⚕\ufe0f",
}

// joinedVS16 are joined emoji with VS16 after a later character, each four
// cells on a terminal that counts character by character.
const joinedVS16 = "🤷\u200d♂\ufe0f🕵\ufe0f\u200d♂\ufe0f👁\ufe0f\u200d🗨\ufe0f🧟\u200d♂\ufe0f"

// driftOutput is tool output as programs print it: colours, progress
// lines, cursor moves, tabs and bytes that are not UTF-8.
var driftOutput = "exit_code: 1\nstdout:\n" +
	"\x1b[32m✓\x1b[0m parses the config \x1b[2m(3 ms)\x1b[0m\n" +
	"\x1b[31m✗\x1b[0m keeps the order \x1b[1A\x1b[2K\x1b[1Gredrawn\n" +
	"progress 10%\rprogress 50%\rprogress 100%\n" +
	"col1\tcol2\tcol3\t" + strings.Repeat("wide\t", 30) + "\n" +
	"bytes \xff\xfe\xfd latin-1 caf\xe9 na\xefve\n" +
	"page\x0cbreak and \x1b[5B moved down \x1bD indexed\n" +
	"stderr:\n" + driftTexts[2] + "\n" + driftTexts[4] + "\n"

// driftDiff is a diff of long JSON lines with the same.
func driftDiff() string {
	var b strings.Builder
	b.WriteString("@@ -57,4 +57,4 @@\n")
	for i, t := range driftTexts {
		fmt.Fprintf(&b, " %d\t{\"id\": \"unit-%d\", \"name\": %q, \"tags\": [\"🚀\", \"漢字\", \"⚠\ufe0f\"], \"note\": %q}\n", 57+i, i, t, strings.Repeat("long value ", 12))
		if i%3 == 0 {
			fmt.Fprintf(&b, "-%d\t{\"id\": \"unit-%d\", \"old\": %q}\n", 57+i, i, t)
			fmt.Fprintf(&b, "+%d\t{\"id\": \"unit-%d\", \"new\": %q}\n", 57+i, i, t+" 👨\u200d👩\u200d👧")
		}
	}
	return b.String()
}

// firstCells is s cut to n characters.
func firstCells(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// driftRun is one session replayed through the renderer.
type driftRun struct {
	t       *testing.T
	m       *model
	f       *tea.Frames
	vt      *vtTerm
	w, h    int
	compose bool
	sync    bool
	step    string
	frames  int
	inFull  bool                // the last frame was drawn in full
	found   map[string][]string // a kind of problem: where it was seen
	// cursor, when set, is the input cursor's state for the next frames:
	// "shown" or "hidden"; "" lets it blink with each frame.
	cursor string
}

func newDriftRun(t *testing.T, w, h int, compose, sync bool) *driftRun {
	lipgloss.SetColorProfile(termenv.TrueColor)
	lipgloss.SetHasDarkBackground(true)
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii) })
	m := frameScene(t, w, h, "/Users/sam/Downloads/NexusOS")
	// The screen's own clock stands still: Bypass's toast, which fades after
	// a few seconds of real time, shows for the whole run instead of going
	// at whatever frame the machine's speed puts it on (the blink check
	// once took its going for the cursor changing the bottom area).
	still := time.Now()
	m.bp.now = func() time.Time { return still }
	m.o.Version = "v0.1.52"
	m.hw = hwInfo{Host: "mac", OS: "macOS", CPU: "Apple M5", Threads: 10, CPUPct: 20, MemUsed: 14 << 30, MemTotal: 32 << 30, GPU: "Apple M5", GPUPct: 7}
	vt := newVT(w, h)
	vt.compose = compose
	d := &driftRun{t: t, m: m, vt: vt, w: w, h: h, compose: compose, sync: sync, found: map[string][]string{}}
	d.f = tea.NewFrames(vt, w, h)
	if sync {
		d.f.SyncOutput()
	}
	return d
}

func (d *driftRun) note(kind, where string) {
	if len(d.found[kind]) < 6 {
		d.found[kind] = append(d.found[kind], where)
	} else if len(d.found[kind]) == 6 {
		d.found[kind] = append(d.found[kind], "…")
	}
}

// strayIn is the first thing in a row of a frame that is not text or a
// colour: a control character, an escape sequence other than a colour, a
// C1 control or line separator, or bytes that are not UTF-8.
func strayIn(line string) (kind, what string) {
	var state byte
	for s := line; s != ""; {
		seq, _, n, st := ansi.DecodeSequence(s, state, nil)
		state = st
		switch c := seq[0]; {
		case c == 0x1b:
			// Kyro's own: colours, the marks, and a column on the row
			// exactly where the line was measured to. Kyro moves to a
			// column only to put what follows where it was measured to be;
			// a move back over what the row holds came from outside.
			_, picture := tea.PictureRows(seq)
			own := len(seq) > 2 && seq[1] == '[' && seq[len(seq)-1] == 'm' || seq == promptMark || seq == tea.PaintAll || picture
			if len(seq) > 2 && seq[1] == '[' && seq[len(seq)-1] == 'G' {
				col, err := strconv.Atoi(seq[2 : len(seq)-1])
				if seq == "\x1b[G" {
					col, err = 1, nil
				}
				own = err == nil && col-1 == tea.CellWidth(line[:len(line)-len(s)])
			}
			if !own {
				return "an escape sequence", fmt.Sprintf("%q", seq)
			}
		case c < 0x20 || c == 0x7f:
			return "a control character", fmt.Sprintf("%q", seq)
		case c >= 0x80 && c < 0xc0 || !utf8.ValidString(seq):
			return "bytes that are not UTF-8", fmt.Sprintf("%q", seq)
		default:
			for _, r := range seq {
				if r >= 0x80 && r <= 0x9f || r == 0x2028 || r == 0x2029 {
					return "a C1 control or line separator", fmt.Sprintf("U+%04X", r)
				}
			}
		}
		s = s[n:]
	}
	return "", ""
}

// overflows reports whether a row of a frame is wider than the window on
// the terminal: written alone on the top row it wraps, or moves the cursor
// off its row.
func (d *driftRun) overflows(line string) bool {
	t := newVT(d.w, 3)
	t.compose = d.compose
	t.Write([]byte(line))
	return t.wraps > 0 || t.scrolls > 0 || t.y != 0
}

// widthsOff lists the characters of a row the terminal draws wider than
// the screen's measure, and the row's width both ways.
func widthsOff(line string, compose bool) string {
	var off []string
	tw := 0
	for s := vtValid(ansi.Strip(keepText(line))); s != ""; {
		cl, _ := ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth)
		if cl == "" {
			cl = s[:1]
		}
		s = s[len(cl):]
		w := vtClusterWidth(cl, compose)
		tw += w
		if mw := tea.CellWidth(cl); w > mw && len(off) < 8 {
			off = append(off, fmt.Sprintf("%+q %d/%d", cl, w, mw))
		}
	}
	return fmt.Sprintf(" (%d cells on the terminal, %d measured; terminal/measure: %s)", tw, tea.CellWidth(line), strings.Join(off, ", "))
}

// expected is the window as the frame means it: each row written on its
// own, from its first column, without wrapping, with only what Kyro means
// by its rows (keepText).
func (d *driftRun) expected(lines []string) []string {
	t := newVT(d.w, d.h)
	t.compose = d.compose
	t.noWrap = true
	for i, l := range lines {
		if i >= d.h {
			break
		}
		fmt.Fprintf(t, "\x1b[%d;1H\x1b[2K", i+1)
		t.Write([]byte(keepText(l)))
	}
	return t.screen()
}

// keepText is a row with only what Kyro means by it: text, colours, an
// erase to the row's end, and a move to the column the row has reached by
// the screen's measure, which lines up what follows in a terminal that
// drew the row narrower. A move elsewhere on the row or another erase
// came from outside: one the terminal carries out makes the window differ
// from the frame.
func keepText(line string) string {
	var b strings.Builder
	var state byte
	for s := line; s != ""; {
		seq, _, n, st := ansi.DecodeSequence(s, state, nil)
		state = st
		switch c := seq[0]; {
		case c == 0x1b:
			switch {
			case len(seq) < 3 || seq[1] != '[':
			case seq[len(seq)-1] == 'm', seq == "\x1b[K", seq == "\x1b[0K":
				b.WriteString(seq)
			case seq[len(seq)-1] == 'G':
				col, err := strconv.Atoi(seq[2 : len(seq)-1])
				if seq == "\x1b[G" {
					col, err = 1, nil
				}
				if err == nil && col-1 == tea.CellWidth(line[:len(line)-len(s)]) {
					b.WriteString(seq)
				}
			}
		case c < 0x20 || c == 0x7f || c >= 0x80 && c < 0xc0:
		default:
			for _, r := range seq {
				switch {
				case r >= 0x80 && r <= 0x9f:
				case r == 0x2028 || r == 0x2029:
					b.WriteRune(' ')
				default:
					b.WriteRune(r)
				}
			}
		}
		s = s[n:]
	}
	return b.String()
}

// frame draws the model's view through the renderer and checks it. The
// input's cursor shows in one frame and is hidden in the next, as it
// blinks between frames on the terminal.
func (d *driftRun) frame() {
	d.frames++
	switch d.cursor {
	case "shown":
		d.m.ta.Cursor.Blink = false
	case "hidden":
		d.m.ta.Cursor.Blink = true
	default:
		d.m.ta.Cursor.Blink = d.frames%2 == 0
	}
	v := d.m.View()
	d.inFull = strings.HasPrefix(v, tea.PaintAll)
	lines := strings.Split(v, "\n")
	where := func(row int) string {
		s := ""
		if row >= 0 && row < len(lines) {
			s = strings.TrimSpace(ansi.Strip(lines[row]))
			if len([]rune(s)) > 70 {
				s = string([]rune(s)[:70]) + "…"
			}
		}
		return fmt.Sprintf("%dx%d %s, row %d: %q", d.w, d.h, d.step, row, s)
	}
	if len(lines) != d.h {
		d.note(fmt.Sprintf("a frame of %d rows in a window of %d", len(lines), d.h), where(-1))
	}
	for i, l := range lines {
		if kind, what := strayIn(l); kind != "" {
			d.note("a row carries "+kind, where(i)+" holds "+what)
		}
		if d.overflows(l) {
			d.note("a row is wider than the window on the terminal", where(i)+widthsOff(l, d.compose))
		}
	}
	scrolls, wraps := d.vt.scrolls, d.vt.wraps
	d.f.Draw(v)
	if d.vt.scrolls != scrolls {
		d.note("the screen scrolled while a frame was drawn", fmt.Sprintf("%s: %d rows", where(-1), d.vt.scrolls-scrolls))
	}
	if d.vt.wraps != wraps {
		d.note("a character wrapped onto the next row", where(-1))
	}
	if d.vt.syncDepth != 0 {
		d.note("a frame began synchronised output and did not end it", where(-1))
		d.vt.syncDepth = 0
	}
	if m := d.m; m.full && (m.work == nil || m.perm != nil || m.ask != nil) && d.w >= 40 && d.h >= fullMinH {
		if row, what := d.vt.boxEdgesOff(d.h-m.fv.footRows, d.h); what != "" {
			d.note("a box's row does not end on its border", where(row)+": "+what)
		}
	}
	want, got := d.expected(lines), d.vt.screen()
	for i := range want {
		if want[i] != got[i] {
			d.note("the window does not show the frame", fmt.Sprintf("%s\n      frame:  %q\n      window: %q", where(i), strings.TrimRight(want[i], " "), strings.TrimRight(got[i], " ")))
			break
		}
	}
}

func (d *driftRun) ev(e agent.Event) { d.m.Update(evMsg(e)) }

// reply streams text in uneven pieces, drawing a frame now and then, as the
// screen does while a model writes.
func (d *driftRun) reply(text string) {
	for i, n := 0, 0; i < len(text); n++ {
		j := min(i+5+n%11, len(text))
		for j < len(text) && !utf8.RuneStart(text[j]) {
			j++ // a model's pieces are whole characters
		}
		d.ev(agent.Event{Kind: agent.EvText, Text: text[i:j]})
		i = j
		if n%3 == 0 {
			d.m.frame++
			d.frame()
		}
	}
	d.ev(agent.Event{Kind: agent.EvReplyDone})
	d.frame()
}

func (d *driftRun) resize(w, h int) {
	d.w, d.h = w, h
	d.vt.resize(w, h)
	d.m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	d.f.Do(tea.WindowSizeMsg{Width: w, Height: h})
	d.frame()
}

// session is a long workflow session in Bypass with everything that can
// change the frame, round after round.
func (d *driftRun) session(rounds int) {
	m := d.m
	now := time.Now()
	start := now.Add(-5 * time.Minute)
	m.a.State().Workflow = &tools.Workflow{Goal: "Build a double-clickable browser game 🎮 in game/ that plays the Zombies loop, 漢字 too", Phase: "build",
		Started: start, PhaseStart: map[string]time.Time{"build": start}, PhaseEnd: map[string]time.Time{}, Results: map[string]string{}}
	activity := "Shell python3 -m unittest -q"
	running := true
	m.fr.runs = func() []agent.Run {
		return []agent.Run{{ID: 2, Role: "builder", Phase: "build", Background: true, BgID: 2, State: "running", Started: start, Tokens: 336_400, Activity: activity, StepCount: 14}}
	}
	m.fr.bgItems = func() []tools.BackgroundItem {
		items := []tools.BackgroundItem{{ID: 2, Kind: tools.KindAgent, Label: "builder · Build step", Role: "builder", Phase: "build", Started: start, Running: true, State: "running", Activity: activity, Tools: 14}}
		if running {
			items = append(items, tools.BackgroundItem{ID: 3, Kind: tools.KindShell, Label: "npm run dev\t🚀", Command: "npm run dev -- --port 5173\n# then open it", Started: start, Running: true, State: "running", Tail: []string{activity}})
		}
		return items
	}
	m.running, m.agentTurn, m.started, m.turnStart = true, true, now.Add(-6*time.Minute), now
	m.mainTool = "workflow"
	m.setMode(permission.Full)
	d.step = "start"
	d.frame()
	for round := 0; round < rounds; round++ {
		for i, text := range driftTexts {
			d.step = fmt.Sprintf("round %d, text %d", round, i)
			activity = "Edit " + text
			running = i%4 != 0
			m.a.State().Todos = []tools.Todo{{Content: text, Status: "in_progress", Started: now}, {Content: "Check " + driftTexts[(i+1)%len(driftTexts)], Status: "pending"}}
			m.addChanges([]snapshot.Change{{Path: fmt.Sprintf("game/%d-%s.json", i, strings.ReplaceAll(firstCells(text, 30), "/", "_")), Added: i + 1}})
			m.stats.LiveTPS = 150 + float64(i)
			if i%5 == 0 {
				d.f.Do(tea.SetWindowTitle("◐ kyro · NexusOS · build " + firstCells(text, 20))())
				// The bell and a notification go between frames.
				d.f.Do(tea.Raw("\a\x1b]777;notify;Kyro;" + firstCells(text, 20) + "\x1b\\")())
			}

			// The user's message, a thought, the reply.
			m.emit(func(w int) string { return renderUser("Next: "+text, w) })
			d.frame()
			d.ev(agent.Event{Kind: agent.EvReasoning, Text: "Let me check " + text + "\nThen go on.\n"})
			m.thinking = true
			d.frame()
			d.reply("Here is what I found: " + text + "\n\n- " + text + "\n- `" + text + "`\n\n| a | b |\n|---|---|\n| " + text + " | ok |\n\n```json\n{\"k\": \"" + text + "\"}\n```\n")

			// Tool calls: a read, an edit with a diff, a command.
			d.ev(agent.Event{Kind: agent.EvToolArgs, Tool: "edit_file", Summary: "game/" + text, Size: 900})
			d.frame()
			d.ev(agent.Event{Kind: agent.EvToolStart, Tool: "read_file", Summary: "game/data/" + text})
			d.frame()
			d.ev(agent.Event{Kind: agent.EvToolEnd, Tool: "read_file", Summary: "game/data/" + text, Display: "120 lines " + text})
			d.ev(agent.Event{Kind: agent.EvToolStart, Tool: "edit_file", Summary: "build/data/game/units.json"})
			d.ev(agent.Event{Kind: agent.EvToolEnd, Tool: "edit_file", Summary: "build/data/game/units.json", Display: "+3 −2", Diff: driftDiff()})
			d.frame()
			d.ev(agent.Event{Kind: agent.EvToolStart, Tool: "run_shell_command", Summary: "python3 - <<'PY' " + text})
			d.ev(agent.Event{Kind: agent.EvToolProgress, Tool: "run_shell_command", Text: text})
			d.frame()
			d.ev(agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "python3 - <<'PY' " + text, Display: "exit 1 · 0.8s", Output: driftOutput, IsError: true})
			d.ev(agent.Event{Kind: agent.EvNotice, Text: "Note: " + text, Level: "warn"})
			d.frame()

			// The goal: its criteria, why it is blocked and what was tried
			// hold the same texts; /goal status and the card of a goal met
			// draw them in the conversation.
			d.goal(text, i)
			d.frame()

			// The output viewer, on a call whose summary and display hold
			// the text, stepping to the others and down the output.
			if i%2 == 0 {
				d.ev(agent.Event{Kind: agent.EvToolStart, Tool: "run_shell_command", Summary: text})
				d.ev(agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: text, Display: "exit 1 · 0.8s " + text, Output: driftOutput + text + "\n", IsError: true})
				d.outputViewer()
			}

			// The bottom area grows and shrinks; a queued message comes and
			// goes; the suggestion changes.
			switch i % 4 {
			case 0:
				m.ta.SetValue("first line " + text + "\nsecond line\nthird line 🚀")
				m.fitInput()
			case 1:
				m.queued = append(m.queued, "after this: "+text)
				m.setSuggest("build the html game now, " + text)
			case 2:
				m.ta.SetValue("/")
			case 3:
				m.ta.SetValue("")
				m.fitInput()
				m.queued = nil
			}
			d.frame()

			// A box opens and closes: a permission box shows the text in
			// the command, the folder, the agent asking and why it asks, or
			// in the file a change names and where checks run.
			switch i % 3 {
			case 0:
				m.Update(permMsg{req: agent.PermissionRequest{Tool: "run_shell_command", Summary: "rm -rf build/ " + text, Sub: "builder " + text,
					Args:    map[string]any{"command": "rm -rf build/ " + text, "directory": "game/" + text},
					Verdict: permission.Verdict{Reason: "it deletes " + text, Detail: "rm -rf " + text}}, reply: make(chan agent.PermissionAnswer, 1)})
				d.frame()
				m.perm = nil
			case 1:
				m.Update(askMsg{q: tools.Question{Text: "Which one? " + text, Header: "Choice", Options: []string{text, "the other " + text}, Recommended: -1}, reply: make(chan string, 1)})
				d.frame()
				m.ask = nil
			case 2:
				for _, r := range []agent.PermissionRequest{
					{Tool: "edit", Summary: "game/units.json", Args: map[string]any{"file_path": "game/" + text + ".json", "old_string": text, "new_string": "b"}},
					{Tool: "try_checks", Summary: "checks", Args: map[string]any{"where": text, "checks": []any{"go test ./... " + text}}},
				} {
					m.Update(permMsg{req: r, reply: make(chan agent.PermissionAnswer, 1)})
					d.frame()
					m.perm = nil
				}
			}
			d.frame()
			m.frame++
			m.hw.CPUPct = float64(10 + i*5%80)
			m.sideAt = time.Time{}
			m.dirty()
			d.frame()
		}
		d.step = fmt.Sprintf("round %d, joined emoji", round)
		d.joined()

		// The work view, with the agents and the job.
		d.step = fmt.Sprintf("round %d, the work view", round)
		m.openWork()
		for i := 0; i < 4; i++ {
			activity = "Shell " + driftTexts[i]
			m.frame++
			d.frame()
			m.Update(tea.KeyMsg{Type: tea.KeyDown})
		}
		m.closeWork()
		d.frame()

		// Resizes.
		d.step = fmt.Sprintf("round %d, resize", round)
		switch round % 3 {
		case 0:
			w, h := d.w, d.h
			d.resize(160, 45)
			d.resize(80, 24)
			d.resize(w, h)
		case 1:
			d.resize(d.w-1, d.h-1)
			d.resize(d.w+1, d.h+1)
		}
	}
}

// joined puts joined emoji with VS16 after a later character at the end
// of rows nothing is drawn after: a task in the sidebar, the queued
// messages and the input box, wherever the cut falls.
func (d *driftRun) joined() {
	m := d.m
	zombie := "🧟\u200d♂\ufe0f"
	m.a.State().Todos = []tools.Todo{{Content: "Add the zombie unit " + zombie, Status: "in_progress", Started: time.Now()}, {Content: "Draw " + joinedVS16, Status: "pending"}}
	for _, q := range []string{"make " + zombie + zombie, "then " + joinedVS16} {
		m.queued = append(m.queued, q)
		m.emit(func(w int) string { return renderUserWith(q, "· after this turn", w) })
	}
	m.ta.SetValue("the units " + joinedVS16 + "\n" + strings.Repeat(zombie, 120))
	m.fitInput()
	m.sideAt = time.Time{}
	m.dirty()
	d.frame()
	d.reply("Added " + zombie + " to the roster. " + strings.Repeat(joinedVS16+" ", 30) + "\n")
	for _, n := range []int{d.w/2 - 30, d.w/4 + 7, d.w - 50} {
		// Rows that end on one, wherever the cut falls.
		m.queued = []string{strings.Repeat("a", max(n, 1)) + strings.Repeat(zombie, 40)}
		m.a.State().Todos[0].Content = strings.Repeat("b", max(n/2, 1)) + strings.Repeat(joinedVS16, 20)
		m.ta.SetValue(strings.Repeat("c", max(n, 1)) + strings.Repeat(zombie, 60))
		m.fitInput()
		m.sideAt = time.Time{}
		m.dirty()
		d.blink()
	}
	// The input's last row exactly as wide as the room for it by the
	// screen's measure, the cursor after it.
	room := max(d.w-4, 22) - 4
	m.ta.SetValue(strings.Repeat("👍🏽", room/4) + strings.Repeat("d", room%4))
	m.fitInput()
	d.blink()
	m.ta.SetValue("")
	m.fitInput()
	m.queued = nil
	d.frame()
}

// blink draws the frame with nothing changed but the input's cursor, set
// on purpose to each state in turn (shown, hidden, shown, then hidden,
// shown, hidden), so both halves of the blink are drawn whatever frame it
// falls on: the bottom area keeps its height and the screen is not drawn
// in full for it.
func (d *driftRun) blink() {
	m := d.m
	defer func() { d.cursor = "" }()
	for _, first := range []string{"shown", "hidden"} {
		d.cursor = first
		d.frame()
		rows := m.fv.footRows
		for _, next := range map[string][]string{"shown": {"hidden", "shown"}, "hidden": {"shown", "hidden"}}[first] {
			d.cursor = next
			d.frame()
			if m.fv.footRows != rows || d.inFull {
				d.note("the bottom area changes as the cursor blinks", fmt.Sprintf("%dx%d %s: %d rows with the cursor %s, then %d with it %s, drawn in full %v",
					d.w, d.h, d.step, rows, first, m.fv.footRows, next, d.inFull))
				return
			}
		}
	}
}

// goal sets a goal whose criteria hold text, blocked on every other text
// with text as why and what was tried, and shows it as /goal status and,
// now and then, as the card of a goal met.
func (d *driftRun) goal(text string, i int) {
	m, s := d.m, d.m.a.State()
	s.StartGoal("Ship the game " + text)
	s.AgreeGoal("", []tools.Criterion{
		{Check: "go test " + text + " ./...", Proves: "it works " + text},
		{Check: "sh .kyro/checks/" + text + ".sh", Proves: text},
		{Check: "go vet ./...", Proves: "vet is clean"},
	})
	s.RecordCriterion("go vet ./...", true, time.Now())
	s.RecordCriterion("sh .kyro/checks/"+text+".sh", false, time.Now())
	if i%2 == 1 {
		s.UpdateGoal(func(g *tools.Goal) {
			g.Status, g.Why, g.Tried = "blocked", "because "+text, "tried "+text
		})
	}
	m.sideAt, m.statusAt = time.Time{}, time.Time{}
	switch i % 6 {
	case 0:
		m.cmdGoal("status")
	case 3:
		g := s.GoalSnapshot()
		d.ev(agent.Event{Kind: agent.EvGoal, Summary: "met", Goal: g})
	}
}

// outputViewer opens the output viewer on the newest output, steps to an
// older one and back, pages down and closes it, drawing each.
func (d *driftRun) outputViewer() {
	m := d.m
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
	d.frame()
	for _, k := range []tea.KeyType{tea.KeyLeft, tea.KeyRight, tea.KeyPgDown, tea.KeyPgDown} {
		m.Update(tea.KeyMsg{Type: k})
		d.frame()
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	d.frame()
}

func (d *driftRun) report() string {
	kinds := make([]string, 0, len(d.found))
	for k := range d.found {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)
	var b strings.Builder
	for _, k := range kinds {
		fmt.Fprintf(&b, "\n  %s:", k)
		for _, w := range d.found[k] {
			b.WriteString("\n    " + w)
		}
	}
	return b.String()
}

// A long session, at the owner's window size and smaller ones, in a
// terminal that counts characters one by one (macOS Terminal, iTerm2) and
// in one that draws joined emoji as one: every frame lands exactly.
func TestScreenNeverDrifts(t *testing.T) {
	for _, c := range []struct {
		w, h          int
		compose, sync bool
	}{{203, 52, false, false}, {203, 52, true, false}, {203, 52, false, true}, {160, 45, false, false}, {80, 24, false, false}} {
		d := newDriftRun(t, c.w, c.h, c.compose, c.sync)
		d.session(2)
		if len(d.found) > 0 {
			t.Errorf("%dx%d (compose %v, sync %v), %d frames:%s", c.w, c.h, c.compose, c.sync, d.frames, d.report())
		}
		if c.sync && d.vt.syncs < d.frames/2 {
			t.Errorf("%dx%d: %d of %d frames in synchronised output", c.w, c.h, d.vt.syncs, d.frames)
		}
		if os.Getenv("KYRO_DRIFT_VERBOSE") != "" {
			t.Logf("%dx%d (compose %v, sync %v): %d frames, %d scrolls, %d synchronised", c.w, c.h, c.compose, c.sync, d.frames, d.vt.scrolls, d.vt.syncs)
		}
	}
}

// A window smaller than the layout needs still gets frames of exactly its
// size, its last rows: no row wider than the window and none past its
// bottom, as replies stream, a message waits and a box opens.
func TestTinyWindowFramesFit(t *testing.T) {
	for _, c := range []struct{ w, h int }{{19, 7}, {12, 5}, {30, 6}, {1, 1}, {203, 3}, {19, 52}, {203, 7}, {20, 8}} {
		d := newDriftRun(t, 203, 52, false, false)
		m := d.m
		m.running, m.agentTurn, m.started, m.turnStart = true, true, time.Now(), time.Now()
		m.setMode(permission.Full)
		d.frame()
		d.step = fmt.Sprintf("in %dx%d", c.w, c.h)
		d.resize(c.w, c.h)
		for i, text := range driftTexts[:6] {
			m.emit(func(w int) string { return renderUser("Next: "+text, w) })
			d.reply("Hello " + text + "\n\n- " + text + "\n")
			if i%2 == 0 {
				m.queued = []string{"after this: " + text}
			} else {
				m.queued = nil
			}
			d.frame()
		}
		m.Update(permMsg{req: agent.PermissionRequest{Tool: "run_shell_command", Summary: "rm -rf build/"}, reply: make(chan agent.PermissionAnswer, 1)})
		d.frame()
		m.perm = nil
		d.frame()
		d.resize(c.w+1, c.h+1)
		d.resize(c.w, c.h)
		if len(d.found) > 0 {
			t.Errorf("%dx%d, %d frames:%s", c.w, c.h, d.frames, d.report())
		}
	}
}

// fieldOff checks the settings field in the window's bottom area: every
// row from its top to its bottom has the box's left side in column 1 and
// its right side on the box's edge, and one row shows "› ", shown and the
// cursor after it.
func (d *driftRun) fieldOff(shown string) string {
	top, bottom := -1, -1
	for y := max(d.h-d.m.fv.footRows, 0); y < d.h; y++ {
		if len(d.vt.grid[y]) < 2 {
			continue
		}
		switch d.vt.grid[y][1].s {
		case "╭":
			if top < 0 {
				top = y
			}
		case "╰":
			bottom = y
		}
	}
	if top < 0 || bottom < top {
		return "no box in the bottom area"
	}
	rows := d.vt.screen()
	found := false
	for y := top + 1; y < bottom; y++ {
		if got := d.vt.grid[y][1].s; got != "│" {
			return fmt.Sprintf("row %d has %q in column 1, not the box's side: %q", y, got, strings.TrimRight(rows[y], " "))
		}
		found = found || strings.Contains(rows[y], "› "+shown+"█")
	}
	if row, what := d.vt.boxEdgesOff(top, bottom+1); what != "" {
		return fmt.Sprintf("row %d: %s: %q", row, what, strings.TrimRight(rows[row], " "))
	}
	if !found {
		return fmt.Sprintf("no row shows %q", "› "+shown+"█")
	}
	return ""
}

// A settings field draws what reaches it from outside as the screen
// measured it: a memory the model saved, a session's title (the first line
// of its first message) and what is pasted. A move back to the first
// column or a link with no end in them leaves the box whole, on the full
// window and on the classic screen, and what is saved is what was shown.
func TestSettingsFieldDrawsOutsideText(t *testing.T) {
	texts := []string{
		"Run the checks with npm test; its output starts \x1b[1Gwith a progress line",
		"See \x1b]8;;https://example.com/docs for the deploy steps",
		driftTexts[8], driftTexts[9], driftTexts[10], driftTexts[17],
	}
	flows := []struct {
		name  string
		open  func(t *testing.T, d *driftRun, text string)
		saved func(d *driftRun) string
	}{
		{"/memory, Change it", func(t *testing.T, d *driftRun, text string) {
			if _, err := d.m.o.Memory.Add(memstore.Note{Text: text, Kind: "note", Scope: memstore.Project, Project: d.m.o.MemProject}); err != nil {
				t.Fatal(err)
			}
			d.m.slash("/memory")
			for range 4 { // the note, under the four rows that add, search and switch
				d.m.Update(tea.KeyMsg{Type: tea.KeyDown})
			}
			d.m.Update(tea.KeyMsg{Type: tea.KeyEnter})
			d.m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // Change it
		}, func(d *driftRun) string { return driftNote(d) }},
		{"/resume, ctrl+r", func(t *testing.T, d *driftRun, text string) {
			l, err := session.New(d.m.o.SessionsDir)
			if err != nil {
				t.Fatal(err)
			}
			l.Message(provider.Message{Role: "user", Content: text})
			l.Close()
			d.m.cmdResume()
			d.m.Update(tea.KeyMsg{Type: tea.KeyCtrlR})
		}, func(d *driftRun) string { return session.List(d.m.o.SessionsDir)[0].Title }},
		{"pasted into a new memory", func(t *testing.T, d *driftRun, text string) {
			d.m.slash("/memory")
			d.m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // + Add a memory
			d.m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text), Paste: true})
		}, func(d *driftRun) string { return driftNote(d) }},
	}
	for _, f := range flows {
		for _, text := range texts {
			d := newDriftRun(t, 120, 40, false, false)
			d.m.o.SessionsDir = t.TempDir()
			d.step = fmt.Sprintf("%s, %q", f.name, firstCells(text, 24))
			d.frame()
			f.open(t, d, text)
			in := d.m.input
			if in == nil {
				t.Fatalf("%s: no field", d.step)
			}
			if in.text != drawableLine(in.text) {
				t.Errorf("%s: the field holds what it cannot draw: %q", d.step, in.text)
			}
			d.frame()
			if what := d.fieldOff(in.text); what != "" {
				t.Errorf("%s: %s", d.step, what)
			}
			if len(d.found) > 0 {
				t.Errorf("%s:%s", d.step, d.report())
			}
			d.m.full = false
			for i, l := range strings.Split(d.m.viewInput(), "\n") {
				if kind, what := strayIn(l); kind != "" {
					t.Errorf("%s, classic screen: row %d carries %s %s", d.step, i, kind, what)
				}
				if w := tea.CellWidth(l); w != d.w-1 {
					t.Errorf("%s, classic screen: row %d is %d cells, not %d: %q", d.step, i, w, d.w-1, ansi.Strip(l))
				}
			}
			d.m.full = true
			shown := strings.TrimSpace(in.text)
			d.m.Update(tea.KeyMsg{Type: tea.KeyEnter})
			if got := f.saved(d); got != shown {
				t.Errorf("%s: saved %q, the field showed %q", d.step, got, shown)
			}
		}
	}
}

// A layout wider than the window, the work view below 61 columns, the
// output viewer below 41 and the full screen below 20, is cut at the
// window's edge as a terminal cuts a line: the window shows each row of
// the layout up to its last column, rules and blank rows too, with no
// ellipsis it does not hold.
func TestNarrowLayoutsCutAtTheEdge(t *testing.T) {
	for _, c := range []struct {
		name string
		w, h int
		open func(t *testing.T, w, h int) *model
	}{
		{"the work view", 56, 22, func(t *testing.T, w, h int) *model {
			m := reviewScene(t, w, h)
			m.openWork()
			return m
		}},
		{"the output viewer", 36, 20, func(t *testing.T, w, h int) *model {
			m := fullModel(t, w, h)
			m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "edit_file", Summary: "notes/store.py", Display: "+2 −1",
				Diff: "@@ -40,4 +40,5 @@\n 40\tdef untag(path, n, word):\n-41\t    tags = load(path)[n]\n+41\t    tags = load(path).get(n, [])\n+42\t    tags.discard(word)\n 43\t    save(path, tags)"})
			m.View()
			m.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
			if m.work == nil || m.work.out == nil {
				t.Fatal("ctrl+o opens the output viewer")
			}
			return m
		}},
		{"the start screen", 18, 12, func(t *testing.T, w, h int) *model { return fullModel(t, w, h) }},
		{"the start screen", 12, 9, func(t *testing.T, w, h int) *model { return fullModel(t, w, h) }},
	} {
		d := newDriftRun(t, c.w, c.h, false, false)
		d.m = c.open(t, c.w, c.h)
		layout := strings.Split(d.m.view(), "\n")
		if len(layout) > c.h {
			layout = layout[len(layout)-c.h:]
		}
		if !slicesAny(layout, func(l string) bool { return tea.CellWidth(l) > c.w }) {
			t.Fatalf("%s at %dx%d: no row of the layout is wider than the window", c.name, c.w, c.h)
		}
		frame := fitFrame(strings.Join(layout, "\n"), c.w, c.h)
		d.f.Draw(frame)
		want, got := edgeCut(layout, c.w, c.h), d.vt.screen()
		for i := range want {
			if want[i] != got[i] {
				t.Errorf("%s at %dx%d, row %d:\n  layout: %q\n  window: %q", c.name, c.w, c.h, i, want[i], got[i])
			}
		}
	}
}

// edgeCut is what a window w wide shows of rows wider than it, each
// written on its own from its first column: the cells up to its edge, and
// a blank for a wide character the edge cuts in two.
func edgeCut(rows []string, w, h int) []string {
	wide := w
	for _, l := range rows {
		wide = max(wide, tea.CellWidth(l)+2)
	}
	t := newVT(wide, h)
	t.noWrap = true
	for i, l := range rows {
		fmt.Fprintf(t, "\x1b[%d;1H\x1b[2K", i+1)
		t.Write([]byte(keepText(l)))
	}
	out := make([]string, h)
	for y, row := range t.grid {
		var b strings.Builder
		for x, c := range row[:w] {
			switch {
			case c.cont:
			case c.s == "" || x == w-1 && x+1 < len(row) && row[x+1].cont:
				b.WriteByte(' ')
			default:
				b.WriteString(c.s)
			}
		}
		out[y] = b.String()
	}
	return out
}

// slicesAny reports whether any of ls is one ok holds for.
func slicesAny(ls []string, ok func(string) bool) bool {
	for _, l := range ls {
		if ok(l) {
			return true
		}
	}
	return false
}

// driftNote is the note a settings field saved: once whose it is was
// picked (a new note's question), the newest of this project's or yours.
func driftNote(d *driftRun) string {
	if d.m.pick != nil && strings.HasPrefix(d.m.pick.title, "Whose is it?") {
		d.m.pick.sel = 1 // this project's
		d.m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	}
	for _, sc := range []memstore.Scope{memstore.Project, memstore.User} {
		if notes := d.m.o.Memory.Notes(sc, d.m.o.MemProject); len(notes) > 0 {
			return notes[0].Text
		}
	}
	return ""
}
