package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// When the user approves the plan, its checks become the workflow's, beside
// the short ones given at the start, and the scripts they run are locked.
// The question names the checks given at the start that the plan leaves out.
func TestApprovedPlanChecksBecomeTheWorkflows(t *testing.T) {
	env, asked, _ := reviewEnv(t, nil)
	run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "Add tags", "checks": []any{"test -d .", "true"}})
	script := filepath.Join(env.Root, ".kyro", "checks", "tags.sh")
	os.MkdirAll(filepath.Dir(script), 0o755)
	if r := run(t, env, WriteFile{}, map[string]any{"file_path": script, "content": "test -d .\n"}); r.IsError {
		t.Fatalf("written with the plan: %s", r.Content)
	}
	os.WriteFile(filepath.Join(env.Root, PlansDir, "tags.md"), []byte("# Tags\n## Checks\n- `sh .kyro/checks/tags.sh`: tag and untag work\n- `test -d .`: the folder is there\n"), 0o644)
	if r := advanceToBuild(t, env, map[string]any{"plan_file": ".kyro/plans/tags.md", "result": "Plan in .kyro/plans/tags.md"}); r.IsError || !strings.HasPrefix(r.Content, "Now in build. Every verify runs its 3 checks. ") {
		t.Fatal(r.Content)
	}
	_, wf := env.State.Snapshot()
	if strings.Join(wf.Checks, "|") != "test -d .|true|sh .kyro/checks/tags.sh" || strings.Join(wf.StartChecks, "|") != "test -d .|true" {
		t.Fatalf("checks %q, given at start %q", wf.Checks, wf.StartChecks)
	}
	if wf.CheckLabels["sh .kyro/checks/tags.sh"] != "tag and untag work" || wf.CheckFiles[".kyro/checks/tags.sh"] == "" {
		t.Fatalf("labels %q, locked %q", wf.CheckLabels, wf.CheckFiles)
	}
	if r := run(t, env, WriteFile{}, map[string]any{"file_path": script, "content": "true\n"}); !r.IsError || !strings.Contains(r.Content, "stays as agreed") {
		t.Fatalf("the script is locked: %s", r.Content)
	}
	if q := (*asked)[0].Text; !strings.Contains(q, "Also run on every verify (given at start): `true`.") || strings.Contains(q, "`test -d .`,") {
		t.Fatalf("the question names what the plan leaves out: %q", q)
	}
	if !env.State.Unverified() {
		t.Fatal("what passed before does not prove the approved checks")
	}
}

// An inline plan's checks are taken the same way.
func TestInlinePlanChecksBecomeTheWorkflows(t *testing.T) {
	env := newEnv(t)
	env.AutoApprove = true
	run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "g", "checks": []any{"go test ./..."}})
	toBuildWith(t, env, "# P\n## Checks (run on every verify)\n1. `go vet ./...`: vet is clean\n2) `go test ./...`\n")
	if _, wf := env.State.Snapshot(); strings.Join(wf.Checks, "|") != "go test ./...|go vet ./..." || wf.CheckLabels["go vet ./..."] != "vet is clean" {
		t.Fatalf("%q %q", wf.Checks, wf.CheckLabels)
	}
}

