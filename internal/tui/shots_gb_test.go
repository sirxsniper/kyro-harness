package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/snapshot"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Not a check: draws the boxes and pickers into recordings for screenshots
// (KYRO_RENDER_BOXES=folder), one file per scene and size.
func TestRenderBoxScenes(t *testing.T) {
	dir := os.Getenv("KYRO_RENDER_BOXES")
	if dir == "" {
		t.Skip("set KYRO_RENDER_BOXES")
	}
	t.Setenv("KYRO_HOME", t.TempDir())
	keepColours(t)
	lipgloss.SetColorProfile(termenv.TrueColor)
	lipgloss.SetHasDarkBackground(true)
	setTheme("kyro")
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "notes"), 0o755)
	os.WriteFile(filepath.Join(root, "notes", "cli.py"), []byte(sampleCLI), 0o644)

	scene := func(name string, w, h int, setup func(m *model)) {
		m := fullModel(t, w, h)
		m.o.Version = "v0.1.47"
		m.o.Root = root
		m.git = gitState{branch: "main", dirty: 3}
		m.addChanges([]snapshot.Change{{Path: "notes/store.py", Added: 41, Removed: 6}, {Path: "notes/cli.py", Added: 58, Removed: 3}})
		m.stats.CtxUsed, m.stats.CtxMax, m.stats.LastTPS, m.stats.CachePct = 48_300, 1_048_576, 318, 96
		m.emit(func(w int) string { return renderUser("Add tags to notes: tag, untag and list --tag.", w) })
		m.emit(static("  ◆ I will read the store and the CLI first, then change both."))
		m.emit(static(""))
		for i := range 4 {
			m.emit(static("  ▸ Read        notes/store.py · 96 lines"))
			m.emit(static("  ▸ Edit        notes/store.py · +41 −6"))
			m.emit(static(fmt.Sprintf("  ▸ Shell       python3 -m unittest -q · exit 0 · 0.%ds", i+3)))
		}
		setup(m)
		m.sideAt = time.Time{}
		m.View() // the box's hints read the frame before
		v := m.View()
		os.WriteFile(filepath.Join(dir, fmt.Sprintf("%s-%dx%d.log", name, w, h)), []byte("\x1b[H\x1b[2J"+strings.ReplaceAll(v, "\n", "\r\n")), 0o644)
	}
	script := func(m *model, rm bool) {
		req := agent.PermissionRequest{Tool: "run_shell_command", Sub: "critic", Remember: "these exact commands",
			Verdict: permission.Verdict{Decision: permission.AskUser, Category: permission.CatUnclear, Reason: "command is hard to read safely"}}
		special := ""
		if rm {
			special = "import shutil; shutil.rmtree('/home/sam/code/other')"
			req.Verdict = permission.Verdict{Decision: permission.AskUser, Category: permission.CatDelete, Reason: "deletes files", Detail: special}
		}
		req.Args = map[string]any{"command": longScript(40, 20, special)}
		req.Summary = "python3 - <<'PY'"
		askPerm(m, req)
	}
	for _, sz := range [][2]int{{160, 45}, {120, 40}, {100, 30}, {80, 24}} {
		w, h := sz[0], sz[1]
		scene("perm-cut", w, h, func(m *model) { script(m, true) })
		scene("perm-full", w, h, func(m *model) {
			script(m, true)
			m.View()
			m.Update(boxKey("ctrl+o"))
			m.View()
			m.Update(boxKey("pgdown"))
		})
		scene("perm-checks", w, h, func(m *model) {
			askPerm(m, agent.PermissionRequest{Tool: "workflow", Summary: "start Add tags to notes",
				Args: map[string]any{"action": "start", "goal": "Add tags to notes: tag, untag and list --tag, stored with each note", "plan_file": ".kyro/plans/notes-tags.md",
					"checks": []any{"python3 -m unittest -q", "sh .kyro/checks/tags.sh", `NOTES_FILE=$(mktemp) && python3 -m notes add "buy milk" && python3 -m notes tag 1 home && python3 -m notes list --tag home | grep -q "buy milk"; rm -f "$NOTES_FILE"`, "ruff check notes"}},
				Verdict: permission.Verdict{Decision: permission.AskUser, Category: permission.CatDelete, Reason: "deletes files", Detail: `rm -f "$NOTES_FILE"`}})
		})
		scene("perm-edit", w, h, func(m *model) {
			askPerm(m, agent.PermissionRequest{Tool: "edit", Summary: "notes/cli.py", Args: map[string]any{"file_path": "notes/cli.py",
				"old_string": "def list_notes(args):\n    for n in store.all():\n        print(n)\n",
				"new_string": "def list_notes(args):\n    for i, n in enumerate(store.all(), 1):\n        if args.tag and args.tag not in n.tags:\n            continue\n        print(i, n)\n"},
				Verdict: permission.Verdict{Decision: permission.AskUser, Category: permission.CatEdit, Reason: "Ask mode: every change asks first"}})
		})
		typingHold = 1500 * time.Millisecond // the hold as it is outside tests
		scene("perm-held", w, h, func(m *model) {
			m.ta.SetValue("the tag list should be sorted, and fix the 2 tests that")
			m.bx.lastTyped = time.Now()
			askPerm(m, agent.PermissionRequest{Tool: "run_shell_command", Summary: "git push", Args: map[string]any{"command": "git push origin main"}, Sub: "reviewer", Remember: "`git push`",
				Verdict: permission.Verdict{Decision: permission.AskUser, Category: permission.CatLeave, Reason: "sends something off this machine"}})
		})
		typingHold = 0
		scene("ask-plan", w, h, func(m *model) {
			m.Update(askMsg{q: tools.Question{Header: "Plan", Text: "Approve this plan (.kyro/plans/notes-tags.md)?", Recommended: 0,
				Options: []string{"Approve", "Change it"}, Details: []string{"build it as written", "say what to change; the plan comes back to you"}}, reply: make(chan string, 1)})
		})
		scene("effort", w, h, func(m *model) {
			m.a.SetEffort("xhigh")
			m.slash("/effort")
		})
		scene("settings", w, h, func(m *model) { m.cmdConfig() })
		scene("theme", w, h, func(m *model) { m.themePicker() })
		scene("submodel", w, h, func(m *model) {
			long := "Qwen3-Coder-30B-A3B-Instruct-FP8"
			m.pick = &picker{title: "Subagent model", items: []pickItem{
				{Label: "Same as main", Detail: "subagents use the main model"},
				{Label: long, Detail: "spark · 262k context · reasons · tools · images"},
				{Label: "Qwen3-8B", Detail: "spark · 32k context · reasons · tools"},
			}}
			m.pick.markCurrent(func(it pickItem) bool { return it.Label == long })
		})
	}
	// Windows too short for three rows of the preview: the full view pages
	// through it under the title, in every row the frame leaves it. At the
	// end of the command the keys row shows the same keys as on the first
	// page. At 80x18 three rows fit: the box takes every row but one of the
	// conversation.
	for _, sz := range [][2]int{{100, 16}, {100, 15}, {80, 17}, {80, 12}, {60, 12}} {
		for _, keys := range [][]string{{}, {"pgdown"}, {"end"}} {
			name := "perm-shortfull"
			switch {
			case len(keys) == 0:
				name = "perm-shortfirst"
			case keys[0] == "end":
				name = "perm-shortend"
			}
			scene(name, sz[0], sz[1], func(m *model) {
				script(m, false)
				m.View()
				m.Update(boxKey("ctrl+o"))
				for _, k := range keys {
					m.View()
					m.Update(boxKey(k))
				}
			})
		}
	}
	// A short window with room for three rows of the preview: the full view
	// keeps no blank rows round the reason and the keys, and says which
	// lines show on the keys row when it has room for that and the keys
	// that page, or on a row of its own at 60 columns.
	for _, sz := range [][2]int{{80, 18}, {60, 20}, {100, 22}} {
		scene("perm-normalcut", sz[0], sz[1], func(m *model) { script(m, false) })
		scene("perm-normalfirst", sz[0], sz[1], func(m *model) {
			script(m, false)
			m.View()
			m.Update(boxKey("ctrl+o"))
		})
		scene("perm-normalfull", sz[0], sz[1], func(m *model) {
			script(m, false)
			m.View()
			m.Update(boxKey("ctrl+o"))
			m.View()
			m.Update(boxKey("end"))
		})
	}
	// A narrow window and a command of 150 lines: the row that says which
	// lines show has no room for ctrl+o fewer, so the keys row says it.
	for _, keys := range [][]string{{}, {"end"}} {
		name := "perm-narrowfirst"
		if len(keys) > 0 {
			name = "perm-narrowend"
		}
		scene(name, 60, 30, func(m *model) {
			askPerm(m, shellReq(longScript(150, 0, "")))
			m.View()
			m.Update(boxKey("ctrl+o"))
			for _, k := range keys {
				m.View()
				m.Update(boxKey(k))
			}
		})
	}
	// The smallest windows a compact box fits: the full view keeps what the
	// cut one shows of the box's top. At 100x11 the box with a folder is a
	// row taller than the frame gives it and keeps its title. At 60 columns
	// the keys row still ends with what Esc does.
	for _, sz := range [][2]int{{100, 12}, {100, 11}, {80, 12}, {60, 12}} {
		shortReq := func(m *model) {
			req := shellReq(longScript(30, 0, ""))
			req.Sub = "critic"
			req.Args["directory"] = "sub/dir"
			askPerm(m, req)
		}
		scene("perm-tiny", sz[0], sz[1], func(m *model) { askPerm(m, shellReq(longScript(30, 0, ""))) })
		scene("perm-tinyfull", sz[0], sz[1], func(m *model) {
			askPerm(m, shellReq(longScript(30, 0, "")))
			m.View()
			m.Update(boxKey("ctrl+o"))
		})
		scene("perm-tinycritic", sz[0], sz[1], shortReq)
		scene("perm-tinycriticfull", sz[0], sz[1], func(m *model) {
			shortReq(m)
			m.View()
			m.Update(boxKey("ctrl+o"))
		})
	}
	// The part that asks is marked where it is a word: the curl line, not
	// the first line that says "refresh".
	for _, sz := range [][2]int{{160, 45}, {100, 30}, {80, 24}} {
		scene("perm-word", sz[0], sz[1], func(m *model) {
			cmd := pipeScript(`echo "refresh the cache"`, 40, 30)
			c := &permission.Checker{Root: m.o.Root, Home: t.TempDir(), Mode: permission.Auto}
			req := shellReq(cmd)
			req.Verdict = c.Tool("run_shell_command", map[string]any{"command": cmd})
			askPerm(m, req)
		})
	}
	// Either side of the 30 rows where the box takes its padding: the full
	// view loses as many lines there as the cut view does, and no more.
	for _, sz := range [][2]int{{100, 29}, {100, 30}, {80, 29}, {80, 30}} {
		scene("perm-edgefull", sz[0], sz[1], func(m *model) {
			script(m, false)
			m.View()
			m.Update(boxKey("ctrl+o"))
		})
	}
	// Narrow windows: every box keeps its right border.
	for _, sz := range [][2]int{{42, 30}, {40, 30}} {
		scene("box-narrowperm", sz[0], sz[1], func(m *model) {
			askPerm(m, agent.PermissionRequest{Tool: "run_shell_command", Summary: "git push", Args: map[string]any{"command": "git push origin main"}, Remember: "`git push`",
				Verdict: permission.Verdict{Decision: permission.AskUser, Category: permission.CatLeave, Reason: "sends something off this machine"}})
		})
		scene("box-narrowask", sz[0], sz[1], func(m *model) {
			m.Update(askMsg{q: tools.Question{Text: "Which way?", Options: []string{"A", "B"}, Recommended: 0}, reply: make(chan string, 1)})
		})
		scene("box-narrowsettings", sz[0], sz[1], func(m *model) { m.cmdConfig() })
	}
	scene("perm-lone", 160, 45, func(m *model) {
		req := shellReq(longScript(40, 17, "rm -rf build"))
		req.Verdict = permission.Verdict{Decision: permission.AskUser, Category: permission.CatDelete, Reason: "deletes files", Detail: "rm -rf build"}
		askPerm(m, req)
	})
}

const sampleCLI = `import argparse

from notes import store


def add_note(args):
    store.add(args.text)


def list_notes(args):
    for n in store.all():
        print(n)


def main():
    p = argparse.ArgumentParser()
    p.add_argument("command")
    return 0
`
