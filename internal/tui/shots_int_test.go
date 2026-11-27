package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// qwenModel is a full window on a model with a context of a million tokens
// and its reasoning set for this session only.
func qwenModel(t *testing.T, w, h int) *model {
	c := provider.New("http://127.0.0.1:1", "")
	a := agent.New(agent.Config{Root: t.TempDir(), Effort: "xhigh", Main: agent.Model{Provider: "local", Client: c,
		Info: provider.ModelInfo{ID: "qwen3.8-35b-a3b", Context: 1 << 20, DefaultEffort: "medium", EffortLevels: []string{"low", "medium", "high", "xhigh"}}}}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}, MemDir: t.TempDir()})
	m.full = true
	m.fv.follow = true
	m.hw = hwInfo{Host: "box", OS: "Linux", CPU: "AMD Ryzen 9 7950X", Threads: 32, CPUPct: 23, MemUsed: 14 << 30, MemTotal: 64 << 30, GPU: "RTX 4090", GPUMemUsed: 3 << 30, GPUMemTotal: 24 << 30, GPUPct: 7}
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	m.o.Version = "v0.1.47"
	m.o.Root = "/home/sam/code/notes"
	m.git = gitState{branch: "main", dirty: 3}
	m.stats.Model = "qwen3.8-35b-a3b"
	m.stats.CtxUsed, m.stats.CtxMax, m.stats.LastTPS, m.stats.PrefillTPS, m.stats.CachePct = 22_000, 1<<20, 313.4, 8_800, 99
	m.sideAt, m.fv.headAt = time.Time{}, time.Time{}
	m.dirty()
	return m
}

