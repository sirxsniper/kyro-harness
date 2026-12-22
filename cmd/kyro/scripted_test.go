package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
)

func TestScriptedFlags(t *testing.T) {
	f, err := parseFlags([]string{"-p", "count", "--allow", "edit", "--allow", "run_shell_command(go test*)", "--deny", "web_fetch",
		"--instructions", " Be brief. ", "--mcp", "m.json", "--name", " nightly ", "--schema", "s.json"})
	if err != nil || strings.Join(f.script.allow, "|") != "edit|run_shell_command(go test*)" || strings.Join(f.script.deny, "|") != "web_fetch" ||
		f.script.instructions != "Be brief." || f.script.mcp != "m.json" || f.script.name != "nightly" || f.script.schema != "s.json" || f.script.noSave {
		t.Fatalf("%+v %v", f, err)
	}
	for _, ok := range [][]string{{"--no-save", "-p", "x"}, {"-c", "--name", "n", "-p", "x"}, {"--schema", "s", "-p", "/goal resume"},
		{"--schema", "s", "-p", "/goal stop the crash"}, {"--schema", "s", "-p", "/goals"}} {
		if _, err := parseFlags(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--schema", "s.json"}, `--schema goes with -p: kyro -p "task" --schema <file>`},
		{[]string{"--allow", "edit", "fix it"}, "--allow goes with -p"},
		{[]string{"--no-save", "-c"}, `--no-save goes with -p: kyro -p "task" --no-save`},
		{[]string{"--name", "x", "sessions"}, "--name goes with -p"},
		{[]string{"--rc", "--instructions", "x", "hello"}, "--instructions goes with -p"},
		{[]string{"--rpc", "--mcp", "m.json"}, "--mcp is for a kyro -p run: leave out --rpc."},
		{[]string{"-p", "x", "--no-save", "--name", "n"}, "--no-save leaves no session to name"},
		{[]string{"-p", "x", "--no-save", "-c"}, "--no-save is for a new session"},
		{[]string{"-p", "x", "--no-save", "--resume", "2"}, "--no-save is for a new session"},
		{[]string{"-p", "x", "--name", " "}, "--name is empty."},
		{[]string{"-p", "x", "--schema", ""}, "--schema is empty."},
		{[]string{"-p", "x", "--name", "a\nb"}, "--name is one line."},
		{[]string{"-p", "/goal status", "--schema", "s"}, "Kyro answers /goal status itself."},
		{[]string{"-p", "/goal", "--schema", "s"}, "Kyro answers /goal itself."},
	} {
		if _, err := parseFlags(c.args); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: %v, want %q", c.args, err, c.want)
		}
	}
}

// loaded is the options as a run in the current folder reads them.
func loaded(t *testing.T, host string, args ...string) (*scripted, error) {
	t.Helper()
	f, err := parseFlags(append([]string{"-p", "x"}, args...))
	if err != nil {
		t.Fatalf("%q: %v", args, err)
	}
	return &f.script, f.script.load(host)
}

