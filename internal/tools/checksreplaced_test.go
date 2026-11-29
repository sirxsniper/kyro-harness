package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// An approved change of the checks is the workflow's whole list: the
// plan's checks and the project's own (here npm run build, found from
// package.json) go with it, verify and the gates run only the new list,
// and the locks follow it.
func TestApprovedChecksAreTheWholeList(t *testing.T) {
	env, _ := planEnv(t, "Change them")
	env.Checks = nil
	os.WriteFile(filepath.Join(env.Root, "package.json"), []byte(`{"scripts": {"build": "astro build"}}`), 0o644)
	checks := filepath.Join(env.Root, ChecksDir)
	os.MkdirAll(checks, 0o755)
	os.WriteFile(filepath.Join(checks, "pages.sh"), []byte("exit 1\n"), 0o644)
	os.WriteFile(filepath.Join(checks, "site.sh"), []byte("test -d .\n"), 0o644)
	plan := "# Site\n## Goal\nA site.\n## Checks\n- `npm run build`: the site builds\n- `sh .kyro/checks/pages.sh`: the pages are there\n"
	startFrom(t, env, "site.md", plan, nil)
	if got := strings.Join(ProjectChecks(env), "|"); got != "npm run build|sh .kyro/checks/pages.sh" {
		t.Fatalf("before: %q", got)
	}
	r := run(t, env, WorkflowTool{}, map[string]any{"action": "checks", "checks": []any{"test -d .", "sh .kyro/checks/site.sh"}, "reason": "npm is not installed here"})
	if r.IsError {
		t.Fatal(r.Content)
	}
	if got := strings.Join(ProjectChecks(env), "|"); got != "test -d .|sh .kyro/checks/site.sh" {
		t.Fatalf("after the change, verify runs only the new list: %q", got)
	}
	_, wf := env.State.Snapshot()
	if _, ok := wf.CheckFiles[".kyro/checks/site.sh"]; !ok || len(wf.CheckFiles) != 1 {
		t.Fatalf("the locks follow the new list: %v", wf.CheckFiles)
	}
	run(t, env, ReadFile{}, map[string]any{"file_path": filepath.Join(checks, "pages.sh")})
	if r := run(t, env, WriteFile{}, map[string]any{"file_path": filepath.Join(checks, "pages.sh"), "content": "true\n"}); r.IsError {
		t.Fatalf("a script the list no longer runs is not locked: %s", r.Content)
	}
	if r := run(t, env, WriteFile{}, map[string]any{"file_path": filepath.Join(checks, "site.sh"), "content": "true\n"}); !r.IsError {
		t.Fatal("a script of the new list is locked")
	}
	// The build gate: verify passes on the new list alone, and the build
	// can end.
	if r := run(t, env, Verify{}, nil); r.IsError || strings.Contains(r.Content, "npm run build") {
		t.Fatalf("verify: %s", r.Content)
	}
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "review", "result": "built"}); r.IsError {
		t.Fatalf("the gate passes: %s", r.Content)
	}
	// The plan approved again with the same checks (its goal changed)
	// keeps the list the user approved; a session reopened keeps it too.
	p := filepath.Join(env.Root, PlansDir, "site.md")
	os.WriteFile(p, []byte(strings.Replace(plan, "A site.", "A faster site.", 1)), 0o644)
	if r := (ApprovePlan{}).Run(t.Context(), env, map[string]any{"plan_file": ".kyro/plans/site.md"}); r.IsError {
		t.Fatal(r.Content)
	}
	if got := strings.Join(ProjectChecks(env), "|"); got != "test -d .|sh .kyro/checks/site.sh" {
		t.Fatalf("the same plan approved again: %q", got)
	}
	again := NewState()
	again.Restore(env.State.Record())
	if _, w := again.Snapshot(); !w.Replaced || strings.Join(w.Checks, "|") != "test -d .|sh .kyro/checks/site.sh" {
		t.Fatalf("restored: %+v", w)
	}
	// The plan brought into line with the approved list, in another order,
	// and approved again is the same agreement: the project's own build
	// stays out and nothing calls for verify again.
	inLine := "# Site\n## Goal\nA site.\n## Checks\n- `sh .kyro/checks/site.sh`: the site is there\n- `test -d .`: the folder is there\n"
	os.WriteFile(p, []byte(inLine), 0o644)
	if r := (ApprovePlan{}).Run(t.Context(), env, map[string]any{"plan_file": ".kyro/plans/site.md"}); r.IsError || strings.Contains(r.Content, "Verify again") {
		t.Fatalf("the plan in line with the approved list: %+v", r)
	}
	if got := strings.Join(ProjectChecks(env), "|"); got != "test -d .|sh .kyro/checks/site.sh" {
		t.Fatalf("the plan in line with the approved list keeps it: %q", got)
	}
	if _, w := env.State.Snapshot(); !w.Replaced || w.CheckLabels["test -d ."] != "the folder is there" {
		t.Fatalf("still the approved list, with the plan's labels: %+v", w)
	}
	if r := (ApprovePlan{}).Run(t.Context(), env, map[string]any{"plan_file": ".kyro/plans/site.md"}); r.IsError || strings.Contains(r.Content, "Verify again") {
		t.Fatalf("approved once more: %+v", r)
	}
	if got := strings.Join(ProjectChecks(env), "|"); got != "test -d .|sh .kyro/checks/site.sh" {
		t.Fatalf("approved once more: %q", got)
	}
	// A plan whose checks change is the agreement again.
	os.WriteFile(p, []byte("# Site\n## Goal\nA site.\n## Checks\n- `test -f package.json`: the project is there\n"), 0o644)
	if r := (ApprovePlan{}).Run(t.Context(), env, map[string]any{"plan_file": ".kyro/plans/site.md"}); r.IsError {
		t.Fatal(r.Content)
	}
	if got := strings.Join(ProjectChecks(env), "|"); got != "npm run build|test -f package.json" {
		t.Fatalf("a changed plan: %q", got)
	}
}

