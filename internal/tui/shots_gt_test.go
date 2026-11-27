package tui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Not a check: runs the file, search and check tools on a small project and
// draws their lines in a full window, for a screenshot of each size
// (KYRO_RENDER_GT=folder writes tools-<w>x<h>.ans there).
func TestRenderToolLinesGT(t *testing.T) {
	out := os.Getenv("KYRO_RENDER_GT")
	if out == "" {
		t.Skip("set KYRO_RENDER_GT")
	}
	lipgloss.SetColorProfile(termenv.TrueColor)
	lipgloss.SetHasDarkBackground(true)
	setTheme("kyro")
	root := t.TempDir()
	write := func(rel, text string) {
		p := filepath.Join(root, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(text), 0o644)
	}
	var notes strings.Builder
	for i := 1; i <= 882; i++ {
		fmt.Fprintf(&notes, "# line %d\n", i)
	}
	write("test_notes.py", notes.String())
	write("calc.sh", "# adds two numbers\nadd() { echo $(( $1 + $2 )); }\n")
	write("test.sh", ". ./calc.sh\ngot=$(add 2 3)\n[ \"$got\" = 5 ] || { echo \"FAIL: add 2 3 gave $got, want 5\"; exit 1; }\necho ok\n")
	write(".gitignore", "dist/\n")
	for i := 0; i < 150; i++ {
		write(fmt.Sprintf("dist/assets/b%d.js", i), "x\n")
	}
	git := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, b)
		}
	}
	git("init", "-q")
	git("add", ".")
	git("commit", "-q", "-m", "one")
	env := &tools.Env{Root: root, State: tools.NewState(), TmpDir: t.TempDir(), Checks: []string{"sh test.sh"}}

	type call struct {
		tool string
		args map[string]any
		res  *tools.Result // given, for a tool that needs a browser or the web
	}
	variants := []any{
		map[string]any{"name": "minus", "file_path": "calc.sh", "old_string": "$1 + $2", "new_string": "$1 - $2"},
		map[string]any{"name": "times", "file_path": "calc.sh", "old_string": "$1 + $2", "new_string": "$1 * $2"},
		map[string]any{"name": "comment", "file_path": "calc.sh", "old_string": "# adds", "new_string": "# sums"},
	}
	calls := []call{
		{"read_file", map[string]any{"file_path": "test_notes.py", "offset": 686}, nil},
		{"glob", map[string]any{"pattern": "dist/**/*.js"}, nil},
		{"read_file", map[string]any{"file_path": "."}, nil},
		{"try_checks", map[string]any{"checks": []any{"sh test.sh"}, "variants": variants}, nil},
		{"try_checks", map[string]any{"where": "copy", "checks": []any{"sh test.sh", "sleep 5"}, "timeout": 1}, nil},
		{"screenshot", map[string]any{"url": "http://localhost:8080/"}, &tools.Result{Content: "Screenshot attached.", Display: "1280×800 · 1 script error"}},
		{"web_fetch", map[string]any{"url": "http://127.0.0.1:37931/admin"}, &tools.Result{Content: "HTTP 500 Internal Server Error\n\n{\"error\":\"nil pointer in handler\"}", Display: "http://127.0.0.1:37931/admin · HTTP 500 Internal Server Error", IsError: true}},
		{"read_file", map[string]any{"file_path": "spec.pdf"}, &tools.Result{Content: "[page 1]\nSpec", Display: "spec.pdf · PDF pages 1-20"}},
		{"verify", map[string]any{"checks": []any{"true"}}, nil},
	}
	reg := tools.NewRegistry(tools.All()...)
	var events []agent.Event
	for _, c := range calls {
		r := c.res
		if r == nil {
			tool, _ := reg.Get(c.tool)
			got := tool.Run(context.Background(), env, c.args)
			r = &got
		}
		events = append(events, agent.Event{Kind: agent.EvToolEnd, Tool: c.tool, Summary: agent.Summarise(c.tool, c.args), Display: r.Display, Output: r.Content, IsError: r.IsError})
	}
	for _, sz := range [][2]int{{160, 45}, {120, 40}, {100, 30}, {80, 24}} {
		m := fullModel(t, sz[0], sz[1])
		m.o.Version = "v0.1.47"
		m.o.Root = "/home/sam/code/notes"
		m.emit(func(w int) string {
			return renderUser("Check that the tests catch a broken sum, and read what the notes test does.", w)
		})
		m.markTurn()
		for _, e := range events {
			m.onEvent(e)
		}
		v := m.View()
		name := filepath.Join(out, fmt.Sprintf("tools-%dx%d.ans", sz[0], sz[1]))
		os.WriteFile(name, []byte("\x1b[H\x1b[2J"+strings.ReplaceAll(v, "\n", "\r\n")), 0o644)
	}
}
