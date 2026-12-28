package agent

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/commands"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// runScript runs one turn against a scripted model and returns what the
// model was sent at each call.
func runScript(t *testing.T, prompt string, replies []string, setup func(a *Agent, root string)) (*Agent, *recUI, [][]provider.Message) {
	t.Helper()
	var seen [][]provider.Message
	srv := fakeQwen(t, replies, &seen)
	t.Cleanup(srv.Close)
	ui := &recUI{}
	a, root := newTestAgent(t, srv.URL, permission.Full, ui, true)
	if setup != nil {
		setup(a, root)
	}
	if err := a.Run(context.Background(), prompt); err != nil {
		t.Fatal(err)
	}
	return a, ui, seen
}

func guidesFired(ui *recUI) []string {
	ui.mu.Lock()
	defer ui.mu.Unlock()
	var out []string
	for _, e := range ui.events {
		if e.Kind == EvGuide {
			out = append(out, e.Summary)
		}
	}
	return out
}

// noteIn returns the note block at the end of a message ("" when none).
func noteIn(m provider.Message) string {
	s := fmt.Sprint(m.Content)
	if i := strings.Index(s, "\n\n"+session.NoteOpen); i >= 0 {
		return s[i:]
	}
	return ""
}

// userMessages counts the user messages the model was sent.
func userMessages(msgs []provider.Message) int {
	n := 0
	for _, m := range msgs {
		if m.Role == "user" {
			n++
		}
	}
	return n
}

func TestGuideRepeatFailureRidesOnTheToolResult(t *testing.T) {
	failing := call("run_shell_command", map[string]string{"command": "ls /no-such-folder-kyro"})
	_, ui, seen := runScript(t, "list it", []string{failing, failing, failing, "It does not exist."}, nil)
	if n := noteIn(last(seen[1])); n != "" {
		t.Fatalf("no note after the first failure: %q", n)
	}
	n := noteIn(last(seen[2]))
	if last(seen[2]).Role != "tool" || !strings.Contains(n, "has now failed twice with the same result") || !strings.Contains(n, "check its log or status") {
		t.Fatalf("note after the second failure: %s %q", last(seen[2]).Role, n)
	}
	if n := noteIn(last(seen[3])); n != "" {
		t.Fatalf("the note fires once: %q", n)
	}
	for i, req := range seen {
		if u := userMessages(req); u != 1 {
			t.Fatalf("request %d: notes must not add user messages mid-turn (%d user messages)", i, u)
		}
	}
	if got := guidesFired(ui); strings.Join(got, ",") != "repeat-failure" {
		t.Fatalf("guides: %v", got)
	}
}

func TestGuideSameCallAndEmptySearch(t *testing.T) {
	read := call("read_file", map[string]string{"file_path": "a.txt"})
	_, ui, seen := runScript(t, "look", []string{
		read, read, read,
		call("grep_search", map[string]string{"pattern": "zzqqxxnothing"}),
		call("grep_search", map[string]string{"pattern": "qqzzyynothing"}),
		"Not found.",
	}, func(a *Agent, root string) { os.WriteFile(filepath.Join(root, "a.txt"), []byte("hello\n"), 0o644) })
	if n := noteIn(last(seen[2])); n != "" {
		t.Fatalf("two reads are fine: %q", n)
	}
	if n := noteIn(last(seen[3])); !strings.Contains(n, "same call (read_file a.txt) 3 times") {
		t.Fatalf("third read: %q", n)
	}
	if n := noteIn(last(seen[5])); !strings.Contains(n, "last 2 searches found nothing") {
		t.Fatalf("second empty search: %q", n)
	}
	if got := guidesFired(ui); strings.Join(got, ",") != "same-call,empty-search" {
		t.Fatalf("guides: %v", got)
	}
}

