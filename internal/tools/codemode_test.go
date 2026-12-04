package tools

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
)

// fakeNested stands in for the agent: it records each call and answers
// read_file from a map; anything else is refused as the agent would.
type fakeNested struct {
	mu    sync.Mutex
	calls []string
	files map[string]string
}

func (f *fakeNested) run(ctx context.Context, name string, args map[string]any) (Result, string) {
	f.mu.Lock()
	f.calls = append(f.calls, name)
	f.mu.Unlock()
	if !IsScriptTool(name) {
		return Result{}, name + " is not for scripts"
	}
	if name == "read_file" {
		p := str(args, "file_path")
		if body, ok := f.files[p]; ok {
			return Result{Content: body}, ""
		}
		return Result{Content: p + " does not exist", IsError: true}, ""
	}
	return Result{Content: name + " ran"}, ""
}

func scriptEnv(t *testing.T, f *fakeNested) *Env {
	return &Env{Root: t.TempDir(), TmpDir: t.TempDir(), Nested: f.run}
}

func TestCodeModeResult(t *testing.T) {
	f := &fakeNested{files: map[string]string{"a.go": "1\tpackage a"}}
	env := scriptEnv(t, f)
	res := CodeMode{}.Run(context.Background(), env, map[string]any{"code": `return tools.read_file("a.go") + " | " + tools.glob({pattern: "*.go"})`})
	if res.IsError || !strings.HasPrefix(res.Content, "Script completed: 2 tool calls in ") || !strings.HasSuffix(res.Content, ".\n1\tpackage a | glob ran") {
		t.Fatalf("result:\n%s", res.Content)
	}
	if !strings.HasPrefix(res.Display, "2 tool calls in ") {
		t.Fatalf("display = %q", res.Display)
	}
	// a failed call is the script's error, with its line and the output so far
	res = CodeMode{}.Run(context.Background(), env, map[string]any{"code": "text('so far');\ntools.read_file('b.go');"})
	if !res.IsError || !strings.HasPrefix(res.Content, "Script failed on line 2: Error: read_file: b.go does not exist (") ||
		!strings.HasSuffix(res.Content, "Output before it stopped:\nso far") {
		t.Fatalf("failure:\n%s", res.Content)
	}
	// a script that shows nothing is told how to
	res = CodeMode{}.Run(context.Background(), env, map[string]any{"code": "const found = tools.glob('*.go');"})
	if res.IsError || !strings.Contains(res.Content, "It showed nothing") {
		t.Fatalf("no output:\n%s", res.Content)
	}
	// the code may come as script, as models sometimes name it
	res = CodeMode{}.Run(context.Background(), env, map[string]any{"script": "1 + 1"})
	if res.IsError || !strings.HasSuffix(res.Content, "\n2") {
		t.Fatalf("script argument:\n%s", res.Content)
	}
	if res := (CodeMode{}).Run(context.Background(), env, map[string]any{}); !res.IsError {
		t.Fatalf("no code ran: %+v", res)
	}
}

// Only the read-only tools reach the agent; any other name fails in the
// script before it is asked.
func TestCodeModeOnlyReadTools(t *testing.T) {
	f := &fakeNested{}
	env := scriptEnv(t, f)
	for _, name := range []string{"write_file", "edit", "run_shell_command", "agent", "codemode", "verify", "try_checks", "save_memory"} {
		res := CodeMode{}.Run(context.Background(), env, map[string]any{"code": "tools." + name + "({})"})
		if !res.IsError || !strings.Contains(res.Content, name+" cannot be called from a script") {
			t.Errorf("%s: %s", name, res.Content)
		}
	}
	if len(f.calls) != 0 {
		t.Fatalf("refused tools reached the agent: %v", f.calls)
	}
	for _, name := range ScriptTools {
		res := CodeMode{}.Run(context.Background(), env, map[string]any{"code": "tools." + name + "({file_path: 'a', pattern: 'a', query: 'a', url: 'http://127.0.0.1:1/', action: 'symbols'})"})
		if res.IsError && !strings.Contains(res.Content, "does not exist") {
			t.Errorf("%s: %s", name, res.Content)
		}
	}
	if res := (CodeMode{}).Run(context.Background(), &Env{}, map[string]any{"code": "1"}); !res.IsError {
		t.Fatalf("ran without a way to call tools: %+v", res)
	}
}

// The limits hold through the tool: at most 30 calls, and a long output is
// cut for the model with the whole of it kept in a file.
func TestCodeModeLimits(t *testing.T) {
	f := &fakeNested{}
	env := scriptEnv(t, f)
	res := CodeMode{}.Run(context.Background(), env, map[string]any{"code": "for (let i = 0; i < 100; i++) tools.glob('*')"})
	if !res.IsError || !strings.Contains(res.Content, "more than 30 tool calls") || len(f.calls) != 30 {
		t.Fatalf("calls: %d, %s", len(f.calls), res.Content)
	}
	// the result counts the calls that ran, not the one refused
	if !strings.Contains(res.Content, "(30 tool calls in ") {
		t.Fatalf("calls counted: %s", res.Content)
	}
	res = CodeMode{}.Run(context.Background(), env, map[string]any{"code": "for (let i = 0; i < 2000; i++) text('line ' + i)"})
	if res.IsError || len(res.Content) > scriptOutputCap+400 || !strings.Contains(res.Content, "characters cut") {
		t.Fatalf("long output: %d characters\n%s", len(res.Content), res.Content[:200])
	}
	i := strings.Index(res.Content, "the full text is in ")
	if i < 0 {
		t.Fatalf("no file named:\n%s", res.Content[len(res.Content)-200:])
	}
	path := strings.TrimSuffix(strings.TrimSpace(res.Content[i+len("the full text is in "):]), "]")
	b, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(b), "line 1999") || !strings.Contains(string(b), "line 1000") {
		t.Fatalf("the full output was not kept: %v", err)
	}
}