func TestScriptedLoad(t *testing.T) {
	t.Chdir(t.TempDir())
	writeTestFile(t, "rules.md", "\xef\xbb\xbf\n# House rules\nBe brief.\n")
	writeTestFile(t, "empty.md", " \n")
	writeTestFile(t, "pic.png", "\x89PNG\x00\x01")
	writeTestFile(t, "big.md", strings.Repeat("word ", 20000))
	writeTestFile(t, "kyro.json", `{"mcp_servers": {"docs": {"command": "docs-server", "args": ["-v"]}, "issues": {"url": "https://example.com/mcp"}}}`)
	writeTestFile(t, "other.json", `{"mcpServers": {"docs": {"command": "docs-server"}}}`)
	writeTestFile(t, "none.json", `{"servers": {}}`)
	writeTestFile(t, "half.json", `{"mcp_servers": {"docs": {"args": ["x"]}}}`)
	writeTestFile(t, "broken.json", `{"mcp_servers": {"docs": {"env": {"TOKEN": "hunter2"}, "command": 3}}}`)
	writeTestFile(t, "schema.json", `{"type": "object", "required": ["n"]}`)
	writeTestFile(t, "badschema.json", `{"type": "text"}`)

	s, err := loaded(t, "", "--instructions", "rules.md", "--mcp", "kyro.json", "--schema", "schema.json", "--deny", " web_fetch ")
	if err != nil {
		t.Fatal(err)
	}
	if sys := s.system(); !strings.HasPrefix(sys, "\n\n# Instructions for this run\n\n# House rules\nBe brief.\n\n# The answer of this run") {
		t.Errorf("the system prompt's end: %q", sys)
	}
	if len(s.servers) != 2 || s.servers["docs"].Args[0] != "-v" || s.servers["issues"].URL == "" || s.deny[0] != "web_fetch" {
		t.Errorf("%+v", s)
	}
	off := false
	if err := s.clash(map[string]config.MCPServer{"docs": {Command: "x", Enabled: &off}, "more": {Command: "y"}}); err != nil {
		t.Errorf("a server switched off takes no name: %v", err)
	}
	if err := s.clash(map[string]config.MCPServer{"docs": {Command: "x"}}); err == nil || !strings.Contains(err.Error(), `named "docs"`) {
		t.Errorf("two servers of one name: %v", err)
	}
	if s, err = loaded(t, "", "--instructions", "Answer in French.", "--mcp", "other.json"); err != nil || s.text != "Answer in French." || s.servers["docs"].Command != "docs-server" {
		t.Errorf("%+v %v", s, err)
	}
	if s, err = loaded(t, ""); err != nil || s.system() != "" {
		t.Errorf("no options add nothing: %q %v", s.system(), err)
	}
	if s, err = loaded(t, "Me@Box:/srv", "--allow", "@me@box run_shell_command(uptime)"); err != nil {
		t.Errorf("a rule for the host: %v", err)
	}

	for _, c := range []struct{ flag, value, want string }{
		{"--instructions", "rules.txt", "there is no file rules.txt"},
		{"--instructions", ".", ". is a folder"},
		{"--instructions", "empty.md", "empty.md is empty"},
		{"--instructions", "pic.png", "not a text file"},
		{"--instructions", "big.md", "64 KB is the most"},
		{"--mcp", "gone.json", "--mcp gone.json: "},
		{"--mcp", "none.json", "names no server under mcp_servers"},
		{"--mcp", "half.json", `the server "docs" has neither a command nor a url`},
		{"--mcp", "broken.json", "it cannot be read as"},
		{"--schema", "gone.json", "--schema gone.json: "},
		{"--schema", "badschema.json", `there is no type "text"`},
		{"--allow", "Bash(ls)", "its own is run_shell_command"},
		{"--deny", "", "it is empty"},
	} {
		_, err := loaded(t, "", c.flag, c.value)
		if err == nil || !strings.Contains(err.Error(), c.want) || !strings.HasPrefix(err.Error(), c.flag) || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s %q: %v, want %q", c.flag, c.value, err, c.want)
		}
	}
}

// --deny wins over --allow, and no rule of the command line reaches what
// Kyro always guards.
func TestScriptedRulesKeepTheGuards(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	s, err := loaded(t, "", "--allow", "run_shell_command", "--allow", "edit", "--allow", "write_file", "--allow", "read_file", "--deny", "run_shell_command(git push*)")
	if err != nil {
		t.Fatal(err)
	}
	c := &permission.Checker{Root: t.TempDir(), Mode: permission.Ask, KyroHome: config.Dir(), Rules: permission.Rules{Allow: s.allow, Deny: s.deny}}
	shell := func(line string) permission.Decision {
		return c.Tool("run_shell_command", map[string]any{"command": line}).Decision
	}
	file := func(tool, path string) permission.Decision {
		return c.Tool(tool, map[string]any{"file_path": path, "content": "x", "old_string": "a", "new_string": "b"}).Decision
	}
	for _, v := range []struct {
		what      string
		got, want permission.Decision
	}{
		{"npm install", shell("npm install"), permission.Allow},
		{"an edit", file("edit", "main.go"), permission.Allow},
		{"git push", shell("git push origin main"), permission.Deny},
		{"git push in a chain", shell("npm install && git push"), permission.Deny},
		{"rm -rf /", shell("rm -rf /"), permission.Deny},
		{"deleting KYRO.md", shell("rm KYRO.md"), permission.Deny},
		{"writing KYRO.md", file("write_file", "KYRO.md"), permission.AskUser},
		{"editing .kyro", file("edit", ".kyro/settings.json"), permission.AskUser},
		{"reading the sign-ins", file("read_file", filepath.Join(config.Dir(), "keys.json")), permission.AskUser},
	} {
		if v.got != v.want {
			t.Errorf("%s: %v, want %v", v.what, v.got, v.want)
		}
	}
}