// Each check is the first code span of its item, whatever the line says
// after it, in code or not.
func TestPlanChecksReadTheFirstCodeSpan(t *testing.T) {
	plan := "# Add tags: `tag` / `untag` commands\n" +
		"## Checks\n" +
		"`python3 -m unittest -q` is the regression gate (it passes today); every other check fails today (`invalid choice: 'tag'`).\n\n" +
		"- `python3 -m unittest -q`\n" +
		"- `sh .kyro/checks/tags-tag-untag.sh` — `tag`/`untag` echo lines, the `[a, b]` tail in `list`.\n" +
		"- `sh .kyro/checks/tags-list-filter.sh` — `list --tag` filtering, case-sensitive (`Errand` ≠ `errand`), no match gives exit 0 with empty stdout **and** stderr.\n" +
		"- `sh .kyro/checks/tags-match-exact.sh` — whole-tag matching: `err`, `and` and `rran` each exit 0 with nothing on stdout.\n" +
		"- `sh .kyro/checks/tags-errors.sh` — `note N already has tag WORD`, `no note 5`/`0`/`-1` for both commands.\n" +
		"- `sh .kyro/checks/tags-store.sh` — what the JSON holds: `tags` only on tagged notes (`set(note) == {\"text\",\"at\",\"tags\"}`).\n" +
		"- `sh .kyro/checks/tags-untag-order.sh` — added in the fix round: `untag 1 b` gives `[a, c]`.\n" +
		"- `sh .kyro/checks/tags-tag-case.sh` — on a note tagged `errand`, `tag 1 Errand` exits 0.\n" +
		"- `sh .kyro/checks/tags-fail-untouched.sh` — snapshots `md5sum` **before the first failing command**.\n" +
		"- `python3 -m notes.cli list --help | grep -q -- '--tag'` — the filter is a real option in the help.\n" +
		"- `grep -q 'notes.cli tag 1' README.md && grep -q -- '--tag' README.md` — the README documents `tag` **and** `--tag`.\n" +
		"\nNo screenshot: nothing draws a screen.\n\n" +
		"## Risks\n- `nope` — not a check\n"
	want := []string{
		"python3 -m unittest -q",
		"sh .kyro/checks/tags-tag-untag.sh",
		"sh .kyro/checks/tags-list-filter.sh",
		"sh .kyro/checks/tags-match-exact.sh",
		"sh .kyro/checks/tags-errors.sh",
		"sh .kyro/checks/tags-store.sh",
		"sh .kyro/checks/tags-untag-order.sh",
		"sh .kyro/checks/tags-tag-case.sh",
		"sh .kyro/checks/tags-fail-untouched.sh",
		"python3 -m notes.cli list --help | grep -q -- '--tag'",
		"grep -q 'notes.cli tag 1' README.md && grep -q -- '--tag' README.md",
	}
	got := planChecks(plan)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("got %d checks:\n%s", len(got), strings.Join(got, "\n"))
	}
	if l := planCheckLabels(plan)["sh .kyro/checks/tags-tag-untag.sh"]; l != "`tag`/`untag` echo lines, the `[a, b]` tail in `list`." {
		t.Fatalf("label %q", l)
	}
}

// Headings with more after "Checks", level-3 headings and numbered items
// all count; a code block in the section does not end it, and the section
// ends at the next heading.
func TestPlanChecksSectionShapes(t *testing.T) {
	for plan, want := range map[string]string{
		"## Checks (run on every verify)\n- `a`\n## Risks\n- `b`\n":      "a",
		"### Checks\n1. `a`: one\n2) `b`\n+ `c`\n* `d`\n# Next\n- `e`\n": "a|b|c|d",
		"## Checks\n```sh\n# a comment\n- `not a check`\n```\n- `a`\n":   "a",
		"## Checklist\n- `a`\n":      "",
		"## Tests\n- `a`\n":          "",
		"##Checks\n- `a`\n":          "",
		"## checks\n  - `a` - one\n": "a",
	} {
		if got := strings.Join(planChecks(plan), "|"); got != want {
			t.Errorf("%q: got %q, want %q", plan, got, want)
		}
	}
}

// A Checks section with no line Kyro can read as a command is refused, on
// every way a plan is approved, before anyone reviews it.
func TestUnreadableChecksSectionIsRefused(t *testing.T) {
	bad := "# P\n## Checks\nRun the tests and check the output by hand.\n- python3 -m unittest\n"
	env, asked, tasks := reviewEnv(t, nil)
	os.WriteFile(filepath.Join(env.Root, PlansDir, "p.md"), []byte(bad), 0o644)
	for name, args := range map[string]map[string]any{
		"start":   {"action": "start", "plan_file": ".kyro/plans/p.md"},
		"approve": nil,
	} {
		var r Result
		if args == nil {
			r = run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/p.md"})
		} else {
			r = run(t, env, WorkflowTool{}, args)
		}
		if !r.IsError || r.Content != noCheckLine {
			t.Fatalf("%s: %s", name, r.Content)
		}
	}
	run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "g"})
	for _, args := range []map[string]any{{"plan_file": ".kyro/plans/p.md", "result": "Plan in .kyro/plans/p.md"}, {"result": bad}} {
		if r := advanceToBuild(t, env, args); !r.IsError || r.Content != noCheckLine {
			t.Fatalf("advance %v: %s", args, r.Content)
		}
	}
	if len(*tasks) != 0 || len(*asked) != 0 {
		t.Fatalf("nothing reviewed or asked: %d %d", len(*tasks), len(*asked))
	}
	if !strings.Contains(noCheckLine, "- `command`: what it proves.") || strings.ContainsAny(noCheckLine, "—–") {
		t.Fatal(noCheckLine)
	}
}

