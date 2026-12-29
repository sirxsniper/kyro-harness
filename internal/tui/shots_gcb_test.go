package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/snapshot"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Not a check: draws the conversation's flow, the output viewer and the
// work view into recordings, for screenshots (KYRO_SHOTS_CONVO=folder).
// Each frame is written as <scene>_<cols>x<rows>.ans.
func TestRenderConversationScreens(t *testing.T) {
	dir := os.Getenv("KYRO_SHOTS_CONVO")
	if dir == "" {
		t.Skip("set KYRO_SHOTS_CONVO")
	}
	lipgloss.SetColorProfile(termenv.TrueColor)
	lipgloss.SetHasDarkBackground(true)
	setTheme("kyro")
	frame := func(name string, m *model) {
		v := m.View()
		p := filepath.Join(dir, fmt.Sprintf("%s_%dx%d.ans", name, m.width, m.height))
		os.WriteFile(p, []byte("\x1b[H\x1b[2J"+strings.ReplaceAll(v, "\n", "\r\n")), 0o644)
	}
	scene := func(m *model) *model {
		m.o.Version = "v0.1.47"
		m.o.Root = "/home/sam/code/notes"
		m.git = gitState{branch: "main", dirty: 12}
		m.stats.CtxUsed, m.stats.CtxMax, m.stats.LastTPS, m.stats.CachePct = 54_300, 1_048_576, 256, 99
		m.sideAt = time.Time{}
		return m
	}

	// Mid-stream: the reply's live line and the turn's closing lines in
	// the conversation column, beside the sidebar.
	for _, sz := range [][2]int{{160, 45}, {120, 40}} {
		m := scene(fullModel(t, sz[0], sz[1]))
		m.emit(func(w int) string {
			return renderUser("Use a workflow: add tags to notes (tag, untag, list --tag).", w)
		})
		m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "verify", Summary: "2 checks given", Display: "2 checks passed",
			Output: "PASS  python3 -m unittest -q  (400ms)\nPASS  bash .kyro/checks/tags-smoke.sh  (800ms)\nAll checks passed."})
		m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "workflow", Summary: "advance", Display: "fix → final_checks"})
		m.streamFeed("Final checks: full suite, the workflow checks, and the new tag tests run explicitly:\n")
		m.streamFlush()
		m.turnStart, m.toolCount = time.Now().Add(-9*time.Minute-55*time.Second), 20
		m.onEvent(agent.Event{Kind: agent.EvTurnEnd, Evidence: []string{"python3 -m unittest -q (111 tests)", "bash .kyro/checks/tags-smoke.sh", "a tag-only test run"},
			Changed: []snapshot.Change{{Path: ".kyro/checks/tags-smoke.sh", Added: 109}, {Path: ".kyro/plans/notes-tags.md", Added: 112}, {Path: "notes/store.py", Added: 41, Removed: 6}, {Path: "notes/cli.py", Added: 58, Removed: 3}, {Path: "test_notes.py", Added: 112}}})
		m.running, m.started, m.turnStart = true, time.Now().Add(-18*time.Second), time.Now().Add(-18*time.Second)
		m.onEvent(agent.Event{Kind: agent.EvText, Text: "Review findings, all fixed: the duplicate-list untag removes-every-occurrence choice now has a mutation-checked test, --/--tag= leading-dash need, and the , /] display ambiguity (also added to plan Risks). Rejected: nothing. The critic tried argparse forms, 50k scale, 5 planted mutants and couldn't break it."})
		frame("midstream", m)
	}

	// A command at work: its last lines under its running line.
	{
		m := scene(fullModel(t, 160, 45))
		m.emit(func(w int) string { return renderUser("Run the whole suite and fix what fails.", w) })
		m.streamFeed("Running the suite first.\n")
		m.streamFlush()
		m.running, m.started, m.turnStart = true, time.Now().Add(-21*time.Second), time.Now().Add(-21*time.Second)
		m.onEvent(agent.Event{Kind: agent.EvToolStart, Tool: "run_shell_command", Summary: "go test ./..."})
		m.toolStart = time.Now().Add(-14 * time.Second)
		for _, l := range []string{"ok  \tgithub.com/sam/notes/store\t0.214s", "ok  \tgithub.com/sam/notes/cli\t1.032s", "--- FAIL: TestTagCommand (0.00s)"} {
			m.onEvent(agent.Event{Kind: agent.EvToolProgress, Tool: "run_shell_command", Text: l})
		}
		frame("progress", m)
	}

	// A turn's end: what changed, the checks failing, the time.
	{
		m := scene(fullModel(t, 160, 45))
		m.emit(func(w int) string { return renderUser("Add the untag command.", w) })
		m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "edit", Summary: "notes/cli.py", Display: "notes/cli.py · +12 -3", Diff: "+41     sub = commands.add_parser(\"untag\")\n+42     sub.add_argument(\"n\", type=int)\n-43     pass"})
		m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "verify", Summary: "the project's checks", Display: "1 check failed", IsError: true,
			Output: "FAIL  python3 -m unittest -q  (400ms)\nFAIL: test_untag_missing (test_notes.TestTags)\nAssertionError: 0 != 1"})
		m.streamFeed("The untag command is in, but test_untag_missing fails: untag on a note without the tag should exit 1.\n")
		m.streamFlush()
		m.turnStart, m.toolCount = time.Now().Add(-2*time.Minute-58*time.Second), 6
		m.onEvent(agent.Event{Kind: agent.EvTurnEnd, Unverified: true, ChecksFailed: true, Changed: []snapshot.Change{{Path: "notes/cli.py", Added: 12, Removed: 3}}})
		m.streamFeed("Said hello.\n")
		m.streamFlush()
		m.turnStart, m.toolCount = time.Now().Add(-4*time.Second), 0
		m.onEvent(agent.Event{Kind: agent.EvTurnEnd})
		frame("turnend", m)
	}

	// Phase dividers and Kyro's own note, with room around them.
	{
		_, m := endedJobModel(t)
		m.full, m.fv.follow = true, true
		m.hw = hwInfo{Host: "box", OS: "Linux", CPU: "AMD EPYC 9224", Threads: 12, CPUPct: 2, MemUsed: 9 << 30, MemTotal: 32 << 30}
		m.Update(teaSize(160, 45))
		scene(m)
		m.a.State().Workflow = &tools.Workflow{Goal: "Add tags to the notes CLI", Phase: "build", Started: time.Now().Add(-5 * time.Minute),
			PhaseStart: map[string]time.Time{"build": time.Now().Add(-2 * time.Minute)},
			PhaseEnd:   map[string]time.Time{}}
		m.emit(func(w int) string { return renderUser("Use a workflow: add tags to notes.", w) })
		m.emit(func(w int) string {
			return renderShown("Plan", "Revised plan in .kyro/plans/notes-tags.md, addressing all review findings: the commit-before order, a literal \"\" tag, numbering by the real list numbers, and the smoke script's scratch folder and trap.", w, false)
		})
		m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "workflow", Summary: "start", Display: "build · .kyro/plans/notes-tags.md"})
		m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "agent", Summary: "builder · Build step", Display: "agent 2 · background"})
		m.streamFeed("Builder (agent 2) is on it: store and cli tags, tests, README, until unittest and the tag smoke check pass.\n")
		m.streamFlush()
		m.turnStart, m.toolCount = time.Now().Add(-2*time.Minute-58*time.Second), 20
		m.onEvent(agent.Event{Kind: agent.EvTurnEnd, Unverified: true})
		m.wake()
		m.running = false
		m.streamFeed("Builder finished; let me run the checks myself before advancing.\n")
		m.streamFlush()
		frame("dividers", m)
	}

	// The output viewer on a long go test failure.
	for _, sz := range [][2]int{{160, 45}, {80, 24}} {
		m := scene(fullModel(t, sz[0], sz[1]))
		m.emit(func(w int) string { return renderUser("go test fails: fix it.", w) })
		m.onEvent(failingGoTest())
		m.onEvent(readCalc())
		m.View()
		m.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
		onAltScreen(m)
		frame("viewer", m)
		if sz[0] == 160 {
			m.Update(tea.KeyMsg{Type: tea.KeyEnd})
			frame("viewerend", m)
		}
	}

	// A failed build with one line on stdout and a long stderr, run by the
	// shell tool and read back whole: the viewer at its start and its end.
	if runtime.GOOS != "windows" {
		env := &tools.Env{Root: t.TempDir(), State: tools.NewState(), TmpDir: t.TempDir()}
		res := tools.RunShell{}.Run(context.Background(), env, map[string]any{
			"command": `echo "built notes (1 package)"; i=1; while [ $i -le 1500 ]; do echo "notes/store.py:$i: warning: unused variable 'tag'" >&2; i=$((i+1)); done; exit 2`,
		})
		long := tools.RunShell{}.Run(context.Background(), env, map[string]any{
			"command": `i=1; while [ $i -le 3000 ]; do printf 'ok  \tgithub.com/sam/notes/part%d\t0.01s\n' $i; i=$((i+1)); done`,
		})
		for _, sz := range [][2]int{{120, 40}, {160, 45}} {
			m := scene(fullModel(t, sz[0], sz[1]))
			m.emit(func(w int) string { return renderUser("Build it and fix the warnings.", w) })
			m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "go test ./...", Display: long.Display, Output: long.Content})
			m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "make", Display: res.Display, IsError: true, Output: res.Content})
			m.View()
			m.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
			onAltScreen(m)
			frame("zzfail", m)
			m.Update(tea.KeyMsg{Type: tea.KeyEnd})
			frame("zzfailend", m)
			m.Update(tea.KeyMsg{Type: tea.KeyLeft})
			m.Update(tea.KeyMsg{Type: tea.KeyEnd})
			frame("zzcappedend", m)
		}
	}

	// A plan file written with a long paragraph line: the viewer wraps
	// the changed lines on their bands.
	for _, sz := range [][2]int{{120, 40}, {160, 45}, {80, 24}} {
		m := scene(fullModel(t, sz[0], sz[1]))
		m.emit(func(w int) string { return renderUser("Write the plan for tags.", w) })
		para := "Each note keeps its tags in a sorted list; tag adds a word once, untag removes every copy of it, and list --tag shows only the notes that carry that tag, in the order they were written, so the numbers match what list prints."
		diff := "+1 # Tags for notes\n+2 \n+3 " + para + "\n+4 \n+5 ## Checks\n+6 - `python3 -m unittest -q`: the store and the commands, with " + strings.Repeat("the empty tag, a tag given twice, untag on a note without it, ", 2) + "and list --tag on an empty store"
		m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "write_file", Summary: ".kyro/plans/notes-tags.md", Display: "+6", Diff: diff, Output: "Created .kyro/plans/notes-tags.md (6 lines)."})
		m.View()
		m.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
		onAltScreen(m)
		frame("zzdiff", m)
	}

	// verify with a long failure, read whole from its file.
	{
		var out strings.Builder
		out.WriteString("Ran 111 tests in 0.214s\n\n")
		for i := 1; i <= 400; i++ {
			fmt.Fprintf(&out, "FAIL: test_tag_%03d (test_notes.TestTags)\nAssertionError: ['a'] != ['a', 'b']\n", i)
		}
		out.WriteString("\nFAILED (failures=400)\n")
		f := filepath.Join(t.TempDir(), "output-7.txt")
		os.WriteFile(f, []byte(out.String()), 0o600)
		c, _ := tools.Cap(out.String(), 6000)
		m := scene(fullModel(t, 120, 40))
		m.emit(func(w int) string { return renderUser("Check it.", w) })
		m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "verify", Summary: "the project's checks", Display: "0 of 1 check passed", IsError: true,
			Output: "FAIL  python3 -m unittest -q  (0.4s)\n" + strings.TrimSpace(c) + "\n[output cut; the whole output is in " + f + "]\n\nVerify failed. Fix the failures above, then run verify again."})
		m.View()
		m.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
		onAltScreen(m)
		m.Update(tea.KeyMsg{Type: tea.KeyEnd})
		frame("zzcheckend", m)
	}

	// The work view on the task list: c is not offered, and says what it
	// is for when pressed.
	{
		m := reportedModel(t, longReport(20))
		m.Update(teaSize(160, 45))
		m.Update(tea.KeyMsg{Type: tea.KeyTab})
		onAltScreen(m)
		frame("zzworktasks", m)
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
		frame("zzworktasksc", m)
		m.Update(tea.KeyMsg{Type: tea.KeyDown})
		frame("zzworkagent", m)
	}

	// The work view on a long critic report, scrolled part of the way.
	for _, sz := range [][2]int{{160, 45}, {80, 24}} {
		m := reportedModel(t, longReport(120))
		m.Update(teaSize(sz[0], sz[1]))
		m.Update(tea.KeyMsg{Type: tea.KeyTab})
		onAltScreen(m)
		m.Update(tea.KeyMsg{Type: tea.KeyDown})
		frame("work", m)
		m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
		m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
		frame("workdown", m)
	}

	// The work view on a job whose log is 3,000 lines: at its end, at its
	// top and half way down, read whole.
	if runtime.GOOS != "windows" {
		m := bgJobModel(t, `i=1; while [ $i -le 3000 ]; do echo "GET /api/notes/$i 200 OK in 3ms"; i=$((i+1)); done; sleep 1`)
		for _, sz := range [][2]int{{160, 45}, {80, 24}} {
			m.Update(teaSize(sz[0], sz[1]))
			m.Update(tea.KeyMsg{Type: tea.KeyTab})
			onAltScreen(m)
			frame("zzjobend", m)
			m.Update(tea.KeyMsg{Type: tea.KeyHome})
			frame("zzjobtop", m)
			for m.work.scroll < m.work.paneLen/2 {
				m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
				m.View()
			}
			frame("zzjobmid", m)
			old := copyText
			copyText = func(string) string { return "pbcopy" }
			m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
			copyText = old
			frame("zzjobcopied", m)
			pressEsc(m)
		}
	}

	// The work view on a job whose log holds a long JSON line: every row
	// of it dim, the ↳ rows too.
	if runtime.GOOS != "windows" {
		long := `{"level":"error","time":"2026-11-27T10:02:11Z","msg":"request failed","path":"/api/notes/17","status":500,` +
			`"error":"sql: no rows in result set","trace":"notes.Get -> store.Find -> db.QueryRow","request_id":"7f3a9c2e",` +
			`"user_agent":"Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36"}`
		m := bgJobModel(t, "echo '[vite] ready in 312 ms'; echo '"+long+"'; echo '[vite] page reload src/App.tsx'; echo '[vite] hmr update /src/notes.ts'")
		for _, sz := range [][2]int{{160, 45}, {120, 40}, {100, 30}, {80, 24}} {
			m.Update(teaSize(sz[0], sz[1]))
			m.Update(tea.KeyMsg{Type: tea.KeyTab})
			onAltScreen(m)
			frame("zzwrapjob", m)
			pressEsc(m)
		}
	}

	// A log line and an output of characters two cells wide, at widths
	// whose ↳ rows hold an odd number of cells: each row ends on a whole
	// character, none cut.
	if runtime.GOOS != "windows" {
		line := strings.Repeat("日志", 100) + "END"
		m := bgJobModel(t, "echo 'server starting'; echo '"+line+"'; echo ready")
		for _, sz := range [][2]int{{160, 45}, {80, 24}} {
			m.Update(teaSize(sz[0], sz[1]))
			m.Update(tea.KeyMsg{Type: tea.KeyTab})
			onAltScreen(m)
			frame("zzwidejob", m)
			pressEsc(m)
		}
	}

	// A job whose log is longer than the pane reads, at its top: the log's
	// file named whole, and the note that the earlier lines are in it.
	if runtime.GOOS != "windows" {
		m := bgJobModel(t, `seq 1 6000; sleep 1`)
		for _, sz := range [][2]int{{160, 45}, {120, 40}, {100, 30}, {80, 24}} {
			m.Update(teaSize(sz[0], sz[1]))
			m.Update(tea.KeyMsg{Type: tea.KeyTab})
			onAltScreen(m)
			m.View()
			m.Update(tea.KeyMsg{Type: tea.KeyHome})
			frame("zzcutpath", m)
			pressEsc(m)
		}
	}
	for _, width := range []int{81, 80} {
		m := scene(fullModel(t, width, 24))
		m.emit(func(w int) string { return renderUser("Show me the notes file.", w) })
		m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "cat notes.txt", Display: "exit 0 · 0.1s",
			Output: "exit_code: 0\nstdout:\n" + strings.Repeat("表", 80) + "END\n" + strings.Repeat("日志", 60) + "END"})
		m.View()
		m.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
		onAltScreen(m)
		frame("zzwideviewer", m)
	}

	// The work view's note after c: a copy sent to the terminal, then one
	// made.
	{
		m := reportedModel(t, longReport(20))
		m.Update(teaSize(160, 45))
		m.Update(tea.KeyMsg{Type: tea.KeyTab})
		onAltScreen(m)
		m.Update(tea.KeyMsg{Type: tea.KeyDown})
		old := copyText
		copyText = func(string) string { return "terminal" }
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
		frame("zzworksent", m)
		copyText = func(string) string { return "pbcopy" }
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
		frame("zzworkcopied", m)
		copyText = old
	}

	// The viewer's first row on a long command that failed, at every size.
	for _, sz := range [][2]int{{160, 45}, {120, 40}, {100, 30}, {80, 24}} {
		m := scene(fullModel(t, sz[0], sz[1]))
		m.emit(func(w int) string { return renderUser("Run the tag tests.", w) })
		e := failingGoTest()
		e.Summary = "go test ./... -run TestTagCommand -count=1"
		m.onEvent(e)
		m.View()
		m.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
		onAltScreen(m)
		frame("zzhead", m)
	}

	// verify on a check that prints Windows line ends and a progress line,
	// read whole from its file.
	{
		var raw strings.Builder
		raw.WriteString("collecting 10%\rcollecting 100%\r\n")
		for i := 1; i <= 400; i++ {
			fmt.Fprintf(&raw, "FAIL: test_tag_%03d (test_notes.TestTags)\r\nAssertionError: ['a'] != ['a', 'b']\r\n", i)
		}
		raw.WriteString("FAILED (failures=400)\r\n")
		f := filepath.Join(t.TempDir(), "output-8.txt")
		os.WriteFile(f, []byte(tools.TerminalText(raw.String())), 0o600)
		c, _ := tools.Cap(raw.String(), 6000)
		m := scene(fullModel(t, 120, 40))
		m.emit(func(w int) string { return renderUser("Check it on Windows.", w) })
		m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "verify", Summary: "the project's checks", Display: "0 of 1 check passed", IsError: true,
			Output: "FAIL  python -m pytest -q  (0.4s)\r\n" + strings.TrimSpace(c) + "\n[output cut; the whole output is in " + f + "]\n\nVerify failed. Fix the failures above, then run verify again."})
		m.View()
		m.Update(tea.KeyMsg{Type: tea.KeyCtrlO})
		onAltScreen(m)
		frame("zzcrlftop", m)
		for m.work.out.top < m.work.out.total/2 {
			m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
		}
		frame("zzcrlfmid", m)
	}

	// /search took the view to the third message, on the band, and then
	// to a reply.
	for _, sz := range [][2]int{{160, 45}, {80, 24}} {
		m := scene(exchangesModel(t))
		m.Update(teaSize(sz[0], sz[1]))
		m.View()
		m.cmdSearch("charlie")
		m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		frame("search", m)
		m.cmdSearch("looked 2")
		m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		frame("searchreply", m)
	}
}

// bgJobModel is a model whose agent ran command as a background job, which
// has ended.
func bgJobModel(t *testing.T, command string) *model {
	t.Helper()
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		text := "Started the job."
		if n == 0 {
			b, _ := json.Marshal(map[string]any{"command": command, "is_background": true})
			text = `<tool_call>{"name": "run_shell_command", "arguments": ` + string(b) + `}</tool_call>`
		}
		n++
		q, _ := json.Marshal(text)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\ndata: [DONE]\n\n", q)
	}))
	t.Cleanup(srv.Close)
	a := agent.New(agent.Config{
		Root: t.TempDir(), Main: agent.Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 100000}},
		Mode: permission.Full, TmpDir: t.TempDir(), MemDir: t.TempDir(), System: "s",
	}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.Update(teaSize(160, 45))
	if err := a.Run(context.Background(), "run it in the background"); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(20 * time.Second); len(a.Background()) > 0 && a.Background()[0].Running && time.Now().Before(deadline); {
		time.Sleep(50 * time.Millisecond)
	}
	return m
}