// The question shows every check that would stop running, the project's
// own (here go vet and go test, found from go.mod) with the plan's, and the
// plan's list alone is a change when the project adds checks to it.
func TestChangedChecksShowTheProjectsOwn(t *testing.T) {
	env, asked := planEnv(t, "Change them", "Change them")
	env.Checks = nil
	os.WriteFile(filepath.Join(env.Root, "go.mod"), []byte("module x\n"), 0o644)
	startFrom(t, env, "x.md", "# X\n## Checks\n- `test -f a`\n", nil)
	if got := strings.Join(ProjectChecks(env), "|"); got != "go vet ./...|go test ./...|test -f a" {
		t.Fatalf("before: %q", got)
	}
	r := run(t, env, WorkflowTool{}, map[string]any{"action": "checks", "checks": []any{"test -f a"}, "reason": "go is not installed"})
	if r.IsError || len(*asked) != 1 {
		t.Fatalf("the plan's list without the project's checks is a change to approve: %+v", r)
	}
	now, _, _ := strings.Cut((*asked)[0].Show, "## Proposed")
	for _, c := range []string{"go vet ./...", "go test ./...", "test -f a"} {
		if !strings.Contains(now, "- `"+c+"`") {
			t.Errorf("Now lists %s: %q", c, (*asked)[0].Show)
		}
	}
	if got := strings.Join(ProjectChecks(env), "|"); got != "test -f a" {
		t.Fatalf("after: %q", got)
	}
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "checks", "checks": []any{"test -f a"}, "reason": "again"}); !r.IsError || !strings.Contains(r.Content, "already runs") || len(*asked) != 1 {
		t.Fatalf("the list verify runs now: %+v", r)
	}
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "checks", "checks": []any{"test -f b"}, "reason": "a typo"}); r.IsError {
		t.Fatal(r.Content)
	}
	if now, _, _ := strings.Cut((*asked)[1].Show, "## Proposed"); strings.Contains(now, "go test") || !strings.Contains(now, "test -f a") {
		t.Fatalf("Now is the approved list: %q", (*asked)[1].Show)
	}
}

// The same holds when Bypass changes the checks without asking, and its
// diff and the closing summary show the project's own check it drops.
func TestBypassChangedChecksAreTheWholeList(t *testing.T) {
	env, _ := planEnv(t)
	env.AutoApprove = true
	env.Checks = []string{"false"} // the project's own, from its KYRO.md
	startFrom(t, env, "x.md", "# X\n## Checks\n- `test 1 = 2`\n", nil)
	r := run(t, env, WorkflowTool{}, map[string]any{"action": "checks", "checks": []any{"test 1 = 1"}, "reason": "a typo"})
	if r.IsError {
		t.Fatal(r.Content)
	}
	if got := strings.Join(ProjectChecks(env), "|"); got != "test 1 = 1" {
		t.Fatalf("%q", got)
	}
	if r.Diff != "-1 false\n-2 test 1 = 2\n+1 test 1 = 1" {
		t.Fatalf("diff: %q", r.Diff)
	}
	_, wf := env.State.Snapshot()
	if len(wf.CheckChanges) != 1 || wf.CheckChanges[0] != "a typo: false | test 1 = 2 \u2192 test 1 = 1" {
		t.Fatalf("summary: %q", wf.CheckChanges)
	}
}