// schemaConfig is a run whose answer is {"n": <whole number>}.
func schemaConfig(t *testing.T, replies ...string) agent.Config {
	cfg := goalConfig(t, replyServer(t, replies).URL, 5)
	cfg.Checks = nil
	var err error
	if cfg.Answer, err = agent.ParseAnswerSchema([]byte(`{"type": "object", "properties": {"n": {"type": "integer"}}, "required": ["n"]}`)); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestSchemaRuns(t *testing.T) {
	code := func(err error) int { c, _ := exitStatus(err); return c }
	for _, c := range []struct {
		name    string
		replies []string
		code    int
		stdout  string
		stderr  []string // parts of it; the first is the retry's notice
	}{
		{"fits", []string{`{"n": 3}`, "never asked"}, 0, "{\"n\": 3}\n", nil},
		{"in a code fence", []string{"```json\n{\"n\": 3}\n```", "never asked"}, 0, "{\"n\": 3}\n", nil},
		{"on the second try", []string{"There are 3.", `{"n": 3}`}, 0, "{\"n\": 3}\n", []string{"asks for it once more"}},
		{"never", []string{`{"n": "3"}`, `{"n": 3.5}`, `{"n": 3}`}, 8, "{\"n\": 3.5}\n",
			[]string{"asks for it once more: n must be an integer", "! The answer does not fit the schema: n must be an integer, not 3.5"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			var err error
			out, errs := captured(t, func() { err = runHeadless(schemaConfig(t, c.replies...), "count", nil, false, nil) })
			if code(err) != c.code || out != c.stdout {
				t.Errorf("text: code %d, stdout %q", code(err), out)
			}
			for _, want := range c.stderr {
				if !strings.Contains(errs, want) {
					t.Errorf("stderr lacks %q: %s", want, errs)
				}
			}
			if c.stderr == nil && strings.Contains(errs, "schema") {
				t.Errorf("stderr: %s", errs)
			}

			check := func(kind string, err error, res map[string]any) {
				t.Helper()
				ans, _ := json.Marshal(res["answer"])
				wrong, _ := res["schema_errors"].([]any)
				if code(err) != c.code || (c.code == 0) != (string(ans) == `{"n":3}` && res["schema_errors"] == nil) ||
					(c.code == 8) != (len(wrong) == 1 && res["answer"] == nil) {
					t.Errorf("%s: code %d, %v", kind, code(err), res)
				}
			}
			out, _ = captured(t, func() { err = runHeadless(schemaConfig(t, c.replies...), "count", nil, true, nil) })
			var res map[string]any
			if json.Unmarshal([]byte(out), &res) != nil {
				t.Fatalf("not JSON: %s", out)
			}
			check("json", err, res)
			var lines bytes.Buffer
			err = runStreamJSON(schemaConfig(t, c.replies...), "count", nil, nil, &lines)
			res, _ = resultLine(t, &lines)
			check("stream-json", err, res)
		})
	}

	// A run stopped before it answered: an answer the session already had
	// is not this run's, and nothing more is asked.
	ctx, stop := context.WithCancel(context.Background())
	stop()
	a := agent.New(schemaConfig(t), &headlessUI{quiet: true})
	a.LoadMessages([]provider.Message{{Role: "user", Content: "count"}, {Role: "assistant", Content: `{"n": 3}`}})
	ans := takeAnswer(ctx, a, schemaConfig(t).Answer, &task{}, func() string { return "" }, func() error { return nil })
	if code(ans.end(nil)) != 8 || len(ans.wrong) != 1 || !strings.Contains(ans.wrong[0], "there is no answer") || len(a.Messages()) != 2 {
		t.Errorf("stopped: %+v, %d messages", ans, len(a.Messages()))
	}

	// A goal that is not met has no answer to ask for again: code 4.
	cfg := schemaConfig(t)
	var err error
	out, _ := captured(t, func() { err = runHeadless(cfg, "/goal go test passes", nil, true, nil) })
	if code(err) != 4 || strings.Contains(out, "schema_errors") || strings.Contains(out, `"answer"`) {
		t.Errorf("a goal not met: code %d, %s", code(err), out)
	}
}

// A whole kyro -p with the options: the rules decide, the session has its
// name or no file, the model is told the instructions and the schema, and
// the settings stay as they were.
func TestScriptedRun(t *testing.T) {
	var mu sync.Mutex
	var system string
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			fmt.Fprint(w, `{"data": [{"id": "qwen3.8-flash-next", "context_length": 262144}]}`)
			return
		}
		if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
			http.NotFound(w, r)
			return
		}
		var req struct {
			Messages []provider.Message `json:"messages"`
		}
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &req)
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		calls := []string{"mkdir made", "mkdir unasked", "mkdir made-not"}
		if n < len(calls) {
			system = fmt.Sprint(req.Messages[0].Content)
			args, _ := json.Marshal(fmt.Sprintf(`{"command": %q}`, calls[n]))
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"c%d\",\"function\":{\"name\":\"run_shell_command\",\"arguments\":%s}}]}}]}\n\n", n, args)
		} else {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"{\\\"n\\\": 1}\"}}]}\n\n")
		}
		n++
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	home, project := t.TempDir(), t.TempDir()
	t.Setenv("KYRO_HOME", home)
	settings := `{"providers": [{"name": "fake", "base_url": "` + srv.URL + `/v1"}], "model": {"provider": "fake", "model": "qwen3.8-flash-next"}}`
	writeTestFile(t, filepath.Join(home, "settings.json"), settings)
	writeTestFile(t, filepath.Join(project, "s.json"), `{"required": ["n"]}`)
	t.Chdir(project)
	oldArgs := os.Args
	defer func() { os.Args = oldArgs }()
	start := func(args ...string) string {
		t.Helper()
		mu.Lock()
		n = 0
		mu.Unlock()
		os.RemoveAll("made")
		os.Args = append([]string{"kyro", "--trust", "-p", "make the folder", "--allow", "run_shell_command(mkdir made*)",
			"--deny", "run_shell_command(mkdir made-not)", "--instructions", "Say it in one line.", "--schema", "s.json"}, args...)
		var err error
		out, errs := captured(t, func() { err = run() })
		if err != nil || out != "{\"n\": 1}\n" {
			t.Fatalf("run: %v\n%s\n%s", err, out, errs)
		}
		return errs
	}
	exists := func(path string) bool { _, err := os.Stat(path); return err == nil }

	errs := start("--name", "nightly count")
	if !exists("made") || exists("unasked") || exists("made-not") || !strings.Contains(errs, "needs approval") || !strings.Contains(errs, "blocked") {
		t.Errorf("made %v, unasked %v, made-not %v\n%s", exists("made"), exists("unasked"), exists("made-not"), errs)
	}
	if i := strings.Index(system, "# Instructions for this run\n\nSay it in one line.\n\n# The answer of this run"); i < 0 {
		t.Errorf("the system prompt ends with %q", system[max(0, len(system)-400):])
	}
	logs := func() []string {
		l, _ := filepath.Glob(filepath.Join(home, "sessions", "*", "*.jsonl"))
		return l
	}
	saved := logs()
	if len(saved) != 1 {
		t.Fatalf("the sessions saved: %v", saved)
	}
	if ev, ok := session.LastEvent(saved[0], "name"); !ok || !strings.Contains(string(ev), "nightly count") {
		t.Errorf("the session's name: %s", ev)
	}
	start("--no-save")
	if after := logs(); len(after) != 1 {
		t.Errorf("--no-save left a session: %v", after)
	}
	if b, _ := os.ReadFile(filepath.Join(home, "settings.json")); strings.Contains(string(b), "mkdir") {
		t.Errorf("the rules were saved: %s", b)
	}
}
