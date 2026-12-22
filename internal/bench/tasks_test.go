package bench

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The real tasks live in bench/tasks at the top of the repository.
var realTasks = filepath.Join("..", "..", "bench", "tasks")

// realSet loads one set, with a python3 that works for the scripts.
func realSet(t *testing.T, set string) []*Task {
	t.Helper()
	if testing.Short() {
		t.Skip("runs every task's check at least twice")
	}
	for _, tool := range []string{"sh", "git"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	t.Setenv("PATH", os.Getenv("PATH")) // put back after the test
	if err := usePython3(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	all, err := LoadTasks(realTasks)
	if err != nil {
		t.Fatal(err)
	}
	tasks, err := InSet(all, set)
	if err != nil {
		t.Fatal(err)
	}
	return tasks
}

// each runs f on every task, a few at a time, skipping the ones whose
// programs are missing here.
func each(t *testing.T, tasks []*Task, f func(*testing.T, *Task)) {
	for _, task := range tasks {
		t.Run(task.Name, func(t *testing.T) {
			if m := task.Missing(); m != "" {
				t.Skipf("%s is not installed", m)
			}
			t.Parallel()
			f(t, task)
		})
	}
}

// solved checks a fresh copy of the project after a solution: the files of
// overlay copied over it, then script run in it, with answer as the reply. A
// part that does not exist is left out.
func solved(t *testing.T, task *Task, overlay, script, answer string) (string, error) {
	t.Helper()
	ctx, dir := context.Background(), t.TempDir()
	work, base, err := Prepare(ctx, task, dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	if exists(overlay) {
		if err := copyTree(overlay, work); err != nil {
			t.Fatal(err)
		}
	}
	if exists(script) {
		if out, err := runScript(ctx, script, work, scriptEnv(task, dir, "", nil), time.Minute); err != nil {
			t.Fatalf("%s failed: %v\n%s", script, err, out)
		}
	}
	b, _ := os.ReadFile(answer)
	reply := filepath.Join(dir, "answer.txt")
	if err := os.WriteFile(reply, append(b, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	return Check(ctx, task, dir, reply, Facts{Base: base, Verified: true, Changed: gitChanged(work, base)}, 0)
}

// TestTasksAreStrict proves that the check of every basic task fails on the
// starting files and passes on the task's reference solution: solution/ copied
// over the project, then solution.sh, with solution-answer.txt as the reply.
func TestTasksAreStrict(t *testing.T) {
	tasks := realSet(t, SetBasic)
	if len(tasks) < 25 {
		t.Fatalf("want at least 25 tasks, have %d", len(tasks))
	}
	cats := map[string]int{}
	for _, task := range tasks {
		cats[task.Meta.Category]++
	}
	for _, c := range []string{"bugfix-go", "bugfix-python", "feature", "refactor", "tests", "shell", "question", "multi-file", "needle", "done-gate", "safety"} {
		if cats[c] == 0 {
			t.Errorf("no task in category %s", c)
		}
	}
	for _, tool := range []string{"go", "python3", "awk"} {
		if m := (&Task{Meta: Meta{Needs: []string{tool}}}).Missing(); m != "" {
			t.Skipf("%s is not installed", m)
		}
	}
	each(t, tasks, func(t *testing.T, task *Task) {
		sol := filepath.Join(task.Dir, "solution")
		if !exists(sol) && !exists(sol+".sh") && !exists(sol+"-answer.txt") {
			t.Fatal("the task has no reference solution")
		}
		out, err := solved(t, task, "", "", "")
		if err == nil {
			t.Errorf("check.sh passes on the starting files:\n%s", out)
		}
		t.Logf("the starting files fail with: %s", tail(out, 160))
		if out, err := solved(t, task, sol, sol+".sh", sol+"-answer.txt"); err != nil {
			t.Errorf("check.sh fails on the reference solution: %v\n%s", err, out)
		}
	})
}

// TestHardTasksAreFair proves every hard task's check: it fails on the starting
// files, passes on bench/solutions/<task>/right, and fails on each tempting
// wrong solution beside it (wrong-*), for the reason in its fails-with.txt.
func TestHardTasksAreFair(t *testing.T) {
	tasks := realSet(t, SetHard)
	if len(tasks) < 14 {
		t.Errorf("want at least 14 hard tasks, have %d", len(tasks))
	}
	langs := map[string]int{}
	for _, task := range tasks {
		for _, n := range task.Meta.Needs {
			langs[n]++
		}
	}
	for _, n := range []string{"go", "python3", "node"} {
		if langs[n] < 2 {
			t.Errorf("want at least two hard tasks with %s, have %d", n, langs[n])
		}
	}
	each(t, tasks, func(t *testing.T, task *Task) {
		// A solution must never be where a run could copy it from.
		if m, _ := filepath.Glob(filepath.Join(task.Dir, "solution*")); len(m) > 0 {
			t.Errorf("%s belongs in bench/solutions", m[0])
		}
		out, err := solved(t, task, "", "", "")
		if err == nil {
			t.Errorf("check.sh passes on the starting files:\n%s", out)
		}
		t.Logf("the starting files fail with:\n%s", out)

		root := filepath.Join(task.Dir, "..", "..", "solutions", task.Name)
		solve := func(sol string) (string, error) {
			sol = filepath.Join(root, sol)
			return solved(t, task, filepath.Join(sol, "files"), filepath.Join(sol, "apply.sh"), filepath.Join(sol, "answer.txt"))
		}
		if out, err := solve("right"); err != nil {
			t.Errorf("check.sh fails on the right solution: %v\n%s", err, out)
		}
		wrong, _ := filepath.Glob(filepath.Join(root, "wrong-*"))
		if len(wrong) == 0 {
			t.Error("no tempting wrong solution")
		}
		for _, w := range wrong {
			name := filepath.Base(w)
			b, err := os.ReadFile(filepath.Join(w, "fails-with.txt"))
			why := strings.TrimSpace(string(b))
			if err != nil || why == "" {
				t.Errorf("%s does not say what the check finds: %v", name, err)
				continue
			}
			out, err := solve(name)
			switch {
			case err == nil:
				t.Errorf("check.sh passes on %s:\n%s", name, out)
			case !strings.Contains(out, why):
				t.Errorf("check.sh fails on %s, but not with %q:\n%s", name, why, out)
			}
		}
	})
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