func TestChecksGivenWithWordsAreRefused(t *testing.T) {
	const want = "Give each check as the command alone, without what it proves: the site compiles with no errors \u2014 ./node_modules/.bin/astro build"
	worded := "the site compiles with no errors \u2014 ./node_modules/.bin/astro build"
	env, _ := planEnv(t)
	for _, c := range []struct {
		tool Tool
		args map[string]any
	}{
		{Verify{}, map[string]any{"checks": []any{"true", worded}}},
		{TryChecks{}, map[string]any{"checks": []any{worded}}},
		{WorkflowTool{}, map[string]any{"action": "start", "plan_file": ".kyro/plans/x.md", "checks": []any{worded}}},
		{WorkflowTool{}, map[string]any{"action": "checks", "checks": []any{worded}, "reason": "x"}},
	} {
		if r := run(t, env, c.tool, c.args); !r.IsError || r.Content != want {
			t.Errorf("%s %v: %+v", c.tool.Name(), c.args, r)
		}
	}
	if r := run(t, env, Verify{}, map[string]any{"checks": []any{"Tests - go version"}}); !r.IsError || r.Content != "Give each check as the command alone, without what it proves: Tests - go version" {
		t.Errorf("a one-word label before a dash is run: %+v", r)
	}
	if msg := ChecksWithWords("workflow", map[string]any{"action": "stop", "checks": []any{worded}}); msg != "" {
		t.Fatalf("stop takes no checks: %s", msg)
	}
	for _, c := range []string{
		"tests pass: go test ./...",
		"the build works - npm run build",
		"Lint is clean \u2013 npx eslint .",
		"site builds -- ./node_modules/.bin/astro build",
		"Build: npm run build",
		"Tests \u2014 go test ./...",
		"Lint: npx eslint .",
		"Lint \u2013 npx eslint .",
		"Build - npm run build",
		"Lint - npx eslint .",
		"Tests - go test ./...",
		"Tests -- go test ./...",
		"Build - CI=1 npm run build",
		"Site - ./node_modules/.bin/astro build",
		"end-to-end tests pass \u2014 npx playwright test",
		"all 3 pages build \u2014 npm run build",
		"Node.js tests pass: node --test",
		"TypeScript compiles (no errors) \u2014 npx tsc --noEmit",
		"HTML/CSS validates: npx html-validate .",
	} {
		if !wordyCheck(c) {
			t.Errorf("%q is words, then a command", c)
		}
	}
	for _, c := range []string{
		"npm run build",
		"npm run build -- --base /x",
		"go test ./... -run TestX",
		"python3 -m unittest -q",
		`grep -q -- '--tag' README.md`,
		"echo all good: done",
		"test -f a - b",
		"sh .kyro/checks/tags.sh",
		`test "$(echo a)" = "a"`,
		"git diff --exit-code -- docs",
		"ls - x",
		"make - x",
		"time - x",
		"ls -- x",
		"Build - -x",
		"make test - x",
		"frobnicate - x",
		"pytest - x",
		"cat -- -file",
		"echo: done",
		"node scripts/check.js",
		"python3 manage.py test",
		"vendor/bin/phpunit tests",
		"npx tsc --noEmit",
		"curl -fsS http://127.0.0.1:8080/health",
		"go test ./... -run 'TestA|TestB'",
		"python3 -c 'print(\"a: b\")'",
		"docker compose run app npm test",
		"printf 'v1.2: ok' | grep -q ok",
	} {
		if wordyCheck(c) {
			t.Errorf("%q is a command", c)
		}
	}
}

// The checks fields say a check is the command alone, and stop's reason
// says what goes in it.
func TestCheckFieldsAndStopReasonSayWhatTheyTake(t *testing.T) {
	desc := func(tool Tool, field string) string {
		props := tool.Schema()["properties"].(map[string]any)
		return props[field].(map[string]any)["description"].(string)
	}
	for _, c := range []struct {
		tool  Tool
		field string
	}{{Verify{}, "checks"}, {TryChecks{}, "checks"}, {WorkflowTool{}, "checks"}} {
		if !strings.Contains(desc(c.tool, c.field), "the command alone") {
			t.Errorf("%s %s: %q", c.tool.Name(), c.field, desc(c.tool, c.field))
		}
	}
	if d := desc(WorkflowTool{}, "reason"); !strings.Contains(d, `stop: what the user asked, in their words, or "Blocked: <why>" when you stop it yourself; never a name.`) {
		t.Fatalf("stop's reason: %q", d)
	}
}
