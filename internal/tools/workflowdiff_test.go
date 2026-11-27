package tools

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/snapshot"
)

// gitProject makes a project in a git repository with files committed.
func gitProject(t *testing.T, files map[string]string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	root := t.TempDir()
	for name, body := range files {
		os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0o755)
		os.WriteFile(filepath.Join(root, name), []byte(body), 0o644)
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "-m", "start"}} {
		cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "HOME="+t.TempDir())
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return root
}

// diffEnv is a project env with snapshots, as the agent gives the main
// agent's tools.
func diffEnv(t *testing.T, root string) *Env {
	t.Helper()
	env := newEnv(t)
	env.Root = root
	env.AutoApprove = true
	st := snapshot.Open(root, filepath.Join(t.TempDir(), "snap"))
	if !st.Available() {
		t.Skip("snapshots need git")
	}
	env.Tree, env.Diff = st.Tree, st.Diff
	return env
}

var rePatchPath = regexp.MustCompile(`so far \(files as they were when it began, against now\): (\S+), `)

// patchIn reads the patch a brief points to.
func patchIn(t *testing.T, brief string) string {
	t.Helper()
	m := rePatchPath.FindStringSubmatch(brief)
	if m == nil {
		t.Fatalf("no patch line in:\n%s", brief)
	}
	b, err := os.ReadFile(m[1])
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func write(t *testing.T, root, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Started on a tree with uncommitted work, the brief names that work as not
// the workflow's, and the patch holds only what changed after the start,
// in new files and in files that were already changed.
func TestWorkflowBriefHoldsOnlyTheWorkflowsChange(t *testing.T) {
	root := gitProject(t, map[string]string{"search.py": "one\n", "tags.py": "a\n"})
	write(t, root, "search.py", "one\ntwo\n") // the user's own work, not committed
	write(t, root, "notes.txt", "draft\n")
	os.MkdirAll(filepath.Join(root, ".kyro", "plans"), 0o755)
	write(t, root, ".kyro/plans/x.md", "# X\n")
	env := diffEnv(t, root)
	run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "Add tags"})
	if _, wf := env.State.Snapshot(); strings.Join(wf.Dirty, "|") != "search.py|notes.txt" || wf.Base == "" {
		t.Fatalf("dirty %q, base %q", wf.Dirty, wf.Base)
	}
	write(t, root, "tags.py", "a\nb\n")
	write(t, root, "search.py", "one\ntwo\nthree\n")
	brief := workflowBrief(context.Background(), env)
	if !strings.Contains(brief, "- When the workflow began, these files already had uncommitted changes that are not part of it: search.py, notes.txt (2 in all). git diff shows them too: judge only this workflow's change and leave them alone.") {
		t.Fatalf("the earlier work is named:\n%s", brief)
	}
	if !strings.Contains(brief, ", 2 files, +2 −0. Read it with read_file.") || strings.Contains(brief, "git status and git diff in the project") {
		t.Fatalf("the patch line:\n%s", brief)
	}
	patch := patchIn(t, brief)
	if !strings.Contains(patch, "+b\n") || !strings.Contains(patch, "+three\n") || strings.Contains(patch, "+two") || strings.Contains(patch, "notes.txt") {
		t.Fatalf("only the workflow's hunks:\n%s", patch)
	}
	if filepath.Dir(rePatchPath.FindStringSubmatch(brief)[1]) != env.TmpDir || !strings.HasPrefix(filepath.Base(rePatchPath.FindStringSubmatch(brief)[1]), "workflow-change-") {
		t.Fatalf("the patch is in Kyro's folder: %s", brief)
	}
}

