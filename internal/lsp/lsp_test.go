package lsp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

// fakeBin is the fake language server built from testdata/fakelsp.
var fakeBin string

func TestMain(m *testing.M) {
	code := func() int {
		goTool, err := exec.LookPath("go")
		if err != nil {
			fmt.Fprintln(os.Stderr, "go is not on PATH: the fake language server tests are skipped")
			return m.Run()
		}
		dir, err := os.MkdirTemp("", "kyro-fakelsp-")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		defer os.RemoveAll(dir)
		bin := filepath.Join(dir, "fakelsp")
		if runtime.GOOS == "windows" {
			bin += ".exe"
		}
		out, err := exec.Command(goTool, "build", "-o", bin, "./testdata/fakelsp").CombinedOutput()
		if err != nil {
			fmt.Fprintf(os.Stderr, "cannot build the fake language server: %v\n%s", err, out)
			return 1
		}
		fakeBin = bin
		return m.Run()
	}()
	os.Exit(code)
}

func fakeManager(t *testing.T) (*Manager, string) {
	t.Helper()
	if fakeBin == "" {
		t.Skip("the fake language server could not be built")
	}
	root := t.TempDir()
	m := NewManager(root, Options{Servers: []Server{{Name: "fake", Exts: []string{".fk"}, Cmds: [][]string{{fakeBin}}}}})
	t.Cleanup(m.Stop)
	return m, root
}

