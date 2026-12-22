package bench

import (
	"bytes"
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSetsAndNeeds(t *testing.T) {
	root := t.TempDir()
	writeTask(t, root, "a-old", "Do a.", `{"category":"x"}`, "true", nil)
	writeTask(t, root, "b-hard", "Do b.", `{"category":"x","set":"hard","needs":["no-such-program-here"]}`, "true", nil)
	writeTask(t, root, "c-basic", "Do c.", `{"category":"x","set":"basic","needs":["git"]}`, "true", nil)
	tasks, err := LoadTasks(root)
	if err != nil {
		t.Fatal(err)
	}
	for set, want := range map[string]string{SetBasic: "a-old c-basic", SetHard: "b-hard", SetAll: "a-old b-hard c-basic"} {
		in, err := InSet(tasks, set)
		var names []string
		for _, x := range in {
			names = append(names, x.Name)
		}
		if err != nil || strings.Join(names, " ") != want {
			t.Errorf("set %s: %v (%v), want %s", set, names, err, want)
		}
	}
	if _, err := InSet(tasks, "easy"); err == nil || !strings.Contains(err.Error(), "easy") {
		t.Errorf("unknown set: %v", err)
	}
	if a, b, c := tasks[0].Missing(), tasks[1].Missing(), tasks[2].Missing(); a != "" || b != "no-such-program-here" || c != "" {
		t.Errorf("missing: %q %q %q", a, b, c)
	}
}

func TestRunRepeats(t *testing.T) {
	srv := scriptServer(t, map[string][]step{"alpha": {{text: "alpha answer"}}, "beta": {{text: "beta answer"}}})
	root := t.TempDir()
	// Passes in the first and the third run only: the run folder has the number.
	writeTask(t, root, "t1", "Say alpha.", `{"category":"question","set":"hard"}`, "case \"$RUN_DIR\" in *t1.2) echo second; exit 1;; esac\n", nil)
	writeTask(t, root, "t2", "Say beta.", `{"category":"question"}`, "grep -q 'beta answer' \"$ANSWER\"\n", nil)
	tasks, err := LoadTasks(root)
	if err != nil {
		t.Fatal(err)
	}
	var progress bytes.Buffer
	res, err := Run(context.Background(), tasks, Options{Model: testModel(srv.URL), WorkDir: t.TempDir(), Repeat: 3, Progress: &progress})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range res.Tasks {
		got = append(got, fmt.Sprintf("%s/%s/%d/%v", r.Name, r.Set, r.Run, r.Pass))
	}
	if want := "t1/hard/1/true t1/hard/2/false t1/hard/3/true t2/basic/1/true t2/basic/2/true t2/basic/3/true"; strings.Join(got, " ") != want {
		t.Fatalf("results\n got %s\nwant %s", strings.Join(got, " "), want)
	}
	if res.Repeat != 3 || res.Totals.Tasks != 6 || res.Totals.Passed != 5 {
		t.Fatalf("totals: %+v", res)
	}
	// Every task runs once before any runs again.
	lines := strings.Split(strings.TrimSpace(progress.String()), "\n")
	for i, want := range []string{"t1", "t2", "t1", "t2", "t1", "t2"} {
		if !strings.Contains(lines[i], want) || !strings.Contains(lines[i], fmt.Sprintf("run %d of 3", i/2+1)) {
			t.Fatalf("progress line %d: %q", i+1, lines[i])
		}
	}
	md := Report(res, nil)
	for _, want := range []string{
		"2 tasks run 3 times each",
		"| basic | 3 of 3 | 100% |", "| hard | 2 of 3 | 67% |",
		"## Tasks, basic set", "## Tasks, hard set",
		"| t1 | question | full | **2 of 3** |", "| t2 | question | full | 3 of 3 |",
		"### t1, run 2",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("report lacks %q\n%s", want, md)
		}
	}
}

