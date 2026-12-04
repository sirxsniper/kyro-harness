package codemode

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeTools records each call and answers from files, a fake project.
type fakeTools struct {
	mu    sync.Mutex
	calls []string
	files map[string]string
	delay time.Duration
}

func (f *fakeTools) call(ctx context.Context, tool string, args map[string]any) (string, error) {
	f.mu.Lock()
	f.calls = append(f.calls, fmt.Sprintf("%s %v", tool, args))
	f.mu.Unlock()
	if f.delay > 0 {
		select {
		case <-time.After(f.delay):
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	switch tool {
	case "read_file":
		p, _ := args["file_path"].(string)
		if body, ok := f.files[p]; ok {
			return body, nil
		}
		return "", fmt.Errorf("%s does not exist", p)
	case "grep_search":
		var hits []string
		for p, body := range f.files {
			if strings.Contains(body, fmt.Sprint(args["pattern"])) {
				hits = append(hits, p)
			}
		}
		return strings.Join(hits, "\n"), nil
	}
	return "", errors.New("not a fake tool")
}

var testTools = Tools{
	Allowed: []string{"read_file", "grep_search"},
	Refused: map[string]string{"write_file": "scripts only read", "run_shell_command": "scripts only read"},
	Single:  map[string]string{"read_file": "file_path", "grep_search": "pattern"},
}

func run(t *testing.T, f *fakeTools, code string, lim Limits) Result {
	t.Helper()
	return Run(context.Background(), code, testTools, f.call, lim)
}

func TestCallsCombineIntoOneResult(t *testing.T) {
	f := &fakeTools{files: map[string]string{"a.go": "package a // TODO", "b.go": "package b"}}
	r := run(t, f, `
const names = ["a.go", "b.go"];
for (const n of names) {
  const body = tools.read_file({file_path: n});
  text(n + ": " + body.length);
}
console.log("found", tools.grep_search("TODO"));
return {done: true, files: names.length};
`, Limits{})
	if r.Failed() {
		t.Fatalf("failed: %s", r.Message())
	}
	want := "a.go: 17\nb.go: 9\nfound a.go\n{\"done\":true,\"files\":2}"
	if r.Output != want {
		t.Fatalf("output:\n%s\nwant:\n%s", r.Output, want)
	}
	if r.Calls != 3 || len(f.calls) != 3 {
		t.Fatalf("calls = %d, recorded %v", r.Calls, f.calls)
	}
	if f.calls[0] != "read_file map[file_path:a.go]" {
		t.Fatalf("first call = %q", f.calls[0])
	}
}

func TestAwaitAndPromisesWork(t *testing.T) {
	f := &fakeTools{files: map[string]string{"a.go": "A", "b.go": "B"}}
	r := run(t, f, `
const results = await Promise.allSettled([
  tools.read_file({file_path: "a.go"}),
  (async () => tools.read_file({file_path: "missing.go"}))(),
  tools.read_file({file_path: "b.go"}),
]);
return results.map(r => r.status === "fulfilled" ? r.value : "error: " + r.reason.message).join(", ");
`, Limits{})
	if r.Failed() {
		t.Fatalf("failed: %s", r.Message())
	}
	if r.Output != "A, error: read_file: missing.go does not exist, B" {
		t.Fatalf("output = %q", r.Output)
	}
}

func TestLastExpressionIsTheResult(t *testing.T) {
	f := &fakeTools{files: map[string]string{"a.go": "hello"}}
	r := run(t, f, "const s = tools.read_file('a.go');\ns.toUpperCase()", Limits{})
	if r.Failed() || r.Output != "HELLO" {
		t.Fatalf("output = %q, err = %q", r.Output, r.Err)
	}
}

// A script with a top-level await runs as the body of an async function,
// which gives back only what it returns: its last expression is not the
// result, as the docs say.
func TestLastExpressionNeedsAPlainScript(t *testing.T) {
	f := &fakeTools{files: map[string]string{"a.go": "hello"}}
	r := run(t, f, "const a = await tools.read_file('a.go');\na.length", Limits{})
	if r.Failed() || r.Output != "" {
		t.Fatalf("await without return: %+v", r)
	}
	r = run(t, f, "const a = await tools.read_file('a.go');\nreturn a.length", Limits{})
	if r.Failed() || r.Output != "5" {
		t.Fatalf("await with return: %+v", r)
	}
}

// A plain program's last value is left out once it showed something
// itself: a loop's last push is no answer.
func TestLastValueOnlyWithoutOutput(t *testing.T) {
	r := run(t, &fakeTools{}, "const out = [];\nfor (const n of [1, 2, 3]) { text('n' + n); out.push(n) }", Limits{})
	if r.Failed() || r.Output != "n1\nn2\nn3" {
		t.Fatalf("output = %q, err = %q", r.Output, r.Err)
	}
}

func TestCamelCaseNames(t *testing.T) {
	f := &fakeTools{files: map[string]string{"a.go": "A"}}
	r := run(t, f, "tools.readFile('a.go') + tools.grepSearch('A')", Limits{})
	if r.Failed() || r.Output != "Aa.go" || r.Calls != 2 {
		t.Fatalf("result = %+v", r)
	}
}

func TestNumbersReachToolsAsJSONNumbers(t *testing.T) {
	var got map[string]any
	call := func(ctx context.Context, tool string, args map[string]any) (string, error) {
		got = args
		return "ok", nil
	}
	r := Run(context.Background(), `tools.read_file({file_path: "a", offset: 10, limit: 2.5})`, testTools, call, Limits{})
	if r.Failed() {
		t.Fatal(r.Message())
	}
	if _, ok := got["offset"].(float64); !ok {
		t.Fatalf("offset is %T, want float64 as from JSON", got["offset"])
	}
}

func TestOtherToolsAreRefused(t *testing.T) {
	f := &fakeTools{}
	r := run(t, f, "const a = 1;\ntools.write_file({file_path: 'x', content: 'y'});", Limits{})
	if !r.Failed() || r.Line != 2 || !strings.Contains(r.Err, "write_file cannot be called from a script: scripts only read") {
		t.Fatalf("result = %+v", r)
	}
	if len(f.calls) != 0 {
		t.Fatalf("a refused tool reached the caller: %v", f.calls)
	}
	r = run(t, f, "tools.edit({})", Limits{})
	if !r.Failed() || !strings.Contains(r.Err, "TypeError") {
		t.Fatalf("an unknown tool: %+v", r)
	}
}

func TestNoFileSystemNetworkOrTimers(t *testing.T) {
	for _, code := range []string{
		`require("fs")`,
		`fetch("http://example.invalid/")`,
		`setTimeout(() => {}, 10)`,
		`process.exit(1)`,
		`new XMLHttpRequest()`,
		`import("fs")`,
	} {
		r := run(t, &fakeTools{}, code, Limits{})
		if !r.Failed() {
			t.Errorf("%s ran: %+v", code, r)
		}
	}
}

func TestErrorsNameTheLine(t *testing.T) {
	f := &fakeTools{files: map[string]string{}}
	r := run(t, f, "const x = 1;\n\nconst y = tools.read_file({file_path: 'nope.go'});\n", Limits{})
	if r.Message() != "line 3: Error: read_file: nope.go does not exist" {
		t.Fatalf("message = %q", r.Message())
	}
	r = run(t, f, "let a = {};\na.b.c = 1;", Limits{})
	if r.Line != 2 || !strings.HasPrefix(r.Err, "TypeError: ") {
		t.Fatalf("type error: %+v", r)
	}
	r = run(t, f, "const a = 1;\nconst b = ;\n", Limits{})
	if r.Line != 2 || !strings.HasPrefix(r.Err, "SyntaxError: ") {
		t.Fatalf("syntax error: %+v", r)
	}
	r = run(t, f, "text('before');\nawait 1;\nthrow new RangeError('too far');", Limits{})
	if r.Message() != "line 3: RangeError: too far" || r.Output != "before" {
		t.Fatalf("thrown after await: %+v", r)
	}
	r = run(t, f, "```js\nconst a = 1;\nnull.x;\n```", Limits{})
	if r.Line != 3 {
		t.Fatalf("a fenced script keeps its line numbers: %+v", r)
	}
}

func TestTimeLimitHolds(t *testing.T) {
	start := time.Now()
	r := run(t, &fakeTools{}, "text('start');\nwhile (true) {}", Limits{Time: 200 * time.Millisecond})
	if !r.Failed() || !strings.Contains(r.Err, "time limit") || r.Output != "start" {
		t.Fatalf("result = %+v", r)
	}
	if time.Since(start) > 3*time.Second {
		t.Fatalf("took %s", time.Since(start))
	}
	// try and catch cannot keep a script going past it
	r = run(t, &fakeTools{}, "for (;;) { try { while (true) {} } catch (e) {} }", Limits{Time: 200 * time.Millisecond})
	if !strings.Contains(r.Err, "time limit") {
		t.Fatalf("caught: %+v", r)
	}
	// a slow tool call is stopped with it
	f := &fakeTools{delay: time.Minute}
	start = time.Now()
	r = run(t, f, "tools.read_file('a.go')", Limits{Time: 200 * time.Millisecond})
	if !strings.Contains(r.Err, "time limit") || time.Since(start) > 3*time.Second {
		t.Fatalf("slow call: %+v after %s", r, time.Since(start))
	}
}

func TestCallLimitHolds(t *testing.T) {
	f := &fakeTools{files: map[string]string{"a.go": "A"}}
	r := run(t, f, "for (let i = 0; i < 100; i++) { try { tools.read_file('a.go') } catch (e) {} }", Limits{Calls: 5})
	if !r.Failed() || !strings.Contains(r.Err, "more than 5 tool calls") {
		t.Fatalf("result = %+v", r)
	}
	if len(f.calls) != 5 || r.Calls != 5 {
		t.Fatalf("%d calls reached the tools and the result counts %d, want 5 and 5", len(f.calls), r.Calls)
	}
}

func TestOutputLimitHolds(t *testing.T) {
	r := run(t, &fakeTools{}, "for (let i = 0; i < 1000; i++) text('x'.repeat(100))", Limits{Output: 1000})
	if !r.Failed() || !strings.Contains(r.Err, "output passed 1000 characters") || len(r.Output) > 1000 {
		t.Fatalf("result: err %q, %d characters kept", r.Err, len(r.Output))
	}
	r = run(t, &fakeTools{}, "return 'y'.repeat(5000)", Limits{Output: 1000})
	if !r.Failed() {
		t.Fatalf("a long return value: %+v", r)
	}
}

// The default output limit is 1,000,000 characters, as the docs say, and
// a character is one however many bytes it takes.
func TestOutputLimitCountsCharacters(t *testing.T) {
	if Defaults.Output != 1_000_000 {
		t.Fatalf("default output limit %d", Defaults.Output)
	}
	r := run(t, &fakeTools{}, "text('x'.repeat(1040000))", Limits{})
	if !r.Failed() || r.Err != "the script's output passed 1000000 characters; filter or count in the script and show less" {
		t.Fatalf("past the limit: %+v", r.Err)
	}
	r = run(t, &fakeTools{}, "text('é'.repeat(999999))", Limits{})
	if r.Failed() || len(r.Output) != 2*999999 {
		t.Fatalf("999,999 two-byte characters: err %q, %d bytes kept", r.Err, len(r.Output))
	}
}

func TestStopAndExit(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(100 * time.Millisecond); cancel() }()
	r := Run(ctx, "while (true) {}", testTools, (&fakeTools{}).call, Limits{})
	if r.Err != "the script was stopped" {
		t.Fatalf("stopped: %+v", r)
	}
	r = run(t, &fakeTools{}, "text('a');\nexit();\ntext('b');", Limits{})
	if r.Failed() || r.Output != "a" {
		t.Fatalf("exit: %+v", r)
	}
	r = run(t, &fakeTools{}, "await new Promise(() => {});", Limits{})
	if !r.Failed() || !strings.Contains(r.Err, "never settles") {
		t.Fatalf("pending: %+v", r)
	}
}

func TestBadArguments(t *testing.T) {
	r := run(t, &fakeTools{}, "tools.read_file(['a.go'])", Limits{})
	if !r.Failed() || !strings.Contains(r.Err, "read_file takes one object of arguments") {
		t.Fatalf("result = %+v", r)
	}
}

func TestDeepRecursionStops(t *testing.T) {
	r := run(t, &fakeTools{}, "function f(n) { return f(n + 1) + 1 }\nf(0)", Limits{})
	if !r.Failed() {
		t.Fatalf("result = %+v", r)
	}
}