// A clean start: the patch line and no line about earlier work; before any
// change, the brief says nothing has changed yet.
func TestWorkflowBriefOnACleanStart(t *testing.T) {
	root := gitProject(t, map[string]string{"a.txt": "one\n"})
	env := diffEnv(t, root)
	run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "g"})
	brief := workflowBrief(context.Background(), env)
	if !strings.Contains(brief, "- This workflow has changed nothing yet.\n") || strings.Contains(brief, "already had uncommitted changes") {
		t.Fatalf("%s", brief)
	}
	write(t, root, "a.txt", "two\n")
	brief = workflowBrief(context.Background(), env)
	if !strings.Contains(brief, ", 1 file, +1 −1. Read it with read_file.") || strings.Contains(brief, "already had uncommitted changes") {
		t.Fatalf("%s", brief)
	}
	if p := patchIn(t, brief); !strings.Contains(p, "-one\n+two\n") {
		t.Fatalf("%s", p)
	}
}

// Without snapshots the change cannot be shown exactly: a dirty start still
// names the earlier work, and that is the only line about the change.
func TestWorkflowBriefWithoutSnapshots(t *testing.T) {
	root := gitProject(t, map[string]string{"a.txt": "one\n"})
	write(t, root, "a.txt", "two\n")
	env := newEnv(t)
	env.Root, env.AutoApprove = root, true
	run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "g"})
	brief := workflowBrief(context.Background(), env)
	if !strings.Contains(brief, "already had uncommitted changes that are not part of it: a.txt (1 in all)") ||
		strings.Contains(brief, "Exactly what this workflow") || strings.Contains(brief, "git status and git diff in the project") || strings.Contains(brief, "changed nothing yet") {
		t.Fatalf("%s", brief)
	}
}

// A long list of earlier work names eight files and counts them all; a
// project in a folder of a larger repository lists its own files only.
func TestDirtyFilesAreTheProjectsOwn(t *testing.T) {
	files := map[string]string{"top.txt": "x\n"}
	for _, n := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"} {
		files["app/"+n+".txt"] = n + "\n"
	}
	repo := gitProject(t, files)
	write(t, repo, "top.txt", "y\n")
	for _, n := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"} {
		write(t, repo, "app/"+n+".txt", n+n+"\n")
	}
	root := filepath.Join(repo, "app")
	if got := dirtyFiles(context.Background(), root); len(got) != 10 || got[0] != "a.txt" {
		t.Fatalf("%q", got)
	}
	env := newEnv(t)
	env.Root, env.AutoApprove = root, true
	run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "g"})
	brief := workflowBrief(context.Background(), env)
	if !strings.Contains(brief, ": a.txt, b.txt, c.txt, d.txt, e.txt, f.txt, g.txt, h.txt (10 in all).") || strings.Contains(brief, "top.txt") {
		t.Fatalf("%s", brief)
	}
	if got := dirtyFiles(context.Background(), t.TempDir()); got != nil {
		t.Fatalf("no repository, no files: %q", got)
	}
}

// A password the user typed never reaches the patch a step agent reads.
func TestWorkflowPatchHidesSecrets(t *testing.T) {
	root := gitProject(t, map[string]string{"conf.txt": "user: admin\n"})
	env := diffEnv(t, root)
	env.Secrets = NewSecrets()
	if _, kept := env.Secrets.Keep("ssh root@10.0.0.5 password: Hunter2!x"); len(kept) != 1 {
		t.Fatal("no secret kept")
	}
	run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "g"})
	write(t, root, "conf.txt", "user: admin\npass: Hunter2!x\n")
	if p := patchIn(t, workflowBrief(context.Background(), env)); strings.Contains(p, "Hunter2!x") || !strings.Contains(p, "+pass: $KYRO_SECRET_1") {
		t.Fatalf("%s", p)
	}
}

// A step agent's start tells the model that Kyro gave it the workflow's
// brief, so a short task is enough.
func TestStepAgentStartSaysTheBriefIsAdded(t *testing.T) {
	env := newEnv(t)
	env.AutoApprove = true
	env.Agents = func() int { return 1 }
	env.Spawn = func(ctx context.Context, role, task string) (string, error) { return "", nil }
	env.SpawnBackground = func(role, task, title string) (BackgroundItem, error) { return BackgroundItem{ID: 4}, nil }
	run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "g"})
	toBuild(t, env)
	r := run(t, env, AgentTool{}, map[string]any{"role": "builder", "task": "build it"})
	if r.IsError || !strings.Contains(r.Content, "Kyro added the workflow's goal, the plan, its checks and where to see the change to its task, so a short task is enough: never stop it only to start it again with more. Tell the user in a line") {
		t.Fatalf("%s", r.Content)
	}
	for _, h := range []string{delegatedHint["critique"], phaseHint["critique"]} {
		if !strings.Contains(h, "what to attack and the review's findings (known and accepted, so it does not report them again); Kyro adds the workflow's goal, plan, checks and change itself") || strings.Contains(h, "the same") {
			t.Fatalf("critique hint: %s", h)
		}
	}
}

