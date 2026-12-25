package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// toFinalChecks builds index.php in a workflow on a git project, goes
// through the critique and the review with nothing confirmed, and passes
// verify in the final checks.
func toFinalChecks(t *testing.T, env *Env) {
	t.Helper()
	env.Checks = []string{"test -f index.php"}
	wf := WorkflowTool{}
	startBuild(t, env, map[string]any{"goal": "g"})
	run(t, env, WriteFile{}, map[string]any{"file_path": "index.php", "content": "<?php echo 2;\n"})
	run(t, env, Verify{}, nil)
	for _, p := range []string{"critique", "review", "final_checks"} {
		if r := run(t, env, wf, map[string]any{"action": "advance", "phase": p, "result": p + " result", "confirmed": []any{}}); r.IsError {
			t.Fatalf("%s: %s", p, r.Content)
		}
	}
	if r := run(t, env, Verify{}, nil); r.IsError {
		t.Fatalf("final checks: %s", r.Content)
	}
}

// shell runs a command with run_shell_command; it must exit 0.
func shell(t *testing.T, env *Env, command string) Result {
	t.Helper()
	r := run(t, env, RunShell{}, map[string]any{"command": command})
	if !strings.Contains(r.Content, "exit_code: 0") {
		t.Fatalf("%s: %s", command, r.Content)
	}
	return r
}

// The final checks compare the files' content: a file a background job
// made and a command deleted, and a file a command changed and another put
// back, are no change, and the work stays proven as their verify left it.
func TestFinalChecksCompareContent(t *testing.T) {
	root := gitProject(t, map[string]string{"index.php": "<?php echo 1;\n"})
	env := diffEnv(t, root)
	toFinalChecks(t, env)
	write(t, root, "seed.txt", "made by a background job\n") // no tool saw it
	shell(t, env, "rm -f seed.txt")
	shell(t, env, `cp index.php "$KYRO_TMP/index.php" && echo '// tried' >> index.php`)
	shell(t, env, `cp "$KYRO_TMP/index.php" index.php`)
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "done"}); r.IsError {
		t.Fatalf("nothing changed in the final checks: %s", r.Content)
	}
	if w := env.State.Workflow; w.Phase != "done" || w.Stopped != "" {
		t.Fatalf("%+v", w)
	}
	if env.State.Unverified() || len(env.State.Evidence) == 0 {
		t.Fatalf("the work is proven as the verify left it: unverified %v, evidence %v", env.State.Unverified(), env.State.Evidence)
	}
	for _, f := range env.State.ChangedFiles() {
		if strings.HasSuffix(f, "seed.txt") {
			t.Fatalf("a file made and deleted again is no changed file: %v", env.State.ChangedFiles())
		}
	}
}

// The project's data a command changes as the program at work (a server
// answering it, a reset) is no change in the final checks, even left in
// place; data a command writes by name, with something in it, is.
func TestFinalChecksLeaveTheProjectsData(t *testing.T) {
	root := gitProject(t, map[string]string{"index.php": "<?php echo 1;\n", "vote.php": "<?php file_put_contents(__DIR__ . '/votes.json', '{}');\n"})
	env := diffEnv(t, root)
	toFinalChecks(t, env)
	answer(t, env, "votes.json", `{"a": 1}`)
	if r := shell(t, env, `printf '{}' > votes.json`); strings.Contains(r.Content, "changed project files") {
		t.Fatalf("data is not told of: %s", r.Content)
	}
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "done"}); r.IsError {
		t.Fatalf("data is no change: %s", r.Content)
	}

	root = gitProject(t, map[string]string{"index.php": "<?php echo json_decode(file_get_contents('poll.json'))->question;\n", "poll.json": `{"question":"Best pizza?"}`})
	env = diffEnv(t, root)
	toFinalChecks(t, env)
	if r := shell(t, env, `printf '{"question":"Worst pizza?"}' > poll.json`); !strings.Contains(r.Content, "This command changed project files: poll.json.") {
		t.Fatalf("data written by name is told of: %s", r.Content)
	}
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "done"}); !r.IsError || !strings.Contains(r.Content, "poll.json (changed, last by run_shell_command") {
		t.Fatalf("data written by name is a change: %s", r.Content)
	}
}