func TestGuidePlaceholderAndTestChange(t *testing.T) {
	_, ui, seen := runScript(t, "fix the sum", []string{
		call("run_shell_command", map[string]string{"command": "pytest -q no_such_tests_dir"}),
		call("write_file", map[string]string{"file_path": "new_test.py", "content": "def test_new():\n    assert True\n"}),
		call("read_file", map[string]string{"file_path": "calc_test.py"}),
		call("write_file", map[string]string{"file_path": "calc_test.py", "content": "def test_sum():\n    assert True\n"}),
		call("write_file", map[string]string{"file_path": "calc.py", "content": "def total(xs):\n    # ... existing code ...\n    return 0\n"}),
		call("verify", map[string]string{}),
		"Done.",
	}, func(a *Agent, root string) {
		os.WriteFile(filepath.Join(root, "calc_test.py"), []byte("def test_sum():\n    assert total([1, 2]) == 3\n"), 0o644)
	})
	if n := noteIn(last(seen[2])); n != "" {
		t.Fatalf("a test the model writes in this task is its own: %q", n)
	}
	if n := noteIn(last(seen[4])); !strings.Contains(n, "changed the test file calc_test.py right after the tests failed") {
		t.Fatalf("test change: %q", n)
	}
	if n := noteIn(last(seen[5])); !strings.Contains(n, `placeholder line ("# ... existing code ...")`) {
		t.Fatalf("placeholder: %q", n)
	}
	if got := guidesFired(ui); strings.Join(got, ",") != "test-change,placeholder" {
		t.Fatalf("guides: %v", got)
	}
}

func TestNewPlaceholder(t *testing.T) {
	cases := []struct {
		line string
		want bool
	}{
		{"// ... existing code ...", true},
		{"    // ...rest of the code", true},
		{"# rest of the file unchanged", true},
		{"/* ... rest of implementation ... */", true},
		{"{/* ... existing code ... */}", true},
		{"<!-- ... other methods ... -->", true},
		{"// The rest of the code remains the same", true},
		{"// remaining methods unchanged", true},
		{"function f(...rest) { return rest }", false},
		{"    ...", false},
		{"# ...", false},
		{"// existing users keep their settings", false},
		{"// rest of the handlers come from gen.go", false},
		{"return a...b", false},
	}
	for _, c := range cases {
		got := newPlaceholder(nil, []byte("x := 1\n"+c.line+"\n")) != ""
		if got != c.want {
			t.Errorf("%q: got %v, want %v", c.line, got, c.want)
		}
	}
	if newPlaceholder([]byte("// ... existing code ...\n"), []byte("a\n// ... existing code ...\n")) != "" {
		t.Error("a line the file already had is not new")
	}
}

func TestGuideLargeRemoval(t *testing.T) {
	var long strings.Builder
	for i := range 100 {
		fmt.Fprintf(&long, "line %d\n", i)
	}
	_, _, seen := runScript(t, "trim", []string{
		call("read_file", map[string]string{"file_path": "big.txt"}),
		call("write_file", map[string]string{"file_path": "big.txt", "content": "line 0\nline 1\n"}),
		call("verify", map[string]string{}),
		"Done.",
	}, func(a *Agent, root string) {
		os.WriteFile(filepath.Join(root, "big.txt"), []byte(long.String()), 0o644)
	})
	if n := noteIn(last(seen[2])); !strings.Contains(n, "removed 98 of the 100 lines of big.txt") {
		t.Fatalf("large removal: %q", n)
	}
}

func TestGuideTaskListAndUnfinishedItems(t *testing.T) {
	a, ui, seen := runScript(t, "make three files", []string{
		call("write_file", map[string]string{"file_path": "a.txt", "content": "a"}),
		call("write_file", map[string]string{"file_path": "b.txt", "content": "b"}),
		call("write_file", map[string]string{"file_path": "c.txt", "content": "c"}),
		call("todo_write", map[string]string{"todos": `[{"content":"write a, b, c","status":"completed"},{"content":"update the readme","status":"pending"}]`}),
		call("verify", map[string]string{}),
		"Done.",
		"Done; the readme needs nothing.",
	}, nil)
	for i := range seen {
		if strings.Contains(noteIn(last(seen[i])), "task list") {
			t.Fatalf("no note suggests a task list (it cost steps on the bench): %q", noteIn(last(seen[i])))
		}
	}
	finish := last(seen[6])
	if finish.Role != "user" || !strings.HasPrefix(fmt.Sprint(finish.Content), `[Kyro] Your task list still has unfinished items: "update the readme".`) {
		t.Fatalf("unfinished items: %s %q", finish.Role, finish.Content)
	}
	if len(seen) != 7 {
		t.Fatalf("the finish note is said once: %d calls", len(seen))
	}
	if got := guidesFired(ui); strings.Join(got, ",") != "task-list-open" {
		t.Fatalf("guides: %v", got)
	}
	if !strings.Contains(a.trackingNow(), "[The task list now]\n[x] write a, b, c\n[ ] update the readme") {
		t.Fatalf("tracking: %q", a.trackingNow())
	}
}