// Not checks: scenes of the release's last fixes (a timed-out check, the
// tool rows' columns and colours, the status bar under the header and with
// no model, the work view, /help and the menu, settings, the permission
// boxes and the goodbye line), drawn into recordings for screenshots
// (KYRO_SHOTS_INT=dir). Each writes name.log and name.size.
func TestShotsIntegration(t *testing.T) {
	dir := os.Getenv("KYRO_SHOTS_INT")
	if dir == "" {
		t.Skip("set KYRO_SHOTS_INT")
	}
	t.Setenv("KYRO_SHOTS_FIT", dir)
	fitShotDir(t)
	for _, sz := range fitSizes {
		w, h := sz[0], sz[1]
		name := func(s string) string { return fmt.Sprintf("%s_%dx%d", s, w, h) }

		// The conversation: tool rows, a check that timed out, and an agent
		// at work under a finished one.
		m := qwenModel(t, w, h)
		m.emit(func(w int) string { return renderUser("Run the checks and fix what fails.", w) })
		ev := func(e agent.Event) { m.onEvent(e) }
		ev(agent.Event{Kind: agent.EvToolEnd, Tool: "read_file", Summary: "notes/store.py", Display: "notes/store.py · 109 lines"})
		ev(agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "python3 -m unittest -q", Display: "exit 0 · 0.0s"})
		ev(agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: "python3 -m notes tag 1 work", Display: "exit 1 · 0.4s", IsError: true,
			Output: "Traceback (most recent call last):\n  File \"notes/cli.py\", line 41, in tag\nKeyError: 'tags'"})
		ev(agent.Event{Kind: agent.EvToolEnd, Tool: "verify", Summary: "the project's checks", Display: "1 of 2 checks passed", IsError: true,
			Output: "PASS  python3 -m unittest -q  (0.4s)\nFAIL  sh .kyro/checks/tags.sh  (stopped after 10m: timeout)\n\nVerify failed. Fix the failures above, then run verify again."})
		ev(agent.Event{Kind: agent.EvToolEnd, Tool: "agent", Summary: "explorer · Find where tags are parsed", Display: "reported · 4 tool calls"})
		m.running, m.started, m.turnStart = true, time.Now().Add(-12*time.Second), time.Now().Add(-12*time.Second)
		ev(agent.Event{Kind: agent.EvToolStart, Tool: "agent", Summary: "explorer · Find every caller of parse_tags"})
		shotWrite(t, dir, name("convo"), m)

		// The same window idle: the header and the status bar.
		m = qwenModel(t, w, h)
		shotWrite(t, dir, name("welcome"), m)

		// No model, then connecting.
		a := agent.New(agent.Config{Root: t.TempDir()}, NewBridge())
		m = newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}, MemDir: t.TempDir()})
		m.full, m.fv.follow = true, true
		m.Update(tea.WindowSizeMsg{Width: w, Height: h})
		m.o.Version, m.o.Root, m.o.ConnectName = "v0.1.47", "/home/sam/code/notes", "local"
		m.stats.CtxMax = 262_144
		m.dirty()
		shotWrite(t, dir, name("nomodel"), m)
		m.connecting = true
		m.fv.headAt = time.Time{}
		m.dirty()
		shotWrite(t, dir, name("connecting"), m)

		// The work view on an agent's report.
		m = reportedModel(t, "Tags are parsed in notes/cli.py, in parse_tags, which splits on commas and drops the empty words before it sorts them.\n\n## Where\n\n- notes/cli.py: parse_tags\n- notes/store.py: load and save\n\nLast line of the report.")
		m.Update(teaSize(w, h))
		m.Update(tea.KeyMsg{Type: tea.KeyTab})
		m.Update(tea.KeyMsg{Type: tea.KeyDown})
		shotWrite(t, dir, name("work"), m)

		// The work view on a workflow in its review step.
		m = qwenModel(t, w, h)
		now := time.Now()
		m.a.State().Workflow = &tools.Workflow{Goal: "Add tags to notes: tag, untag and list --tag, stored with each note", Phase: "review", Started: now.Add(-9 * time.Minute),
			PhaseStart: map[string]time.Time{"plan": now.Add(-9 * time.Minute), "build": now.Add(-5*time.Minute - 47*time.Second), "review": now.Add(-110 * time.Second)},
			PhaseEnd:   map[string]time.Time{"plan": now.Add(-5*time.Minute - 47*time.Second), "build": now.Add(-110 * time.Second)},
			Results:    map[string]string{"plan": "plan approved: 6 changes, 9 checks"}}
		m.fr.runs = func() []agent.Run {
			return []agent.Run{
				{ID: 1, Role: "builder", Task: "Build step", Phase: "build", State: "finished", Started: now.Add(-5 * time.Minute), Ended: now.Add(-2 * time.Minute), Tokens: 336_400},
				{ID: 2, Role: "reviewer", Task: "Review the change", Phase: "review", State: "running", Started: now.Add(-100 * time.Second), Tokens: 41_000, Activity: "Read notes/cli.py"},
			}
		}
		m.Update(tea.KeyMsg{Type: tea.KeyTab})
		shotWrite(t, dir, name("workwf"), m)

		// /help: its top, with the keys, then its end; the menu.
		m = qwenModel(t, w, h)
		m.slash("/help")
		m.View()
		m.fv.follow, m.fv.top = false, 0
		shotWrite(t, dir, name("help"), m)
		m.fv.follow = true
		shotWrite(t, dir, name("helpend"), m)
		m = qwenModel(t, w, h)
		m.ta.SetValue("/")
		shotWrite(t, dir, name("menu"), m)
		m.ta.SetValue("/te")
		shotWrite(t, dir, name("menute"), m)

		// Settings, with this session's effort and no vision model saved.
		m = qwenModel(t, w, h)
		m.cmdConfig()
		shotWrite(t, dir, name("settings"), m)

		// A write over a file with Windows line ends, and try_checks with no
		// variants written as null.
		m = qwenModel(t, w, h)
		root := t.TempDir()
		m.o.Root = root
		var lines []string
		for i := 1; i <= 40; i++ {
			lines = append(lines, fmt.Sprintf("line %d of the notes", i))
		}
		os.WriteFile(filepath.Join(root, "notes.txt"), []byte(strings.Join(lines, "\r\n")+"\r\n"), 0o644)
		lines[5] = "line six of the notes"
		askPerm(m, agent.PermissionRequest{Tool: "write_file", Summary: "notes.txt", Args: map[string]any{"file_path": "notes.txt", "content": strings.Join(lines, "\n") + "\n"},
			Verdict: permission.Verdict{Decision: permission.AskUser, Category: permission.CatEdit, Reason: "edits files", Detail: filepath.Join(root, "notes.txt")}})
		shotWrite(t, dir, name("permwrite"), m)
		m = qwenModel(t, w, h)
		askPerm(m, agent.PermissionRequest{Tool: "try_checks", Summary: "1 check given", Args: map[string]any{"checks": []any{"rm -f notes/x.py"}, "variants": "null"},
			Verdict: permission.Verdict{Decision: permission.AskUser, Category: permission.CatDelete, Reason: "deletes files", Detail: "rm -f notes/x.py"}})
		shotWrite(t, dir, name("permtry"), m)
	}

	// The goodbye line at several widths, one under the other.
	var rows []string
	for _, w := range []int{200, 160, 120, 100, 80} {
		rows = append(rows, goodbye(goodbyeModel(t, w)))
	}
	os.WriteFile(filepath.Join(dir, "goodbye_200x6.log"), []byte("\x1b[H\x1b[2J"+strings.Join(rows, "\r\n")), 0o644)
	os.WriteFile(filepath.Join(dir, "goodbye_200x6.size"), []byte("200 6"), 0o644)
}