// many is a task that ran some times and passed a part of them.
func many(name, set string, passed, runs int) []TaskResult {
	var out []TaskResult
	for i := 1; i <= runs; i++ {
		out = append(out, TaskResult{Name: name, Set: set, Category: "x", Run: i, Pass: i <= passed, WallMS: 1000, PromptTokens: 100})
	}
	return out
}

func TestCompareRepeatsAndSets(t *testing.T) {
	before := run(time.Now(), append(many("a", SetHard, 1, 3), many("b", "", 1, 1)...)...) // b is from before there were sets
	now := run(time.Now(), append(many("a", SetHard, 3, 3), many("b", SetBasic, 2, 3)...)...)
	now.Repeat, now.Model = 3, "other"
	c := Compare(before, now, "old.json")
	near := func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }
	if c.Common != 2 || c.RunsBefore != 4 || c.RunsNow != 6 || !near(c.PassBefore, 2.0/3) || !near(c.PassNow, 5.0/6) || c.Dropped() {
		t.Fatalf("comparison: %+v", c)
	}
	if c.MSBefore != 2000 || c.MSNow != 2000 || c.TokNow != 200 { // of one run of each task
		t.Fatalf("sums: %+v", c)
	}
	if fmt.Sprint(c.NewPasses) != "[a (1 of 3, now 3 of 3)]" || fmt.Sprint(c.NewFails) != "[b (1 of 1, now 2 of 3)]" {
		t.Fatalf("lists: %+v", c)
	}
	if len(c.Sets) != 2 || c.Sets[0].Name != SetBasic || c.Sets[1].Name != SetHard || !near(c.Sets[1].Before, 1.0/3) || c.Sets[1].Now != 1 {
		t.Fatalf("sets: %+v", c.Sets)
	}
	md := Report(now, c)
	for _, want := range []string{
		"Before: `m`, Kyro test. Now: `other`, Kyro test, 3 runs of each task.",
		"| Pass rate, hard set (1 tasks) | 33% | 100% | +67 points |",
		"no proof of a difference: with 4 and 6 runs",
		"Passing less often: b (1 of 1, now 2 of 3).", "Passing more often: a (1 of 3, now 3 of 3).",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("report lacks %q\n%s", want, md)
		}
	}
}

func TestByChance(t *testing.T) {
	c := &Comparison{RunsBefore: 42, RunsNow: 42, PassBefore: 0.4, PassNow: 0.6}
	if got := c.ByChance(); math.Abs(got-0.2182) > 0.0001 {
		t.Errorf("42 runs each: %v", got)
	}
	if got := (&Comparison{RunsBefore: 5, RunsNow: 5, PassBefore: 1, PassNow: 1}).ByChance(); got != 0 {
		t.Errorf("all passed: %v", got)
	}
	if got := (&Comparison{}).ByChance(); got != 0 {
		t.Errorf("no runs: %v", got)
	}
}

// A run of the hard set is compared with the last one of the hard set, not
// with the run of the basic set in between.
func TestCompareWithPreviousOfTheSameSet(t *testing.T) {
	dir := t.TempDir()
	t0 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.Local)
	first, _ := Save(dir, run(t0, many("h", SetHard, 1, 1)...))
	os.WriteFile(filepath.Join(dir, "2026-12-01T10-30-00.json"), []byte("{"), 0o644) // broken: passed over
	Save(dir, run(t0.Add(time.Hour), many("b", SetBasic, 1, 1)...))
	now := run(t0.Add(2*time.Hour), many("h", SetHard, 0, 1)...)
	last, _ := Save(dir, now)
	c := CompareWithPrevious(dir, last, now)
	if c == nil || c.Previous != first || !c.Dropped() {
		t.Fatalf("compared with %+v, want %s", c, first)
	}
	other := run(t0.Add(3*time.Hour), many("z", SetHard, 1, 1)...)
	p, _ := Save(dir, other)
	if c := CompareWithPrevious(dir, p, other); c != nil {
		t.Fatalf("nothing shared, yet %+v", c)
	}
}