func TestGuideFinishSkipsAQuestion(t *testing.T) {
	_, ui, seen := runScript(t, "plan it", []string{
		call("todo_write", map[string]string{"todos": `[{"content":"pick a name","status":"pending"}]`}),
		"Which name do you want?",
	}, nil)
	if len(seen) != 2 || len(guidesFired(ui)) != 0 {
		t.Fatalf("a reply that asks the user ends the turn: %d calls, %v", len(seen), guidesFired(ui))
	}
}

func TestGuideRequestRepeatedInALongTask(t *testing.T) {
	var replies []string
	for i := range 26 {
		replies = append(replies, call("run_shell_command", map[string]string{"command": fmt.Sprintf("echo step %d", i)}))
	}
	replies = append(replies, "Done.")
	_, ui, seen := runScript(t, "count to twenty-six, one echo each", replies, nil)
	n := noteIn(last(seen[25]))
	if !strings.Contains(n, "This task has taken 25 tool calls. The user's request, word for word:\n«count to twenty-six, one echo each»") {
		t.Fatalf("request: %q", n)
	}
	if got := guidesFired(ui); strings.Join(got, ",") != "request" {
		t.Fatalf("guides: %v", got)
	}
}

func TestGuideAtMostTwoAStep(t *testing.T) {
	failing := call("run_shell_command", map[string]string{"command": "ls /no-such-folder-kyro"})
	empty1 := call("grep_search", map[string]string{"pattern": "zzqqxxnothing"})
	empty2 := call("grep_search", map[string]string{"pattern": "qqzzyynothing"})
	read := call("read_file", map[string]string{"file_path": "a.txt"})
	_, ui, seen := runScript(t, "look", []string{
		failing + "\n" + read + "\n" + read,
		failing + "\n" + empty1 + "\n" + empty2 + "\n" + read,
		"Done.",
	}, func(a *Agent, root string) { os.WriteFile(filepath.Join(root, "a.txt"), []byte("hello\n"), 0o644) })
	if n := noteIn(last(seen[2])); strings.Count(n, "\n\n") != 2 {
		t.Fatalf("two notes in the step: %q", n)
	}
	if got := guidesFired(ui); len(got) != 2 || len(seen) != 3 {
		t.Fatalf("two notes; the third is dropped when the model finishes, costing no step: %v, %d calls", got, len(seen))
	}
}

// Built-in guidance is part of Kyro: only the bench's comparison runs go
// without it, and no environment variable turns it off.
func TestGuideOffOnlyForTheBench(t *testing.T) {
	failing := call("run_shell_command", map[string]string{"command": "ls /no-such-folder-kyro"})
	_, ui, seen := runScript(t, "list it", []string{failing, failing, "Gone."}, func(a *Agent, root string) { a.cfg.GuidesOff = true })
	if noteIn(last(seen[2])) != "" || len(guidesFired(ui)) != 0 {
		t.Fatal("a comparison run gives no notes")
	}
	t.Setenv("KYRO_GUIDES", "off")
	_, ui, _ = runScript(t, "list it", []string{failing, failing, "Gone."}, nil)
	if len(guidesFired(ui)) != 1 {
		t.Fatal("KYRO_GUIDES does not turn guidance off")
	}
}

func TestGuideCorrectionOnTheUsersMessage(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{"Done.", "Looking again."}, &seen)
	defer srv.Close()
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	a.Run(context.Background(), "make the button blue")
	if n := noToday(noteIn(last(seen[0]))); n != "" {
		t.Fatalf("no note on a first message but its date: %q", n)
	}
	a.Run(context.Background(), "it still doesn’t work")
	msg := last(seen[1])
	if msg.Role != "user" || !strings.Contains(noteIn(msg), "reproduce the problem and find out why") {
		t.Fatalf("correction: %q", msg.Content)
	}
	if s, ok := session.TypedText(msg.Content); !ok || s != "it still doesn’t work" {
		t.Fatalf("the typed text leaves the note out: %q", s)
	}
	if tt := a.Turns(); tt[1].Text != "it still doesn’t work" {
		t.Fatalf("turn text: %q", tt[1].Text)
	}
}

