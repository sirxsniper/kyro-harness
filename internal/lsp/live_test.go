package lsp

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestGoplsLive runs against a real gopls when it is installed.
func TestGoplsLive(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	if _, err := exec.LookPath("gopls"); err != nil {
		t.Skip("gopls is not installed")
	}
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "go.mod"), "module example.com/live\n\ngo 1.21\n")
	main := filepath.Join(root, "main.go")
	clean := "package main\n\nimport \"fmt\"\n\nfunc double(n int) int { return n * 2 }\n\nfunc main() {\n\tfmt.Println(double(2))\n}\n"
	writeFile(t, main, clean)

	m := NewManager(root, Options{})
	defer m.Stop()
	// The first load of a cold module can take a while: give it time.
	m.budget, m.startWait = 20*time.Second, 30*time.Second
	ctx := context.Background()
	if sum, n := m.Diagnose(ctx, main); n != 0 {
		t.Fatalf("clean file: %d %q", n, sum)
	}
	m.budget = 2500 * time.Millisecond

	writeFile(t, main, strings.Replace(clean, "return n * 2", `return "two"`, 1))
	start := time.Now()
	sum, n := m.Diagnose(ctx, main)
	t.Logf("after the bad edit (%v): %s", time.Since(start).Round(time.Millisecond), sum)
	if n < 1 || !strings.Contains(sum, "main.go:5:33 error:") {
		t.Fatalf("want the type error: %d %q", n, sum)
	}

	writeFile(t, main, strings.Replace(clean, "func main", "// main prints.\nfunc main", 1))
	start = time.Now()
	sum, n = m.Diagnose(ctx, main)
	t.Logf("after the fix (%v): %s", time.Since(start).Round(time.Millisecond), sum)
	if n != 0 {
		t.Fatalf("fixed: %d %q", n, sum)
	}

	writeFile(t, main, strings.Replace(clean, "func main", "// main prints the double.\nfunc main", 1))
	start = time.Now()
	if _, n = m.Diagnose(ctx, main); n != 0 {
		t.Fatalf("a change with the same (empty) result must still answer: %d", n)
	}
	t.Logf("comment-only change answered in %v", time.Since(start).Round(time.Millisecond))

	a, err := m.Query(ctx, Query{Action: "definition", Path: main, Line: 9, Column: 15})
	if err != nil || !strings.Contains(a.Text, "main.go:5:6: func double") {
		t.Fatalf("definition: %+v %v", a, err)
	}
	a, err = m.Query(ctx, Query{Action: "references", Path: main, Symbol: "double"})
	if err != nil || a.Count != 2 {
		t.Fatalf("references: %+v %v", a, err)
	}
	a, err = m.Query(ctx, Query{Action: "hover", Path: main, Symbol: "double"})
	if err != nil || !strings.Contains(a.Text, "func double(n int) int") {
		t.Fatalf("hover: %+v %v", a, err)
	}
	a, err = m.Query(ctx, Query{Action: "symbols", Path: main})
	if err != nil || !strings.Contains(a.Text, "function double") || !strings.Contains(a.Text, "function main") {
		t.Fatalf("symbols: %+v %v", a, err)
	}
	if got := m.Running(); len(got) != 1 || got[0] != "gopls" {
		t.Fatalf("running: %v", got)
	}
}