func writeFile(t *testing.T, p, s string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// ---- framing and parsing ----------------------------------------------------------

func TestFramingRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	writeMessage(&buf, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize"})
	buf.WriteString("Content-Type: application/vscode-jsonrpc; charset=utf-8\r\n")
	writeMessage(&buf, map[string]any{"jsonrpc": "2.0", "method": "note", "params": map[string]string{"text": "héllo"}})
	r := bufio.NewReader(iotest.OneByteReader(&buf))
	for i, want := range []string{"initialize", "note"} {
		b, err := readMessage(r)
		if err != nil {
			t.Fatalf("message %d: %v", i, err)
		}
		var m message
		if err := json.Unmarshal(b, &m); err != nil || m.Method != want {
			t.Fatalf("message %d: %s (%v)", i, b, err)
		}
	}
	if _, err := readMessage(r); err == nil {
		t.Fatal("want an error at the end of the stream")
	}
	if _, err := readMessage(bufio.NewReader(strings.NewReader("X-Other: 1\r\n\r\n{}"))); err == nil {
		t.Fatal("a message without Content-Length must fail")
	}
	if _, err := readMessage(bufio.NewReader(strings.NewReader("Content-Length: 10\r\n\r\n{}"))); err == nil {
		t.Fatal("a short body must fail")
	}
}

func TestParseResults(t *testing.T) {
	locs, err := parseLocations(json.RawMessage(`null`))
	if err != nil || len(locs) != 0 {
		t.Fatalf("null: %v %v", locs, err)
	}
	locs, _ = parseLocations(json.RawMessage(`{"uri":"file:///a.go","range":{"start":{"line":2,"character":3},"end":{"line":2,"character":4}}}`))
	if len(locs) != 1 || locs[0].Range.Start.Line != 2 {
		t.Fatalf("single: %+v", locs)
	}
	locs, _ = parseLocations(json.RawMessage(`[{"targetUri":"file:///b.go","targetRange":{"start":{"line":1,"character":0},"end":{"line":9,"character":0}},"targetSelectionRange":{"start":{"line":4,"character":5},"end":{"line":4,"character":8}}}]`))
	if len(locs) != 1 || locs[0].URI != "file:///b.go" || locs[0].Range.Start.Line != 4 {
		t.Fatalf("links: %+v", locs)
	}
	for raw, want := range map[string]string{
		`{"contents":{"kind":"markdown","value":"**x** int"}}`:             "**x** int",
		`{"contents":"plain"}`:                                             "plain",
		`{"contents":[{"language":"go","value":"var x int"},"docs here"]}`: "```go\nvar x int\n```\n\ndocs here",
		`null`: "",
	} {
		if got := parseHover(json.RawMessage(raw)); got != want {
			t.Errorf("hover %s: got %q want %q", raw, got, want)
		}
	}
	syms, _ := parseSymbols(json.RawMessage(`[{"name":"T","kind":23,"range":{"start":{"line":0,"character":0},"end":{"line":3,"character":1}},"selectionRange":{"start":{"line":0,"character":5},"end":{"line":0,"character":6}},"children":[{"name":"f","kind":8,"range":{"start":{"line":1,"character":1},"end":{"line":1,"character":6}},"selectionRange":{"start":{"line":1,"character":1},"end":{"line":1,"character":2}}}]}]`))
	if len(syms) != 1 || syms[0].Range.Start.Character != 5 || len(syms[0].Children) != 1 {
		t.Fatalf("tree: %+v", syms)
	}
	syms, _ = parseSymbols(json.RawMessage(`[{"name":"main","kind":12,"location":{"uri":"file:///a.go","range":{"start":{"line":7,"character":0},"end":{"line":9,"character":1}}}}]`))
	if len(syms) != 1 || syms[0].Range.Start.Line != 7 {
		t.Fatalf("flat: %+v", syms)
	}
}

func TestColumnsAndURIs(t *testing.T) {
	line := "é😀x := 1"
	// é is one UTF-16 unit, 😀 two: x starts at offset 3, character 3.
	if got := utf16Offset(line, 3); got != 3 {
		t.Fatalf("utf16Offset = %d", got)
	}
	if got := charColumn(line, 3); got != 3 {
		t.Fatalf("charColumn = %d", got)
	}
	if got := utf16Offset("ab", 10); got != 2 {
		t.Fatalf("past the end: %d", got)
	}
	p := filepath.Join(t.TempDir(), "with space", "a.go")
	if got := URIToPath(PathToURI(p)); got != p {
		t.Fatalf("round trip: %q -> %q", p, got)
	}
	if !strings.Contains(PathToURI(p), "with%20space") {
		t.Fatalf("not escaped: %s", PathToURI(p))
	}
}

func diag(line, char, sev int, msg string) Diagnostic {
	return Diagnostic{Range: Range{Start: Position{Line: line, Character: char}}, Severity: sev, Message: msg}
}

func TestReportFormatAndCap(t *testing.T) {
	root := "/proj"
	var ds []Diagnostic
	for i := 0; i < 15; i++ {
		ds = append(ds, diag(i, 0, SevWarning, fmt.Sprintf("warn %d", i)))
	}
	for i := 0; i < 10; i++ {
		ds = append(ds, diag(30+i, 4, SevError, fmt.Sprintf("bad\n  thing %d", i)))
	}
	ds = append(ds, diag(50, 0, SevInfo, "just info"), diag(51, 0, SevHint, "a hint"))
	r := report{server: "gopls", root: root, path: "/proj/main.go", file: ds, limit: 20,
		others: map[string][]Diagnostic{"/proj/util/b.go": {diag(2, 1, SevError, "undefined: x"), diag(3, 0, SevWarning, "unused")}}}
	text, n := r.format()
	if n != 26 {
		t.Fatalf("count = %d, want 26 (10 errors, 15 warnings, 1 error elsewhere)\n%s", n, text)
	}
	lines := strings.Split(text, "\n")
	if lines[0] != "gopls reports 26 problems:" {
		t.Fatalf("header: %q", lines[0])
	}
	if lines[1] != "main.go:31:5 error: bad thing 0" {
		t.Fatalf("first: %q", lines[1])
	}
	if lines[11] != "util/b.go:3:2 error: undefined: x" {
		t.Fatalf("errors in other files come after the file's own errors: %q", lines[11])
	}
	if lines[12] != "main.go:1:1 warning: warn 0" {
		t.Fatalf("warnings after errors: %q", lines[12])
	}
	if len(lines) != 22 || lines[21] != "… and 6 more" {
		t.Fatalf("cap at 20: %d lines, last %q", len(lines), lines[len(lines)-1])
	}
	if strings.Contains(text, "info") || strings.Contains(text, "unused") {
		t.Fatalf("info, hints and warnings in other files are left out:\n%s", text)
	}

	text, n = report{server: "gopls", root: root, path: "/proj/main.go", limit: 20}.format()
	if n != 0 || text != "gopls reports no errors or warnings in main.go." {
		t.Fatalf("clean: %d %q", n, text)
	}
	text, n = report{server: "gopls", root: root, path: "/proj/main.go", file: []Diagnostic{diag(0, 0, SevHint, "h")}, all: true, limit: 20}.format()
	if n != 1 || !strings.Contains(text, "main.go:1:1 hint: h") {
		t.Fatalf("all severities: %d %q", n, text)
	}
}

func TestFindSymbolAndWord(t *testing.T) {
	syms := []Symbol{
		{Name: "Server", Kind: 23, Children: []Symbol{{Name: "Run", Kind: 6, Range: Range{Start: Position{Line: 4}}}}},
		{Name: "(*Client).Close", Kind: 6, Range: Range{Start: Position{Line: 9}}},
	}
	for name, line := range map[string]int{"Run": 4, "Server.Run": 4, "Close": 9, "Client.Close": 9, "(*Client).Close": 9} {
		s, ok := findSymbol(syms, name)
		if !ok || s.Range.Start.Line != line {
			t.Errorf("%s: %v %+v", name, ok, s)
		}
	}
	if _, ok := findSymbol(syms, "Missing"); ok {
		t.Error("found a missing symbol")
	}
	lines := []string{"// helpers do things", "x := helperx + helper()", "😀 helper"}
	if l, c, ok := findWord(lines, "helper"); !ok || l != 1 || c != 15 {
		t.Fatalf("word: %d %d %v", l, c, ok)
	}
	if _, _, ok := findWord(lines, "nothing"); ok {
		t.Fatal("found a missing word")
	}
}

// ---- against the fake server -----------------------------------------------------------

func TestDiagnoseWithFakeServer(t *testing.T) {
	m, root := fakeManager(t)
	p := filepath.Join(root, "a.fk")
	writeFile(t, p, "func main\nx := ERROR\n  WARN here\nINFO\n")
	sum, n := m.Diagnose(context.Background(), p)
	if n != 2 {
		t.Fatalf("count = %d\n%s", n, sum)
	}
	want := "fakelsp reports 2 problems:\na.fk:2:6 error: found ERROR second line\na.fk:3:3 warning: found WARN second line"
	if sum != want {
		t.Fatalf("summary:\n%s\nwant:\n%s", sum, want)
	}
	if got := m.Running(); len(got) != 1 || got[0] != "fakelsp" {
		t.Fatalf("running: %v", got)
	}
	writeFile(t, p, "func main\nx := 1\n")
	sum, n = m.Diagnose(context.Background(), p)
	if n != 0 || sum != "fakelsp reports no errors or warnings in a.fk." {
		t.Fatalf("clean: %d %q", n, sum)
	}
	start := time.Now()
	if _, n = m.Diagnose(context.Background(), p); n != 0 {
		t.Fatalf("unchanged: %d", n)
	}
	if d := time.Since(start); d > 200*time.Millisecond {
		t.Fatalf("an unchanged file must not wait: %v", d)
	}
}

func TestDiagnoseWaitsForTheLastNotification(t *testing.T) {
	m, root := fakeManager(t)
	p := filepath.Join(root, "a.fk")
	writeFile(t, p, "TWICE\nERROR\n")
	sum, n := m.Diagnose(context.Background(), p)
	if n != 1 || !strings.Contains(sum, "a.fk:2:1 error") {
		t.Fatalf("the empty first list must not end the wait: %d %q", n, sum)
	}
}

func TestDiagnoseGivesUpAfterTheBudget(t *testing.T) {
	m, root := fakeManager(t)
	m.budget = 600 * time.Millisecond
	p := filepath.Join(root, "a.fk")
	writeFile(t, p, "ok\n")
	if _, n := m.Diagnose(context.Background(), p); n != 0 {
		t.Fatalf("first: %d", n)
	}
	writeFile(t, p, "SLOW\nERROR\n")
	start := time.Now()
	sum, n := m.Diagnose(context.Background(), p)
	if n != -1 || sum != "" {
		t.Fatalf("an old answer must not be reported as new: %d %q", n, sum)
	}
	if d := time.Since(start); d < 500*time.Millisecond || d > 1500*time.Millisecond {
		t.Fatalf("waited %v, want about the budget", d)
	}
	writeFile(t, p, "QUIET\n")
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start = time.Now()
	m.Diagnose(ctx, p)
	if d := time.Since(start); d > 400*time.Millisecond {
		t.Fatalf("a cancelled wait must end at once: %v", d)
	}
}

func TestDiagnoseReportsNewErrorsInOtherFiles(t *testing.T) {
	m, root := fakeManager(t)
	p := filepath.Join(root, "a.fk")
	writeFile(t, p, "OTHER\n")
	sum, n := m.Diagnose(context.Background(), p)
	if n != 1 || !strings.Contains(sum, "other.fk:2:3 error: broken by the change") || strings.Contains(sum, "only a warning") {
		t.Fatalf("%d %q", n, sum)
	}
}

// A lookup that fails names the file first, relative to the project with
// forward slashes, and says what is wrong with it.
func TestAFailedQueryStartsWithTheFile(t *testing.T) {
	m, root := fakeManager(t)
	p := filepath.Join(root, "src", "a.fk")
	os.MkdirAll(filepath.Dir(p), 0o755)
	writeFile(t, p, "func helper\nfunc main\n  helper()\n")
	ctx := context.Background()
	if _, err := m.Query(ctx, Query{Action: "hover", Path: p, Line: 99, Column: 1}); err == nil || err.Error() != "src/a.fk has 3 lines; line 99 is outside it" {
		t.Fatalf("line out of range: %v", err)
	}
	if _, err := m.Query(ctx, Query{Action: "hover", Path: p, Symbol: "nowhere"}); err == nil || err.Error() != "src/a.fk: nowhere does not appear in it" {
		t.Fatalf("missing symbol: %v", err)
	}
	one := filepath.Join(root, "one.fk")
	writeFile(t, one, "func helper")
	if _, err := m.Query(ctx, Query{Action: "hover", Path: one, Line: 5, Column: 1}); err == nil || err.Error() != "one.fk has 1 line; line 5 is outside it" {
		t.Fatalf("a file of one line: %v", err)
	}
}

// A path is given with forward slashes, inside the project or outside it.
func TestRelPathHasForwardSlashes(t *testing.T) {
	root := filepath.Join(t.TempDir(), "city")
	if got := relPath(root, filepath.Join(root, "src", "sim", "a.go")); got != "src/sim/a.go" {
		t.Errorf("inside: %q", got)
	}
	out := filepath.Join(filepath.Dir(root), "notes", "b.go")
	if got := relPath(root, out); got != filepath.ToSlash(out) || strings.Contains(got, `\`) {
		t.Errorf("outside: %q", got)
	}
}

func TestQueriesWithFakeServer(t *testing.T) {
	m, root := fakeManager(t)
	p := filepath.Join(root, "a.fk")
	writeFile(t, p, "type Box\nfunc helper\nfunc main\n  helper()\n  x := helper\nINFO\n")
	m.Diagnose(context.Background(), p)
	ctx := context.Background()

	a, err := m.Query(ctx, Query{Action: "definition", Path: p, Line: 4, Column: 4})
	if err != nil || a.Count != 1 || a.Text != "a.fk:2:6: func helper" {
		t.Fatalf("definition: %+v %v", a, err)
	}
	a, err = m.Query(ctx, Query{Action: "references", Path: p, Symbol: "helper"})
	if err != nil || a.Count != 3 || !strings.HasPrefix(a.Text, "a.fk:2:6: func helper\na.fk:4:3: helper()") {
		t.Fatalf("references: %+v %v", a, err)
	}
	a, err = m.Query(ctx, Query{Action: "hover", Path: p, Symbol: "main"})
	if err != nil || a.Text != "**main** fake hover (configured)" {
		t.Fatalf("hover (and the reply to workspace/configuration): %+v %v", a, err)
	}
	a, err = m.Query(ctx, Query{Action: "symbols", Path: p})
	if err != nil || a.Count != 4 || !strings.Contains(a.Text, "1: struct Box\n  1: field inner\n2: function helper  func()") {
		t.Fatalf("symbols: %+v %v", a, err)
	}
	a, err = m.Query(ctx, Query{Action: "diagnostics", Path: p})
	if err != nil || a.Count != 1 || !strings.Contains(a.Text, "a.fk:6:1 info: found INFO") {
		t.Fatalf("diagnostics: %+v %v", a, err)
	}
	if _, err = m.Query(ctx, Query{Action: "hover", Path: p, Line: 99, Column: 1}); err == nil || !strings.Contains(err.Error(), "outside") {
		t.Fatalf("line out of range: %v", err)
	}
	if _, err = m.Query(ctx, Query{Action: "hover", Path: p, Symbol: "nowhere"}); err == nil || !strings.Contains(err.Error(), "does not appear") {
		t.Fatalf("missing symbol: %v", err)
	}
	a, _ = m.Query(ctx, Query{Action: "definition", Path: p, Line: 6, Column: 1})
	if a.Count != 0 || !strings.HasPrefix(a.Text, "No definition found") {
		t.Fatalf("no definition: %+v", a)
	}
}

func TestCrashAndRestartOnce(t *testing.T) {
	m, root := fakeManager(t)
	starts := filepath.Join(t.TempDir(), "starts")
	t.Setenv("FAKELSP_STARTS", starts)
	count := func() int {
		b, _ := os.ReadFile(starts)
		return strings.Count(string(b), "start")
	}
	p := filepath.Join(root, "a.fk")
	ctx := context.Background()
	writeFile(t, p, "ERROR\n")
	if _, n := m.Diagnose(ctx, p); n != 1 {
		t.Fatalf("first: %d", n)
	}
	writeFile(t, p, "CRASH\n")
	if _, n := m.Diagnose(ctx, p); n != -1 {
		t.Fatalf("a crash gives no answer: %d", n)
	}
	writeFile(t, p, "WARN\n")
	if _, n := m.Diagnose(ctx, p); n != 1 || count() != 2 {
		t.Fatalf("restart: %d, starts %d", n, count())
	}
	writeFile(t, p, "CRASH again\n")
	m.Diagnose(ctx, p)
	writeFile(t, p, "ERROR\n")
	start := time.Now()
	if _, n := m.Diagnose(ctx, p); n != -1 || count() != 2 {
		t.Fatalf("only one restart: %d, starts %d", n, count())
	}
	if time.Since(start) > 200*time.Millisecond || m.Handles(p) || len(m.Running()) != 0 {
		t.Fatal("a server that died twice must be left alone, quickly")
	}
	if _, err := m.Query(ctx, Query{Action: "symbols", Path: p}); err == nil || !strings.Contains(err.Error(), "stays off") {
		t.Fatalf("query after giving up: %v", err)
	}
}

// No server installed means no wait: an edit's diagnostics come back at
// once, where a server starting is waited for (startWait, 3 s) and so are
// its diagnostics (budget, 2.5 s). The first edit looks for the server on
// PATH, once a manager: Windows tries every folder with every PATHEXT, 9
// to 14 ms here with 52 folders, but 38 to 84 ms at times while the whole
// suite runs, which failed the 50 ms this test gave that edit in four
// rounds' whole runs. That edit has a tenth of the shorter wait; the ones
// after it look for nothing, and have the 50 ms (the best of three).
func TestNoServerNoDelay(t *testing.T) {
	root := t.TempDir()
	m := NewManager(root, Options{Servers: []Server{{Name: "nosuch", Exts: []string{".ns"}, Cmds: [][]string{{"kyro-no-such-language-server"}}}}})
	defer m.Stop()
	p := filepath.Join(root, "a.ns")
	writeFile(t, p, "x\n")
	diagnose := func() time.Duration {
		t.Helper()
		start := time.Now()
		if s, n := m.Diagnose(context.Background(), p); n != -1 || s != "" {
			t.Fatalf("%d %q", n, s)
		}
		return time.Since(start)
	}
	if first, most := diagnose(), min(m.startWait, m.budget)/10; first > most {
		t.Fatalf("no server must mean no delay: the first edit took %v, over %v", first, most)
	}
	again := time.Hour
	for i := 0; i < 3; i++ {
		again = min(again, diagnose())
	}
	if again > 50*time.Millisecond {
		t.Fatalf("no server must mean no delay: an edit after the first took %v", again)
	}
	if m.Available() || m.Handles(p) {
		t.Fatal("nothing is installed")
	}
	if _, err := m.Query(context.Background(), Query{Action: "symbols", Path: p}); err == nil || !strings.Contains(err.Error(), "nosuch") {
		t.Fatalf("query: %v", err)
	}
	if _, err := m.Query(context.Background(), Query{Action: "symbols", Path: filepath.Join(root, "notes.md")}); err == nil || !strings.Contains(err.Error(), "no language server handles .md") {
		t.Fatalf("query: %v", err)
	}
}

func TestUntrustedFolderStartsNothing(t *testing.T) {
	if fakeBin == "" {
		t.Skip("the fake language server could not be built")
	}
	root := t.TempDir()
	trusted := false
	m := NewManager(root, Options{Allow: func() bool { return trusted }, Servers: []Server{{Name: "fake", Exts: []string{".fk"}, Cmds: [][]string{{fakeBin}}}}})
	defer m.Stop()
	p := filepath.Join(root, "a.fk")
	writeFile(t, p, "ERROR\n")
	if _, n := m.Diagnose(context.Background(), p); n != -1 || len(m.Running()) != 0 {
		t.Fatalf("started in an untrusted folder: %d", n)
	}
	trusted = true
	if _, n := m.Diagnose(context.Background(), p); n != 1 {
		t.Fatalf("after trust: %d", n)
	}
}

func TestWarmThenStop(t *testing.T) {
	m, root := fakeManager(t)
	p := filepath.Join(root, "a.fk")
	writeFile(t, p, "ERROR\n")
	m.Warm(p)
	deadline := time.Now().Add(5 * time.Second)
	for len(m.Running()) == 0 && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if len(m.Running()) != 1 {
		t.Fatal("warm did not start the server")
	}
	m.mu.Lock()
	c := m.langs["fake"].client
	m.mu.Unlock()
	for !c.hasDiagnostics(canonical(p)) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	start := time.Now()
	if _, n := m.Diagnose(context.Background(), p); n != 1 || time.Since(start) > 200*time.Millisecond {
		t.Fatalf("a warmed, unchanged file answers at once: %d in %v", n, time.Since(start))
	}
	StopAll()
	select {
	case <-c.exited:
	case <-time.After(5 * time.Second):
		t.Fatal("the server did not exit")
	}
	if len(m.Running()) != 0 || m.Handles(p) {
		t.Fatal("still running after stop")
	}
}

func TestLargeFileIsSkipped(t *testing.T) {
	m, root := fakeManager(t)
	p := filepath.Join(root, "big.fk")
	writeFile(t, p, "ERROR\n"+strings.Repeat("x", maxDocument))
	if _, n := m.Diagnose(context.Background(), p); n != -1 {
		t.Fatalf("a file over the limit must be skipped: %d", n)
	}
	if _, err := m.Query(context.Background(), Query{Action: "symbols", Path: p}); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("query: %v", err)
	}
}