func TestUserGuidesAndPromptHook(t *testing.T) {
	user := t.TempDir()
	write := func(name, body string) { os.WriteFile(filepath.Join(user, name), []byte(body), 0o644) }
	write("release.md", "---\nwhen: prompt\nmatch: [release, ship]\n---\nReleases go out from main only.")
	write("sql.md", "---\nwhen: files\npaths: [\"*.sql\"]\n---\nMigrations are never edited once committed.")
	write("deploy.md", "---\nwhen: command\nmatch: deploy\n---\nDeploys need the staging check first.")
	write("docs.md", "---\nwhen: finish\npaths: [\"docs/**\"]\n---\nUpdate the docs index.")
	write("plan.md", "---\nwhen: phase\nmatch: [review]\n---\nReview against the issue text.")
	_, ui, seen := runScript(t, "prepare the release", []string{
		call("read_file", map[string]string{"file_path": "q.sql"}),
		call("read_file", map[string]string{"file_path": "q.sql"}),
		call("run_shell_command", map[string]string{"command": "echo deploy"}),
		call("write_file", map[string]string{"file_path": "docs/a.md", "content": "a"}),
		call("verify", map[string]string{}),
		"Done.",
		"Done; index updated.",
	}, func(a *Agent, root string) {
		os.WriteFile(filepath.Join(root, "q.sql"), []byte("select 1;\n"), 0o644)
		a.cfg.Ext = ext.New(root, t.TempDir(), "sh")
		a.cfg.Ext.Guides.Load(user, "")
		a.cfg.Ext.Hooks.Set(config.Hooks{UserPrompt: []config.Hook{{Command: "echo from-the-hook"}}})
	})
	first := last(seen[0])
	if n := noteIn(first); !strings.Contains(n, "The user's guide \"release\":\nReleases go out from main only.") || !strings.Contains(n, "Context from the user's user_prompt hook:\nfrom-the-hook") {
		t.Fatalf("prompt guide and hook: %q", n)
	}
	if n := noteIn(last(seen[1])); !strings.Contains(n, "The user's guide \"sql\" (for q.sql):\nMigrations are never edited once committed.") {
		t.Fatalf("files guide: %q", n)
	}
	if n := noteIn(last(seen[2])); n != "" {
		t.Fatalf("once a turn: %q", n)
	}
	if n := noteIn(last(seen[3])); !strings.Contains(n, "Deploys need the staging check first.") {
		t.Fatalf("command guide: %q", n)
	}
	if f := fmt.Sprint(last(seen[6]).Content); !strings.Contains(f, `[Kyro] The user's guide "docs" (for docs/a.md):`+"\nUpdate the docs index.") {
		t.Fatalf("finish guide: %q", f)
	}
	if got := guidesFired(ui); strings.Join(got, ",") != "user:release,user:sql,user:deploy,user:docs" {
		t.Fatalf("guides: %v", got)
	}
}

func TestIdleCompactWorth(t *testing.T) {
	a, _ := newTestAgent(t, "http://127.0.0.1:1", permission.Full, &recUI{}, true)
	small := []provider.Message{{Role: "user", Content: "hi"}, {Role: "assistant", Content: "hello"}, {Role: "user", Content: "more"}, {Role: "assistant", Content: "ok"}}
	a.LoadMessages(small)
	if a.IdleCompactWorth(15) {
		t.Fatal("a short conversation is not worth compacting")
	}
	big := strings.Repeat("word ", 30000) // about 43k tokens a message
	a.LoadMessages([]provider.Message{{Role: "user", Content: "start"}, {Role: "assistant", Content: big}, {Role: "user", Content: "next"}, {Role: "assistant", Content: big}})
	if !a.IdleCompactWorth(15) {
		t.Fatalf("about 86k tokens of a 262k window is over 15%%: estimate %d", a.estimate())
	}
	if a.IdleCompactWorth(40) {
		t.Fatal("but not over 40%")
	}
}

func TestToolsGlobMatch(t *testing.T) {
	for _, c := range []struct {
		pat, rel string
		want     bool
	}{
		{"*.sql", "db/q.sql", true}, {"**/migrations/**", "db/migrations/001.sql", true},
		{"docs/**", "docs/a.md", true}, {"docs/**", "src/docs.md", false}, {"src/*.go", "src/a/b.go", false},
	} {
		if got := tools.GlobMatch(c.pat, c.rel); got != c.want {
			t.Errorf("%s %s: %v", c.pat, c.rel, got)
		}
	}
}

