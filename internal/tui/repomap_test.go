package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
)

// /repomap shows the map of the code here, and answers the console page
// with text.
func TestRepoMapCommand(t *testing.T) {
	m, write := diffScreen(t)
	write("core/store.go", "package core\n\n// Open opens.\nfunc Open(path string) error { return nil }\n")
	write("app/app.go", "package app\n\nfunc Run() { core.Open(\"x\") }\n")
	diffCmds(m, m.slash("/repomap core/store.go"))
	shown := printedPlain(m)
	if !strings.Contains(shown, "core/store.go") || !strings.Contains(shown, "func Open(path string) error") || strings.Contains(shown, "left out") {
		t.Fatalf("the map is shown:\n%s", shown)
	}
	for _, l := range strings.Split(renderRepoMap("Map of x\n\na.go\n  1: func "+strings.Repeat("Long", 60)+"()", 60), "\n") {
		if lipgloss.Width(l) > 60 {
			t.Fatalf("a row is wider than the window: %q", l)
		}
	}
	diffCmds(m, m.slash("/repomap .."))
	if p := printedPlain(m); !strings.Contains(p, "outside the project") {
		t.Fatalf("why there is no map is said:\n%s", p)
	}

	res := &rcResult{id: "x"}
	m.rc.cmd.res = res
	cmd := m.rcRun(rcCmdMsg{Type: "run_command", ID: "x", Name: "repomap", Args: "app"}, res)
	m.rc.cmd.res = nil
	if res.refused || res.wait {
		t.Fatalf("a page's /repomap is answered: %+v", res)
	}
	diffCmds(m, cmd)
	text := ""
	for _, it := range m.mirror().Items() {
		if it.Kind == "command_output" {
			text = fmt.Sprint(it.Fields["text"])
		}
	}
	if !strings.Contains(text, "func Run()") {
		t.Fatalf("the page's answer:\n%s", text)
	}
	if p := printedPlain(m); !strings.Contains(p, "The console asked for the map of the code") {
		t.Fatalf("this screen says it in a line:\n%s", p)
	}
}