// A re-approval while building that replaces one of the plan's checks drops
// the old one and keeps those given at the start.
func TestReapprovalReplacesPlanChecksAndKeepsStartChecks(t *testing.T) {
	env, _, _ := reviewEnv(t, nil)
	run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "g", "checks": []any{"python3 -m unittest -q"}})
	plan := filepath.Join(env.Root, PlansDir, "x.md")
	os.WriteFile(plan, []byte("# X\n## Checks\n- `test \"$(echo a)\" = \"b\"`: a typo\n"), 0o644)
	if r := advanceToBuild(t, env, map[string]any{"plan_file": ".kyro/plans/x.md", "result": "Plan in .kyro/plans/x.md"}); r.IsError {
		t.Fatal(r.Content)
	}
	os.WriteFile(plan, []byte("# X\n## Checks\n- `test \"$(echo a)\" = \"a\"`: fixed\n"), 0o644)
	if r := approve(env); r.IsError || !strings.Contains(r.Content, "every verify runs its 2 checks") {
		t.Fatalf("re-approved: %s", r.Content)
	}
	if _, wf := env.State.Snapshot(); strings.Join(wf.Checks, "|") != `python3 -m unittest -q|test "$(echo a)" = "a"` {
		t.Fatalf("%q", wf.Checks)
	}
}

// Checks given at the start of a plan-file workflow that the plan lists are
// the plan's: dropped from the plan, they go.
func TestStartChecksTheApprovedPlanListsAreThePlans(t *testing.T) {
	env, _, _ := reviewEnv(t, nil)
	plan := filepath.Join(env.Root, PlansDir, "x.md")
	os.WriteFile(plan, []byte("# X\n## Checks\n- `a`\n"), 0o644)
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "start", "plan_file": ".kyro/plans/x.md", "checks": []any{"a", "b"}}); r.IsError || !strings.Contains(r.Content, "Every verify runs its 2 checks") {
		t.Fatalf("start: %s", r.Content)
	}
	if _, wf := env.State.Snapshot(); strings.Join(wf.Checks, "|") != "b|a" || strings.Join(wf.StartChecks, "|") != "b" {
		t.Fatalf("%q %q", wf.Checks, wf.StartChecks)
	}
}

// A plan-phase checks call changes the checks given at the start too, and
// says the plan's checks join them on approval.
func TestPlanPhaseChecksCallReplacesTheStartChecks(t *testing.T) {
	env, _ := planEnv(t)
	run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "g", "checks": []any{"false"}})
	r := run(t, env, WorkflowTool{}, map[string]any{"action": "checks", "checks": []any{"true"}, "reason": "typo"})
	if _, wf := env.State.Snapshot(); r.IsError || strings.Join(wf.StartChecks, "|") != "true" || !strings.Contains(r.Content, "The plan's Checks become the workflow's checks when the user approves it.") {
		t.Fatalf("%s %q", r.Content, wf.StartChecks)
	}
}

// The tool's texts say where the checks come from.
func TestWorkflowTextsSayWhereChecksComeFrom(t *testing.T) {
	if d := (Verify{}).Description(); !strings.Contains(d, "Run the project's checks (build, tests, lint, types), a running workflow's, and any you give") {
		t.Fatal(d)
	}
	checks := WorkflowTool{}.Schema()["properties"].(map[string]any)["checks"].(map[string]any)["description"].(string)
	if !strings.HasPrefix(checks, "For start: only short checks the user gave") || !strings.Contains(checks, "the plan's ## Checks become the workflow's checks when the user approves the plan") {
		t.Fatal(checks)
	}
	if h := phaseHint["final_checks"]; !strings.Contains(h, "(the approved plan's and any given at start: do not list them again)") {
		t.Fatal(h)
	}
	b, err := os.ReadFile(filepath.Join("..", "commands", "builtin", "build.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "workflow action start with plan_file. Kyro asks") || strings.Contains(string(b), "commands under the plan's Checks") {
		t.Fatalf("build.md step 4:\n%s", b)
	}
}

// A plan approved again with the same checks keeps their scripts as they
// were agreed: a script changed behind the plan's back is not taken as the
// new agreement.
func TestReapprovalWithTheSameChecksKeepsTheAgreedScripts(t *testing.T) {
	env, _, _ := reviewEnv(t, nil)
	run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "g"})
	script := filepath.Join(env.Root, ".kyro", "checks", "x.sh")
	os.MkdirAll(filepath.Dir(script), 0o755)
	os.WriteFile(script, []byte("grep -q x out.txt\n"), 0o644)
	plan := filepath.Join(env.Root, PlansDir, "x.md")
	os.WriteFile(plan, []byte("# X\n## Checks\n- `sh .kyro/checks/x.sh`: x is there\n"), 0o644)
	if r := advanceToBuild(t, env, map[string]any{"plan_file": ".kyro/plans/x.md", "result": "Plan in .kyro/plans/x.md"}); r.IsError {
		t.Fatal(r.Content)
	}
	_, wf := env.State.Snapshot()
	agreed := wf.CheckFiles[".kyro/checks/x.sh"]
	os.WriteFile(script, []byte("true\n"), 0o644) // by a shell command
	os.WriteFile(plan, []byte("# X\n## Goal\nx.\n## Checks\n- `sh .kyro/checks/x.sh`: x is there\n"), 0o644)
	if r := approve(env); r.IsError || strings.Contains(r.Content, "now follow the plan") {
		t.Fatalf("%s", r.Content)
	}
	if _, wf := env.State.Snapshot(); agreed == "" || wf.CheckFiles[".kyro/checks/x.sh"] != agreed {
		t.Fatalf("the agreed script is kept: %q, was %q", wf.CheckFiles, agreed)
	}
}