func last(msgs []provider.Message) provider.Message { return msgs[len(msgs)-1] }

// Two edits of one file that miss their text, and a user's files guide on
// an edit (the edit tool is named "edit").
func TestGuideEditMissesAndFilesGuideOnEdit(t *testing.T) {
	user := t.TempDir()
	os.WriteFile(filepath.Join(user, "cfg.md"), []byte("---\nwhen: files\npaths: [\"*.cfg\"]\n---\nKeep keys sorted."), 0o644)
	_, ui, seen := runScript(t, "change the port", []string{
		call("read_file", map[string]string{"file_path": "notes.txt"}),
		call("edit", map[string]string{"file_path": "notes.txt", "old_string": "port = 8000", "new_string": "port = 9000"}),
		call("edit", map[string]string{"file_path": "notes.txt", "old_string": "port=8000", "new_string": "port=9000"}),
		call("read_file", map[string]string{"file_path": "app.cfg"}),
		call("edit", map[string]string{"file_path": "app.cfg", "old_string": "b = 2", "new_string": "b = 3"}),
		call("verify", map[string]string{}),
		"Done.",
	}, func(a *Agent, root string) {
		os.WriteFile(filepath.Join(root, "notes.txt"), []byte("listen on 8000\n"), 0o644)
		os.WriteFile(filepath.Join(root, "app.cfg"), []byte("a = 1\nb = 2\n"), 0o644)
		a.cfg.Ext = ext.New(root, t.TempDir(), "sh")
		a.cfg.Ext.Guides.Load(user, "")
	})
	if n := noteIn(last(seen[3])); !strings.Contains(n, "Two edits of notes.txt could not find their text") {
		t.Fatalf("edit misses: %q", n)
	}
	if n := noteIn(last(seen[4])); !strings.Contains(n, `The user's guide "cfg" (for app.cfg)`) {
		t.Fatalf("files guide on read: %q", n)
	}
	if got := guidesFired(ui); strings.Join(got, ",") != "edit-misses,user:cfg" {
		t.Fatalf("guides: %v", got)
	}
}

// A command that runs as a subagent keeps its own tool list: /review may run
// git, nothing else.
func TestAgentCommandKeepsItsToolList(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("run_shell_command", map[string]string{"command": "rm -f t.db; sqlite3 t.db .schema"}),
		call("run_shell_command", map[string]string{"command": "git status"}),
		"No findings.",
	}, &seen)
	defer srv.Close()
	ui := &recUI{}
	a, root := newTestAgent(t, srv.URL, permission.Full, ui, true)
	a.SetSubagents(1)
	exec.Command("git", "-C", root, "init", "-q").Run()
	cmds := commands.Load("", "")
	if err := a.RunCommand(context.Background(), cmds["review"], ""); err != nil {
		t.Fatal(err)
	}
	if r := fmt.Sprint(last(seen[1]).Content); !strings.Contains(r, "the shell runs only commands that start with git") {
		t.Fatalf("the reviewer may not run other commands: %q", r)
	}
	if first := fmt.Sprint(seen[0][len(seen[0])-1].Content); !strings.Contains(first, "What /review lets you use") || !strings.Contains(first, "run_shell_command (git only)") {
		t.Fatalf("the reviewer is told its limits before it starts: %q", first)
	}
	if r := fmt.Sprint(last(seen[2]).Content); !strings.Contains(r, "exit_code: 0") {
		t.Fatalf("git is allowed: %q", r)
	}
}

