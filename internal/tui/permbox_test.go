package tui

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// longScript is a command of n lines; line at (from 1) is special when
// given.
func longScript(n, at int, special string) string {
	lines := []string{"python3 - <<'PY'"}
	for i := 2; i < n; i++ {
		l := fmt.Sprintf("print('line %d')", i)
		if i == at {
			l = special
		}
		lines = append(lines, l)
	}
	return strings.Join(append(lines, "PY"), "\n")
}

func askPerm(m *model, req agent.PermissionRequest) chan agent.PermissionAnswer {
	reply := make(chan agent.PermissionAnswer, 1)
	m.Update(permMsg{req: req, reply: reply})
	return reply
}

func shellReq(cmd string) agent.PermissionRequest {
	return agent.PermissionRequest{Tool: "run_shell_command", Summary: cmd, Args: map[string]any{"command": cmd},
		Verdict: permission.Verdict{Decision: permission.AskUser, Category: permission.CatUnclear, Reason: "command is hard to read safely"}}
}

func boxKey(s string) tea.KeyMsg {
	switch s {
	case "pgdown":
		return tea.KeyMsg{Type: tea.KeyPgDown}
	case "pgup":
		return tea.KeyMsg{Type: tea.KeyPgUp}
	case "ctrl+o":
		return tea.KeyMsg{Type: tea.KeyCtrlO}
	case "end":
		return tea.KeyMsg{Type: tea.KeyEnd}
	case "shift+down":
		return tea.KeyMsg{Type: tea.KeyShiftDown}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

// A long script is cut to fit; ctrl+o shows all of it, a page at a time.
func TestPermissionBoxShowsEveryLineOnCtrlO(t *testing.T) {
	m := fullModel(t, 120, 40)
	askPerm(m, shellReq(longScript(40, 0, "")))
	v := ansi.Strip(m.View())
	if strings.Contains(v, "print('line 20')") || !strings.Contains(v, "ctrl+o shows all") || !strings.Contains(v, "ctrl+o all lines") {
		t.Fatalf("the script is cut, and says how to see it:\n%s", v)
	}
	m.Update(boxKey("ctrl+o"))
	m.View()
	m.Update(boxKey("pgdown"))
	v = ansi.Strip(m.View())
	if !strings.Contains(v, "print('line 20')") || !strings.Contains(v, "of 40 · pgup/pgdn · ctrl+o fewer") {
		t.Fatalf("line 20 after ctrl+o and pgdn:\n%s", v)
	}
	if m.perm == nil || !m.fv.follow {
		t.Fatal("pgdn moved the box's lines, not the conversation, and the box stays")
	}
	m.Update(boxKey("end"))
	if v = ansi.Strip(m.View()); !strings.Contains(v, "PY") || !strings.Contains(v, "of 40") {
		t.Fatalf("end shows the last line:\n%s", v)
	}
	m.Update(boxKey("ctrl+o"))
	if v = ansi.Strip(m.View()); strings.Contains(v, "ctrl+o fewer") || !strings.Contains(v, "ctrl+o shows all") {
		t.Fatalf("ctrl+o again shows the cut view:\n%s", v)
	}
	m.Update(boxKey("1"))
	if m.perm != nil {
		t.Fatal("the answer keys work after the full view")
	}
}

// The line that makes it ask stays in sight while the script is cut, with
// the mark, and the reason row names it.
func TestPermissionBoxKeepsTheAskingLine(t *testing.T) {
	for _, sz := range [][2]int{{160, 45}, {100, 30}, {80, 24}} {
		m := fullModel(t, sz[0], sz[1])
		req := shellReq(longScript(40, 20, "rm -f /tmp/o.txt /tmp/e.txt"))
		req.Verdict = permission.Verdict{Decision: permission.AskUser, Category: permission.CatDelete, Reason: "deletes files", Detail: "rm -f /tmp/o.txt /tmp/e.txt"}
		askPerm(m, req)
		v := ansi.Strip(m.View())
		if !strings.Contains(v, "▸ rm -f /tmp/o.txt") || !strings.Contains(v, "ctrl+o shows all") {
			t.Fatalf("%dx%d: line 20 stays, marked, while cut:\n%s", sz[0], sz[1], v)
		}
		if !strings.Contains(v, "Why it asks   deletes files · rm -f /tmp/o.txt") {
			t.Fatalf("%dx%d: the reason row names the part that asks:\n%s", sz[0], sz[1], v)
		}
	}
}

func TestPermissionReasonRowNamesTheDetail(t *testing.T) {
	m := fullModel(t, 120, 40)
	req := shellReq("make clean && rm -f x")
	req.Verdict = permission.Verdict{Decision: permission.AskUser, Category: permission.CatDelete, Reason: "deletes files", Detail: "rm -f x"}
	askPerm(m, req)
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "Why it asks   deletes files · rm -f x") || !strings.Contains(v, "▸ make clean && rm -f x") {
		t.Fatalf("the reason row holds the detail:\n%s", v)
	}
	m.Update(boxKey("1"))
	req.Args = map[string]any{"command": "rm -f x"}
	askPerm(m, req)
	if v = ansi.Strip(m.View()); strings.Contains(v, "deletes files ·") {
		t.Fatalf("a detail that is the whole command is not said twice:\n%s", v)
	}
}

// A workflow start lists the goal and every check, as the checker judged
// them; try_checks says where they run.
func TestPermissionBoxListsTheChecks(t *testing.T) {
	m := fullModel(t, 160, 45)
	checks := []any{"python3 -m unittest -q", "sh .kyro/checks/tags.sh", `rm -f "$NOTES_FILE" && python3 notes.py list`, "ruff check .", "python3 -m notes tag 1 work"}
	askPerm(m, agent.PermissionRequest{Tool: "workflow", Summary: "start Add tags", Sub: "builder",
		Args:    map[string]any{"action": "start", "goal": "Add tags to notes: tag, untag and list --tag", "plan_file": ".kyro/plans/notes-tags.md", "checks": checks},
		Verdict: permission.Verdict{Decision: permission.AskUser, Category: permission.CatDelete, Reason: "deletes files", Detail: `rm -f "$NOTES_FILE"`}})
	v := ansi.Strip(m.View())
	for _, want := range []string{"Kyro wants to run these checks (for the builder)", "goal  Add tags to notes: tag, untag and list --tag",
		"1  python3 -m unittest -q", "2  sh .kyro/checks/tags.sh", `▸ 3  rm -f "$NOTES_FILE" && python3 notes.py list`, "4  ruff check .", "5  python3 -m notes tag 1 work",
		`Why it asks   deletes files · rm -f "$NOTES_FILE"`} {
		if !strings.Contains(v, want) {
			t.Fatalf("missing %q:\n%s", want, v)
		}
	}
	m.Update(boxKey("1"))
	askPerm(m, agent.PermissionRequest{Tool: "try_checks", Summary: "3 checks given", Args: map[string]any{"where": "head", "checks": []any{"go test ./..."}},
		Verdict: permission.Verdict{Decision: permission.AskUser, Category: permission.CatShell, Reason: "runs a command"}})
	if v = ansi.Strip(m.View()); !strings.Contains(v, "Kyro wants to run these checks in the clean copy of the last commit") || !strings.Contains(v, "1  go test ./...") {
		t.Fatalf("try_checks says where:\n%s", v)
	}
}

// An edit box shows the change with line numbers under a title that names
// the file and the counts, with no inner box, and never writes the file.
func TestPermissionBoxPreviewsAnEdit(t *testing.T) {
	m := fullModel(t, 120, 40)
	p := filepath.Join(m.o.Root, "notes", "cli.py")
	os.MkdirAll(filepath.Dir(p), 0o755)
	os.WriteFile(p, []byte("import sys\n\ndef main():\n    print('hi')\n    return 0\n"), 0o644)
	before, _ := os.ReadFile(p)
	askPerm(m, agent.PermissionRequest{Tool: "edit", Summary: "notes/cli.py", Args: map[string]any{"file_path": "notes/cli.py", "old_string": "print('hi')", "new_string": "print('hello')"},
		Verdict: permission.Verdict{Decision: permission.AskUser, Category: permission.CatEdit, Reason: "edits files", Detail: p}})
	v := ansi.Strip(m.View())
	for _, want := range []string{"Kyro wants to change notes/cli.py · +1 −1", "4 −     print('hi')", "4 +     print('hello')", "3   def main():", "Why it asks   edits files"} {
		if !strings.Contains(v, want) {
			t.Fatalf("missing %q:\n%s", want, v)
		}
	}
	if strings.Contains(v, "edits files ·") {
		t.Fatalf("a detail that is only the file's path is not said again:\n%s", v)
	}
	if strings.Contains(v, "│ notes/cli.py") {
		t.Fatalf("the path is in the title, not in a box of its own:\n%s", v)
	}
	if after, _ := os.ReadFile(p); sha256.Sum256(after) != sha256.Sum256(before) {
		t.Fatal("showing the box changed the file")
	}
	m.Update(boxKey("1"))
	askPerm(m, agent.PermissionRequest{Tool: "write_file", Summary: "notes/x.py", Args: map[string]any{"file_path": "notes/x.py", "content": strings.Repeat("x = 1\n", 40)},
		Verdict: permission.Verdict{Decision: permission.AskUser, Category: permission.CatEdit, Reason: "edits files"}})
	if v = ansi.Strip(m.View()); !strings.Contains(v, "Kyro wants to create notes/x.py · 40 lines") {
		t.Fatalf("a new file says how long it is:\n%s", v)
	}
	m.Update(boxKey("1"))
	askPerm(m, agent.PermissionRequest{Tool: "write_file", Summary: "notes/cli.py", Args: map[string]any{"file_path": "notes/cli.py", "content": "print('new')\n"},
		Verdict: permission.Verdict{Decision: permission.AskUser, Category: permission.CatEdit, Reason: "edits files"}})
	if v = ansi.Strip(m.View()); !strings.Contains(v, "Kyro wants to replace notes/cli.py · +1 −5") {
		t.Fatalf("a write over a file replaces it:\n%s", v)
	}
	m.Update(boxKey("1"))
	askPerm(m, agent.PermissionRequest{Tool: "edit", Summary: "notes/cli.py", Args: map[string]any{"file_path": "notes/cli.py", "old_string": "not there", "new_string": "x"},
		Verdict: permission.Verdict{Decision: permission.AskUser, Category: permission.CatEdit, Reason: "edits files"}})
	if v = ansi.Strip(m.View()); !strings.Contains(v, "Kyro wants to change notes/cli.py") || strings.Contains(v, "notes/cli.py ·") || !strings.Contains(v, "− not there") {
		t.Fatalf("an edit that cannot be worked out shows what it gives:\n%s", v)
	}
}

// boxTopShows reports whether the box holding title has its top border on
// screen above it.
func boxTopShows(v, title string) bool {
	rows := strings.Split(v, "\n")
	for i, row := range rows {
		if !strings.Contains(row, title) {
			continue
		}
		for j := i - 1; j >= 0; j-- {
			r := strings.TrimLeft(rows[j], " ")
			if strings.HasPrefix(r, "╭") {
				return true
			}
			if !strings.HasPrefix(r, "│") {
				return false
			}
		}
		return false
	}
	return false
}

// In short windows the box keeps its title and the command's first line on
// screen, and the frame fills the window exactly, in the full view too. At
// 80x18 the box has room for three rows of the preview; at 80x17, and at
// 100x18, where the status bar takes two rows, it has not.
func TestPermissionBoxFitsShortWindows(t *testing.T) {
	for _, c := range []struct {
		w, h    int
		compact bool
	}{{80, 24, false}, {100, 30, false}, {80, 18, false}, {80, 17, true}, {100, 18, true}, {100, 16, true}, {100, 12, true}, {120, 40, false}} {
		sz, compact := [2]int{c.w, c.h}, c.compact
		m := fullModel(t, sz[0], sz[1])
		for i := range 60 {
			m.emit(static(fmt.Sprintf("  conversation line %d", i)))
		}
		askPerm(m, shellReq(longScript(30, 0, "")))
		lines := strings.Split(m.View(), "\n")
		if len(lines) != sz[1] {
			t.Fatalf("%dx%d: %d rows", sz[0], sz[1], len(lines))
		}
		v := ansi.Strip(strings.Join(lines, "\n"))
		if !strings.Contains(v, "Kyro wants to run this command") || !strings.Contains(v, "1  Yes, run it") || !strings.Contains(v, "esc decline") || !boxTopShows(v, "Kyro wants to run this command") {
			t.Fatalf("%dx%d: the box's top, the title and the choices show:\n%s", sz[0], sz[1], v)
		}
		if !compact && !strings.Contains(v, "python3 - <<'PY'") {
			t.Fatalf("%dx%d: the command's first line shows:\n%s", sz[0], sz[1], v)
		}
		if compact != strings.Contains(v, "… ctrl+o shows the change") {
			t.Fatalf("%dx%d: only a window too short for the preview says how to see it:\n%s", sz[0], sz[1], v)
		}

		// ctrl+o pages through the command in the room the box has: the
		// title, the choices and the hint stay on screen.
		m.Update(boxKey("ctrl+o"))
		for _, step := range []string{"", "pgdown"} {
			if step != "" {
				m.Update(boxKey(step))
			}
			lines = strings.Split(m.View(), "\n")
			if len(lines) != sz[1] {
				t.Fatalf("%dx%d full view after %q: %d rows", sz[0], sz[1], step, len(lines))
			}
			v = ansi.Strip(strings.Join(lines, "\n"))
			for _, want := range []string{"Kyro wants to run this command", "of 30 · pgup/pgdn · ctrl+o fewer", "1  Yes, run it", "esc decline"} {
				if !strings.Contains(v, want) {
					t.Fatalf("%dx%d full view after %q: missing %q:\n%s", sz[0], sz[1], step, want, v)
				}
			}
			if !boxTopShows(v, "Kyro wants to run this command") {
				t.Fatalf("%dx%d full view after %q: the box's top border is on screen:\n%s", sz[0], sz[1], step, v)
			}
			from, _, _, _ := shownLines(keysRow(v))
			if step == "" && (!strings.Contains(v, "python3 - <<'PY'") || from != 1) || step == "pgdown" && from <= 1 {
				t.Fatalf("%dx%d full view after %q: the window starts at the top, then moves:\n%s", sz[0], sz[1], step, v)
			}
		}
	}
}

// A gap of one row is no saving: the row itself shows instead of a row
// saying it is hidden.
func TestPermissionBoxShowsALoneHiddenLine(t *testing.T) {
	m := fullModel(t, 160, 45)
	req := shellReq(longScript(40, 17, "rm -rf build"))
	req.Verdict = permission.Verdict{Decision: permission.AskUser, Category: permission.CatDelete, Reason: "deletes files", Detail: "rm -rf build"}
	askPerm(m, req)
	v := ansi.Strip(m.View())
	if strings.Contains(v, "… 1 more line ·") || !strings.Contains(v, "print('line 15')") || !strings.Contains(v, "▸ rm -rf build") || !strings.Contains(v, "ctrl+o shows all") {
		t.Fatalf("line 15 shows in place of a row that hides it:\n%s", v)
	}

	rows := make([]string, 40)
	for i := range rows {
		rows[i] = fmt.Sprintf("row %d", i)
	}
	for room := 3; room < len(rows); room++ {
		for mark := -1; mark < len(rows); mark++ {
			out := cutRows(rows, room, mark, 80)
			if len(out) > room {
				t.Fatalf("room %d, mark %d: %d rows", room, mark, len(out))
			}
			joined := ansi.Strip(strings.Join(out, "\n"))
			if strings.Contains(joined, "… 1 more line ·") {
				t.Fatalf("room %d, mark %d: a gap of one row:\n%s", room, mark, joined)
			}
			if mark < 0 && !strings.Contains(joined, "row 0\n") || mark >= 0 && !strings.Contains(joined+"\n", rows[mark]+"\n") {
				t.Fatalf("room %d, mark %d: the first row, or the marked one, stays:\n%s", room, mark, joined)
			}
		}
	}
}

// The conversation behind a box scrolls with PgUp; the box stays open.
func TestPgUpScrollsBehindAnOpenBox(t *testing.T) {
	m := fullModel(t, 120, 40)
	for i := range 120 {
		m.emit(static(fmt.Sprintf("  conversation line %d", i)))
	}
	m.View() // the screen is drawn all the time; the box's hint reads the last frame
	reply := make(chan string, 1)
	m.Update(askMsg{q: tools.Question{Text: "Which way?", Options: []string{"A", "B"}, Recommended: 0}, reply: reply})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "pgup scrolls") {
		t.Fatalf("the hint says the conversation scrolls:\n%s", v)
	}
	m.Update(boxKey("pgup"))
	if m.fv.follow || m.ask == nil {
		t.Fatalf("PgUp scrolls the conversation and leaves the box: follow=%v ask=%v", m.fv.follow, m.ask != nil)
	}
	m.Update(boxKey("shift+down"))
	if m.ask == nil {
		t.Fatal("the box stays open")
	}
	m.Update(boxKey("1"))
	if got := <-reply; got != "A" {
		t.Fatalf("the box still answers: %q", got)
	}

	askPerm(m, shellReq("git push"))
	m.scrollEnd()
	m.View()
	m.Update(boxKey("pgup"))
	if m.fv.follow || m.perm == nil {
		t.Fatal("PgUp scrolls behind a permission box too")
	}
}