func TestPatchCounts(t *testing.T) {
	patch := "diff --git a/x b/x\nindex 1..2 100644\n--- a/x\n+++ b/x\n@@ -1,2 +1,2 @@\n a\n-b\n+c\n+-- d\ndiff --git a/y b/y\nnew file mode 100644\n--- /dev/null\n+++ b/y\n@@ -0,0 +1 @@\n+y\ndiff --git a/z.png b/z.png\nBinary files a/z.png and b/z.png differ\n"
	if f, a, d := patchCounts(patch); f != 3 || a != 3 || d != 1 {
		t.Fatalf("%d files, +%d -%d", f, a, d)
	}
}

// The plan and the check scripts written after the start are Kyro's own
// files, not the workflow's change: before any code is written the brief
// says nothing has changed, and later the patch holds only the code. The
// rest of .kyro/ is the project's own: a workflow that adds a command and
// changes the settings has that in its patch.
func TestWorkflowPatchLeavesOutKyrosOwnFiles(t *testing.T) {
	root := gitProject(t, map[string]string{"tags.py": "a\n", ".kyro/settings.json": "{}\n"})
	env := diffEnv(t, root)
	run(t, env, WorkflowTool{}, map[string]any{"action": "start", "goal": "Add tags"})
	os.MkdirAll(filepath.Join(root, ".kyro", "plans"), 0o755)
	os.MkdirAll(filepath.Join(root, ".kyro", "checks"), 0o755)
	write(t, root, ".kyro/plans/tags.md", "# Tags\n## Goal\nTag notes.\n## Checks\n- `sh .kyro/checks/t.sh`: tags work\n")
	write(t, root, ".kyro/checks/t.sh", "grep -q b tags.py\n")
	brief := workflowBrief(context.Background(), env)
	if !strings.Contains(brief, "- This workflow has changed nothing yet.\n") || strings.Contains(brief, "Exactly what this workflow") {
		t.Fatalf("Kyro's files are not the change:\n%s", brief)
	}
	write(t, root, "tags.py", "a\nb\n")
	brief = workflowBrief(context.Background(), env)
	if !strings.Contains(brief, ", 1 file, +1 −0. Read it with read_file.") {
		t.Fatalf("only the code:\n%s", brief)
	}
	if p := patchIn(t, brief); strings.Contains(p, ".kyro/") || !strings.Contains(p, "diff --git a/tags.py b/tags.py") {
		t.Fatalf("%s", p)
	}
	os.MkdirAll(filepath.Join(root, ".kyro", "commands"), 0o755)
	write(t, root, ".kyro/commands/tags.md", "List the tags.\n")
	write(t, root, ".kyro/settings.json", "{\"theme\": \"dark\"}\n")
	brief = workflowBrief(context.Background(), env)
	if !strings.Contains(brief, ", 3 files, +3 −1. Read it with read_file.") {
		t.Fatalf("the command and the settings are the change too:\n%s", brief)
	}
	p := patchIn(t, brief)
	for _, want := range []string{"diff --git a/tags.py b/tags.py", "diff --git a/.kyro/commands/tags.md b/.kyro/commands/tags.md", "diff --git a/.kyro/settings.json b/.kyro/settings.json"} {
		if !strings.Contains(p, want) {
			t.Fatalf("%q is not in:\n%s", want, p)
		}
	}
	if strings.Contains(p, ".kyro/plans/") || strings.Contains(p, ".kyro/checks/") {
		t.Fatalf("plans and checks are not the change:\n%s", p)
	}
}