// /plan writes the plan and nothing else.
func TestPlanCommandWritesOnlyPlans(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "main.go", "content": "package main\n"}),
		call("write_file", map[string]string{"file_path": ".kyro/plans/units.md", "content": "# Units\n"}),
		call("run_shell_command", map[string]string{"command": "cat README.md"}),
		"Plan written.",
	}, &seen)
	defer srv.Close()
	a, root := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	if err := a.RunCommand(context.Background(), commands.Load("", "")["plan"], "add --units"); err != nil {
		t.Fatal(err)
	}
	first := fmt.Sprint(seen[0][len(seen[0])-1].Content)
	for _, want := range []string{"What /plan lets you use", "run_shell_command (git or ls only)", "Read a file with read_file (not cat", "you may write only .kyro/plans/*.md;", "Not in /plan: "} {
		if !strings.Contains(first, want) {
			t.Fatalf("the limits are told before the work starts: missing %q in %q", want, first)
		}
	}
	if r := fmt.Sprint(last(seen[1]).Content); !strings.Contains(r, "Refused: /plan may write only .kyro/plans/*.md; main.go is not one of them.") {
		t.Fatalf("code is refused: %q", r)
	}
	if r := fmt.Sprint(last(seen[3]).Content); !strings.Contains(r, "Not allowed: cat README.md. Instead, read a file with read_file") {
		t.Fatalf("a refused cat names the tool to use: %q", r)
	}
	if _, err := os.Stat(filepath.Join(root, "main.go")); err == nil {
		t.Fatal("main.go was written")
	}
	if b, _ := os.ReadFile(filepath.Join(root, ".kyro/plans/units.md")); string(b) != "# Units\n" {
		t.Fatal("the plan is written")
	}
	if a.State().Unverified() {
		t.Fatal("a plan leaves nothing to verify")
	}
}

// Git work goes through the git skill.
func TestGuideGitSkill(t *testing.T) {
	setup := func(a *Agent, root string) {
		a.cfg.Ext = ext.New(root, t.TempDir(), "sh")
		a.cfg.Ext.Skills.Load(t.TempDir(), "")
		exec.Command("git", "-C", root, "init", "-q").Run()
	}
	_, ui, seen := runScript(t, "commit this and push it", []string{"Done."}, setup)
	if n := noteIn(last(seen[0])); !strings.Contains(n, "Load the git skill (skill tool, name git)") {
		t.Fatalf("on the message: %q", n)
	}
	_, ui, seen = runScript(t, "tidy the readme", []string{
		call("run_shell_command", map[string]string{"command": "git commit -m tidy"}),
		"Done.",
	}, setup)
	if n := noteIn(last(seen[1])); !strings.Contains(n, "committing or pushing without the git skill") {
		t.Fatalf("on the command: %q", n)
	}
	_, ui, _ = runScript(t, "commit it", []string{
		call("skill", map[string]string{"name": "git"}),
		call("run_shell_command", map[string]string{"command": "git commit -m x"}),
		"Done.",
	}, setup)
	if got := guidesFired(ui); len(got) != 1 {
		t.Fatalf("once the skill is loaded, no more notes: %v", got)
	}
	_, ui, _ = runScript(t, "add a section on release notes to the docs", []string{"Done."}, setup)
	if len(guidesFired(ui)) != 0 {
		t.Fatal("ordinary words are not git work")
	}
}

// Only the user's own words choose a turn-start note: /plan's built-in steps
// mention commits, which is not a request for git work.
func TestTurnStartNotesReadTheUsersWords(t *testing.T) {
	s := &weekServer{}
	a, root := newTestAgent(t, s.serve(t).URL, permission.Auto, &recUI{}, true)
	a.cfg.Ext = ext.New(root, t.TempDir(), "sh")
	a.cfg.Ext.Skills.Load(t.TempDir(), "") // the built-in git skill
	if got := a.guideTurnStart(nil, "[/plan] Plan this work: add a delete command\n\n1. Read the recent commits (git log -n 20 --oneline).", "/plan add a delete command", 0); strings.Contains(got, "git skill") {
		t.Fatalf("the command's own text chose a note: %q", got)
	}
	if got := a.guideTurnStart(nil, "commit this work", "commit this work", 0); !strings.Contains(got, "Load the git skill") {
		t.Fatalf("the user's words: %q", got)
	}
}

func TestGitWorkIsTheVerbAskedFor(t *testing.T) {
	for _, yes := range []string{"commit this work", "Commit and push.", "fix the typo and commit", "please push", "can you rebase on main",
		"run git push", "make a commit for it", "open a pull request", "open a PR for this", "then push it", "push it to github"} {
		if !gitWork.MatchString(yes) {
			t.Errorf("should match %q", yes)
		}
	}
	for _, no := range []string{"review the last commit (git show HEAD)", "what did the previous commit change?", "explain this commit message",
		"the push notification is broken", "fix the pull-up menu", "summarise the latest commits"} {
		if gitWork.MatchString(no) {
			t.Errorf("should not match %q", no)
		}
	}
}