// answer writes a data file as a server answering a request does: by a
// command that does not name it.
func answer(t *testing.T, env *Env, name, body string) {
	t.Helper()
	script := filepath.Join(ScratchDir(env), "answer.sh")
	os.WriteFile(script, []byte(fmt.Sprintf("printf '%%s' '%s' > %s\n", body, name)), 0o644)
	shell(t, env, `sh "$KYRO_TMP/answer.sh"`)
}

// A change in the final checks stops the workflow with each file named,
// with what changed it: the command's, and one no call made (a background
// job's). The command's result already says to put it back.
func TestFinalChecksNameWhatChanged(t *testing.T) {
	root := gitProject(t, map[string]string{"index.php": "<?php echo 1;\n"})
	env := diffEnv(t, root)
	toFinalChecks(t, env)
	r := shell(t, env, `echo '<?php echo 3;' > index.php`)
	if !strings.Contains(r.Content, "This command changed project files: index.php. The final checks only verify: put them back") {
		t.Fatalf("the command is told: %s", r.Content)
	}
	write(t, root, "extra.css", "p{}\n")
	r = run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "done"})
	for _, want := range []string{
		"files changed in the final checks, which only verify: ",
		"index.php (changed, last by run_shell_command `echo '<?php echo 3;' > index.php`)",
		"extra.css (made, by no call of yours (a background job, a server or an agent))",
		"Tell the user each file that changed and what changed it",
	} {
		if !r.IsError || !strings.Contains(r.Content, want) {
			t.Fatalf("want %q in: %s", want, r.Content)
		}
	}
	if w := env.State.Workflow; w.Stopped != FinalChecksFailed {
		t.Fatalf("%+v", w)
	}
}

// A data file the project's code reads, changed by a command as the
// program at work (the server answering a request, a reset to [], its
// removal), is no change of the work to prove; one a command writes by
// name with something in it is, as is one changed with write_file, a file
// no code names and one the code imports.
func TestCommandWrittenDataIsNoChange(t *testing.T) {
	root := gitProject(t, map[string]string{
		"api.php": "<?php $f = __DIR__ . '/notes.json';\n",
		"app.js":  "import rows from './rows.json';\n",
	})
	env := diffEnv(t, root)
	env.Checks = []string{"test -f api.php"}
	run(t, env, WriteFile{}, map[string]any{"file_path": "api.php", "content": "<?php $f = __DIR__ . '/notes.json'; echo 1;\n"})
	run(t, env, Verify{}, nil)
	if env.State.Unverified() {
		t.Fatal("verified")
	}
	answer(t, env, "notes.json", `[{"id": 1}]`)
	shell(t, env, `printf '[]\n' > notes.json`)
	if env.State.Unverified() {
		t.Fatalf("the program's data is no change: %v", env.State.SinceProof())
	}
	run(t, env, TodoWrite{}, map[string]any{"todos": []any{map[string]any{"content": "api", "status": "in_progress"}}})
	if r := run(t, env, TodoWrite{}, map[string]any{"todos": []any{map[string]any{"content": "api", "status": "completed"}}}); strings.Contains(r.Content, "held") {
		t.Fatalf("no hold for data: %s", r.Content)
	}
	for _, c := range []string{`printf '[1]' > rows.json`, `printf '[1]' > orphan.json`} {
		env := diffEnv(t, gitProject(t, map[string]string{"app.js": "import rows from './rows.json';\n"}))
		shell(t, env, c)
		if !env.State.Unverified() {
			t.Fatalf("%s is a change", c)
		}
	}
	for _, c := range []string{`printf '["Changed?"]\n' > questions.json`, `cp "$KYRO_TMP/questions.json" questions.json`, `cp "$KYRO_TMP/questions.json" .`, `echo '["x"]' | tee questions.json`} {
		env := diffEnv(t, gitProject(t, map[string]string{"quiz.py": "import json\nprint(json.load(open('questions.json')))\n", "questions.json": `["What is 1+1?"]`}))
		env.Checks = []string{"grep -q 'What is' questions.json"}
		os.WriteFile(filepath.Join(ScratchDir(env), "questions.json"), []byte(`["Seeded?"]`), 0o644)
		run(t, env, Verify{}, nil)
		shell(t, env, c)
		if !env.State.Unverified() {
			t.Fatalf("data written by name is a change: %s", c)
		}
	}
	run(t, env, ReadFile{}, map[string]any{"file_path": "notes.json"})
	if r := run(t, env, WriteFile{}, map[string]any{"file_path": "notes.json", "content": "[{\"id\": 2}, {\"id\": 3}, {\"id\": 4}]\n"}); r.IsError {
		t.Fatal(r.Content)
	}
	if !env.State.Unverified() {
		t.Fatal("data written with write_file is a change")
	}
}