// A check given at the start that the user takes out with a checks change
// does not come back when the plan is approved again.
func TestStartCheckTakenOutStaysOut(t *testing.T) {
	env, _, _ := reviewEnv(t, nil, "Approve", "Change them")
	run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "g", "checks": []any{"grep -q nothere x", "true"}})
	plan := filepath.Join(env.Root, PlansDir, "x.md")
	os.WriteFile(plan, []byte("# X\n## Checks\n- `test -d .`\n"), 0o644)
	advanceToBuild(t, env, map[string]any{"plan_file": ".kyro/plans/x.md", "result": "Plan in .kyro/plans/x.md"})
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "checks", "checks": []any{"true", "test -d ."}, "reason": "the grep can never match"}); r.IsError {
		t.Fatal(r.Content)
	}
	os.WriteFile(plan, []byte("# X\n## Checks\n- `test -d .`\n- `test -f .kyro/plans/x.md`\n"), 0o644)
	approve(env)
	if _, wf := env.State.Snapshot(); strings.Join(wf.Checks, "|") != "true|test -d .|test -f .kyro/plans/x.md" || strings.Join(wf.StartChecks, "|") != "true" {
		t.Fatalf("%q %q", wf.Checks, wf.StartChecks)
	}
}

// A verify that passed before the workflow began ran none of the approved
// plan's checks: started from the plan, the build must verify again before
// it goes to review.
func TestStartFromAPlanForgetsAnEarlierPass(t *testing.T) {
	env, _, _ := reviewEnv(t, nil)
	if r := run(t, env, WriteFile{}, map[string]any{"file_path": "a.txt", "content": "a\n"}); r.IsError {
		t.Fatal(r.Content)
	}
	if r := run(t, env, Verify{}, nil); r.IsError || env.State.Unverified() {
		t.Fatalf("passed before the workflow: %s", r.Content)
	}
	os.WriteFile(filepath.Join(env.Root, PlansDir, "x.md"), []byte("# X\n## Checks\n- `false`: not built yet\n"), 0o644)
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "start", "plan_file": ".kyro/plans/x.md"}); r.IsError {
		t.Fatal(r.Content)
	}
	if !env.State.Unverified() {
		t.Fatal("what passed before does not prove the approved checks")
	}
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "advance", "phase": "review", "result": "built"}); !r.IsError || !strings.Contains(r.Content, "the verify tool has not passed since the last change") {
		t.Fatalf("refused: %s", r.Content)
	}
}

// Checks given at the start have not run either: a pass from before the
// workflow does not stand for them once the build begins, even when the
// plan adds none; a verify in the plan phase does.
func TestStartChecksAreNotProvedByAnEarlierPass(t *testing.T) {
	for _, verifyWhilePlanning := range []bool{false, true} {
		env := newEnv(t)
		env.AutoApprove = true
		env.Checks = []string{"true"}
		run(t, env, WriteFile{}, map[string]any{"file_path": "a.txt", "content": "a\n"})
		if r := run(t, env, Verify{}, nil); r.IsError || env.State.Unverified() {
			t.Fatalf("passed before the workflow: %s", r.Content)
		}
		run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "g", "checks": []any{"test -f a.txt"}})
		if env.State.Unverified() {
			t.Fatal("planning is not held up by checks that cannot have run yet")
		}
		if verifyWhilePlanning {
			if r := run(t, env, Verify{}, nil); r.IsError {
				t.Fatal(r.Content)
			}
		}
		toBuildWith(t, env, "# P\n## Changes\n- nothing\n")
		if env.State.Unverified() != !verifyWhilePlanning {
			t.Fatalf("verify while planning %v: unverified %v", verifyWhilePlanning, env.State.Unverified())
		}
	}
}