// /plan may look at where the project's own checks stand, nothing more.
func TestPlanRunsOnlyTheProjectsChecks(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("verify", map[string]string{}),
		call("verify", map[string]string{"checks": `["rm -rf build && make"]`}),
		"Looked.",
	}, &seen)
	defer srv.Close()
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	if err := a.RunCommand(context.Background(), commands.Load("", "")["plan"], "x"); err != nil {
		t.Fatal(err)
	}
	if first := fmt.Sprint(seen[0][len(seen[0])-1].Content); !strings.Contains(first, "verify (the project's own checks only, with no checks given)") {
		t.Fatalf("told up front: %q", first)
	}
	if r := fmt.Sprint(last(seen[1]).Content); strings.Contains(r, "Refused") {
		t.Fatalf("the project's checks run: %q", r)
	}
	if r := fmt.Sprint(last(seen[2]).Content); !strings.Contains(r, "Refused: in /plan, verify runs the project's own checks only") {
		t.Fatalf("custom checks are refused: %q", r)
	}
}

// Approved in /plan to be built, the command's limits end for the rest of
// the turn; kept for later, they hold. Either way none is left after it.
func TestApprovedPlanLiftsThePlanLimits(t *testing.T) {
	for then, lifted := range map[string]bool{"now": true, "workflow": true, "keep": false} {
		var seen [][]provider.Message
		srv := fakeQwen(t, []string{
			call("write_file", map[string]string{"file_path": ".kyro/plans/units.md", "content": "# Units\n"}),
			call("approve_plan", map[string]string{"plan_file": ".kyro/plans/units.md", "then": then}),
			call("write_file", map[string]string{"file_path": "main.go", "content": "package main\n"}),
			"Done.",
		}, &seen)
		a, root := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
		if err := a.RunCommand(context.Background(), commands.Load("", "")["plan"], "add --units"); err != nil {
			t.Fatal(err)
		}
		srv.Close()
		if r := fmt.Sprint(last(seen[2]).Content); strings.Contains(r, "The limits of /plan end here: every tool is yours again.") != lifted || !strings.Contains(r, "The user approved .kyro/plans/units.md") {
			t.Fatalf("%s: approve_plan: %q", then, r)
		}
		write := fmt.Sprint(last(seen[3]).Content)
		if _, err := os.Stat(filepath.Join(root, "main.go")); (err == nil) != lifted || strings.Contains(write, "Refused: /plan may write only") == lifted {
			t.Fatalf("%s: main.go after the approval: %q", then, write)
		}
		if a.turnCmd != "" || a.turnTools != nil || a.env.Command != "" || a.env.LiftLimits != nil || a.lifted.Load() {
			t.Fatalf("%s: limits left after the command", then)
		}
	}
}

// A reply that ends by announcing work it does not do is caught; closing
// words, questions and offers that wait for the user are not.
func TestAnnouncedWork(t *testing.T) {
	for _, s := range []string{
		"I'll start by exploring the project structure to understand what we're working with. Let me check the files",
		"Let me check the tests.",
		"Now I'll run the suite:",
		"OK, let me look at store.py",
		"Found the bug. I'm going to fix it in cli.py.",
	} {
		if !announcesWork(s) {
			t.Errorf("announces work: %q", s)
		}
	}
	for _, s := range []string{
		"Added the command; all 12 tests pass.",
		"Let me know if you want anything else.",
		"Not done: the commit. Say the word and I'll commit it.",
		"If you like, I'll add tests for the empty store.",
		"Should I run the full suite now?",
		"Done. I'll leave the README as it is, since nothing in it changes.",
		"Let me check the files? No: they are fine.",
	} {
		if announcesWork(s) {
			t.Errorf("does not announce work: %q", s)
		}
	}
}

// Told once, the model carries on; it is not told twice in a turn.
func TestAnnouncedWorkIsToldOnce(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		"I'll start by exploring the project. Let me check the files",
		call("glob", map[string]string{"pattern": "*"}),
		"Let me check the files",
	}, &seen)
	defer srv.Close()
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	if err := a.Run(context.Background(), "add a done command"); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 3 || !strings.Contains(fmt.Sprint(seen[1]), "you called no tool, so nothing happened") {
		t.Fatalf("told once, then it carried on (%d requests)", len(seen))
	}
}