// The files a command writes by name, as it names them.
func TestWrittenNames(t *testing.T) {
	for command, want := range map[string]string{
		`printf '[]\n' > data/notes.json`:                  "notes.json",
		`echo x >>log.txt 2>/dev/null`:                     "log.txt",
		`echo '[1]' | tee -a a.json b.json`:                "a.json b.json",
		`sed -i 's/x/y/' poll.json`:                        "poll.json",
		`sed 's/x/y/' poll.json > out.json`:                "out.json",
		`cp -f seed/votes.json votes.json && rm -f x.json`: "votes.json",
		`cp seed/votes.json seed/poll.json web/`:           "poll.json votes.json",
		`Set-Content -Path notes.json -Value '[]'`:         "notes.json",
		`curl -fsS -X POST localhost:8100/vote.php`:        "",
		`rm -f votes.json`:                                 "",
		`php -r "file_put_contents('a.json', '[]');"`:      "",
	} {
		var got []string
		for n := range writtenNames(command) {
			got = append(got, n)
		}
		slices.Sort(got)
		if strings.Join(got, " ") != want {
			t.Errorf("%s: %q, want %q", command, got, want)
		}
	}
}

// A critic changes nothing in the project: a command of its own that did
// fails, names the files and is noted for its report. The main agent is
// told the same of a command in the critique.
func TestCriticChangesNothing(t *testing.T) {
	root := gitProject(t, map[string]string{"vote.php": "<?php file_put_contents('votes.json', '{}');\n"})
	env := diffEnv(t, root)
	env.Sub = "critic"
	r := run(t, env, RunShell{}, map[string]any{"command": `printf '{}' > votes.json`})
	if !r.IsError || !strings.Contains(r.Content, "This command changed project files: votes.json (made). The critic changes nothing in the project") || !strings.Contains(r.Display, "changed project files") {
		t.Fatalf("%+v", r)
	}
	if got := env.State.Strays(); len(got) != 1 || got[0] != "votes.json (made)" {
		t.Fatalf("strays: %v", got)
	}
	main := diffEnv(t, gitProject(t, map[string]string{"index.php": "<?php echo 1;\n"}))
	main.Checks = []string{"test -f index.php"}
	startBuild(t, main, map[string]any{"goal": "g"})
	run(t, main, Verify{}, nil)
	run(t, main, WorkflowTool{}, map[string]any{"action": "advance", "phase": "critique", "result": "built"})
	if r := shell(t, main, `rm index.php`); !strings.Contains(r.Content, "This command changed project files: index.php (deleted). The Critique phase changes no project files") {
		t.Fatalf("main: %s", r.Content)
	}
}

// The project's data: a data file its code names and none imports, not a
// manifest or a setting.
func TestDataFiles(t *testing.T) {
	root := t.TempDir()
	for name, body := range map[string]string{
		"api.php":        "<?php $f = __DIR__ . '/notes.json'; $c = 'config.json'; $p = 'package.json';\n",
		"web/app.js":     "import rows from './rows.json';\nfetch('/votes.csv');\n",
		"node_modules/x": "notes.json",
	} {
		os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0o755)
		os.WriteFile(filepath.Join(root, name), []byte(body), 0o644)
	}
	got := dataFiles(root, []string{"notes.json", "data/notes.json", "web/rows.json", "votes.csv", "config.json", "package.json", "orphan.json", "api.php"})
	for _, want := range []string{"notes.json", "data/notes.json", "votes.csv"} {
		if !got[want] {
			t.Errorf("%s is data: %v", want, got)
		}
	}
	for _, not := range []string{"web/rows.json", "config.json", "package.json", "orphan.json", "api.php"} {
		if got[not] {
			t.Errorf("%s is no data", not)
		}
	}
}

