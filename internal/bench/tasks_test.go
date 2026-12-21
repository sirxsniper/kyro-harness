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

// TestTasksAreStrict proves every task's check.sh fails on the starting
// files and passes on the task's reference solution: solution/ copied over
// the project, then solution.sh, with solution-answer.txt as the reply.
func TestTasksAreStrict(t *testing.T) {
	if testing.Short() {
		t.Skip("runs every task's check twice")
	}
	for _, tool := range []string{"sh", "git", "go", "python3", "awk"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	// On Windows python3 is often only the Store's stand-in, which is on the
	// PATH and runs nothing: the tasks that need it are left out there.
	python := exec.Command("python3", "--version").Run() == nil
	tasks, err := LoadTasks(realTasks)
	if err != nil {
		t.Fatal(err)
	}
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
	ctx := context.Background()
	for _, task := range tasks {
		t.Run(task.Name, func(t *testing.T) {
			t.Parallel()
			if !python && mentions(task.Dir, "python3") {
				t.Skip("python3 does not run here")
			}
			sol := filepath.Join(task.Dir, "solution")
			solSh := filepath.Join(task.Dir, "solution.sh")
			solAnswer := filepath.Join(task.Dir, "solution-answer.txt")
			if !exists(sol) && !exists(solSh) && !exists(solAnswer) {
				t.Fatal("the task has no reference solution")
			}

			// The starting files must fail.
			dir := t.TempDir()
			work, base, err := Prepare(ctx, task, dir, 0)
			if err != nil {
				t.Fatal(err)
			}
			answer := filepath.Join(dir, "answer.txt")
			os.WriteFile(answer, []byte("\n"), 0o644)
			out, err := Check(ctx, task, dir, answer, Facts{Base: base, Verified: true, Changed: gitChanged(work, base)}, 0)
			if err == nil {
				t.Errorf("check.sh passes on the starting files:\n%s", out)
			}
			t.Logf("the starting files fail with: %s", tail(out, 160))

			// The reference solution must pass.
			dir = t.TempDir()
			work, base, err = Prepare(ctx, task, dir, 0)
			if err != nil {
				t.Fatal(err)
			}
			if exists(sol) {
				if err := copyTree(sol, work); err != nil {
					t.Fatal(err)
				}
			}
			if exists(solSh) {
				if out, err := runScript(ctx, solSh, work, scriptEnv(task, dir, "", nil), time.Minute); err != nil {
					t.Fatalf("solution.sh failed: %v\n%s", err, out)
				}
			}
			answer = filepath.Join(dir, "answer.txt")
			b, _ := os.ReadFile(solAnswer)
			os.WriteFile(answer, b, 0o644)
			if out, err := Check(ctx, task, dir, answer, Facts{Base: base, Verified: true, Changed: gitChanged(work, base)}, 0); err != nil {
				t.Errorf("check.sh fails on the reference solution: %v\n%s", err, out)
			}
		})
	}
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// mentions reports whether a file of the task names word.
func mentions(dir, word string) bool {
	found := false
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && !found {
			b, _ := os.ReadFile(p)
			found = strings.Contains(string(b), word)
		}
		return nil
	})
	return found
}