// Esc on the plan approval sends the plan back, and the hint says so; on
// the checks it keeps them, and on a goal's criteria it leaves them
// unagreed.
func TestAskHintSaysWhatEscDoes(t *testing.T) {
	m := fullModel(t, 120, 40)
	for header, want := range map[string]string{"Plan": "esc sends it back unanswered", "Checks": "esc keeps them", "Goal": "esc leaves them unagreed", "Workflow": "esc skip"} {
		reply := make(chan string, 1)
		m.Update(askMsg{q: tools.Question{Header: header, Text: "Approve?", Options: []string{"Approve", "Change it"}, Recommended: 0}, reply: reply})
		if v := ansi.Strip(m.View()); !strings.Contains(v, want) {
			t.Fatalf("%s: the hint says %q:\n%s", header, want, v)
		}
		m.Update(boxKey("1"))
		<-reply
	}
}

// A question taller than the window gives each choice's meaning one row.
func TestAskBoxFitsAShortWindow(t *testing.T) {
	m := fullModel(t, 80, 24)
	long := strings.Repeat("this choice means a great deal and takes many words to say ", 4)
	reply := make(chan string, 1)
	m.Update(askMsg{q: tools.Question{Text: "Which way?", Options: []string{"A", "B", "C"}, Details: []string{long, long, long}, Recommended: 0}, reply: reply})
	box := m.viewAsk()
	if h := strings.Count(box, "\n") + 1; h > 24-3 {
		t.Fatalf("the box is %d rows in a 24-row window:\n%s", h, ansi.Strip(box))
	}
	if !strings.Contains(ansi.Strip(box), "3  C") {
		t.Fatalf("every choice shows:\n%s", ansi.Strip(box))
	}
}