// Files put back as the work was last proven make it proven again as it
// was: its evidence and its pass hold, and a file changed and put back is
// no changed file.
func TestBackToProof(t *testing.T) {
	s := NewState()
	s.AgreeGoal("g", []Criterion{{Check: "go test ./...", Proves: "it works"}})
	s.MarkVerified("T1", "go test passed")
	s.RecordCriterion("go test ./...", true, time.Now())
	s.MarkChange("a.go", Delta{Sized: true, Added: 5})
	if !s.Unverified() || s.BackToProof("T2") || !s.Unverified() || s.GoalSnapshot().Criteria[0].Now != "" {
		t.Fatal("other files are no proof")
	}
	if !s.BackToProof("T1") || s.Unverified() || len(s.Evidence) != 1 || len(s.ChangedFiles()) != 0 {
		t.Fatalf("unverified %v, evidence %v, changed %v", s.Unverified(), s.Evidence, s.ChangedFiles())
	}
	if !s.GoalPassing() {
		t.Fatal("the criterion that passed on these files passes again")
	}
	if !s.BackToProof("T1") || s.BackToProof("T2") || s.BackToProof("") {
		t.Fatal("proven: only the proven files are as proven")
	}
}

// What the final checks' own checks write is theirs, while it is as their
// last passing run left it; a change made in them is a change though a
// verify passed after it.
func TestFinalChecksTellTheChecksWritesFromAChange(t *testing.T) {
	root := gitProject(t, map[string]string{"index.php": "<?php echo 1;\n"})
	env := diffEnv(t, root)
	toFinalChecks(t, env)
	env.Checks = []string{"date > report.txt && test -f index.php"}
	if r := run(t, env, Verify{}, nil); r.IsError {
		t.Fatal(r.Content)
	}
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "done"}); r.IsError {
		t.Fatalf("the checks' own report is no change: %s", r.Content)
	}

	root = gitProject(t, map[string]string{"index.php": "<?php echo 1;\n"})
	env = diffEnv(t, root)
	toFinalChecks(t, env)
	shell(t, env, `echo '<?php echo 3;' > index.php`)
	run(t, env, Verify{}, nil)
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "done"}); !r.IsError || !strings.Contains(r.Content, "index.php (changed, last by run_shell_command") {
		t.Fatalf("a change verified again is still a change in the final checks: %s", r.Content)
	}
}

// Which files are the project's data is read once from its code: the
// answer holds until a code file changes or a turn begins, and a change
// that holds code is read afresh.
func TestProjectDataIsReadOnce(t *testing.T) {
	root := t.TempDir()
	api := filepath.Join(root, "api.php")
	os.WriteFile(api, []byte("<?php $f = 'notes.json';\n"), 0o644)
	s := NewState()
	is := func(rels ...string) bool { return s.projectData(root, rels)["notes.json"] }
	if !is("notes.json") {
		t.Fatal("the code names it")
	}
	os.WriteFile(api, []byte("<?php echo 1;\n"), 0o644) // no tool saw it
	if !is("notes.json") {
		t.Fatal("the answer is kept while no code change is known")
	}
	if is("notes.json", "api.php") {
		t.Fatal("a change that holds code is read afresh")
	}
	os.WriteFile(api, []byte("<?php $f = 'notes.json';\n"), 0o644)
	s.MarkChange(api, Delta{Sized: true, Added: 1})
	if !is("notes.json") {
		t.Fatal("a code change reads the code again")
	}
	os.WriteFile(api, []byte("<?php echo 1;\n"), 0o644)
	if s.BeginTurn(); is("notes.json") {
		t.Fatal("a turn reads the code again")
	}
}