// A question the check words itself (a stop of a program Kyro did not
// start, a run as another user) is shown whole in the reason row, wrapped
// in a narrow window, and the box offers no "don't ask again".
func TestPermissionBoxShowsTheChecksQuestion(t *testing.T) {
	q := "Stop ssh.exe (PID 812), which Kyro did not start? It belongs to another program."
	for _, sz := range [][2]int{{160, 45}, {80, 24}} {
		m := fullModel(t, sz[0], sz[1])
		req := shellReq("taskkill /PID 812 /F")
		req.Verdict = permission.Verdict{Decision: permission.AskUser, Category: permission.CatOtherStop, Reason: "stops a program Kyro did not start: asked every time", Detail: "taskkill /PID 812 /F", Ask: q}
		askPerm(m, req)
		v := ansi.Strip(m.View())
		var rows []string
		for _, l := range strings.Split(v, "\n") {
			rows = append(rows, strings.Trim(l, "│ "))
		}
		if all := normSpace(strings.Join(rows, " ")); !strings.Contains(all, "Why it asks "+q) {
			t.Fatalf("%dx%d: the whole question:\n%s", sz[0], sz[1], v)
		}
		if strings.Contains(v, "don't ask again") {
			t.Fatalf("%dx%d: asked every time:\n%s", sz[0], sz[1], v)
		}
	}
}
