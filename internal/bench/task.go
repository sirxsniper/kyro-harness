// Package bench runs Kyro against a set of small, checkable tasks and
// records how it did: pass or fail, steps, tool calls, tokens and time.
//
// A task is a folder bench/tasks/<name>/ holding:
//
//	task.md    the request, sent as the user's message
//	files/     the starting project, copied fresh for every run
//	check.sh   exit 0 means the task passed; runs in the copy after the agent
//	meta.json  {"category", "max_steps", "timeout_sec", "mode"}
//	setup.sh   optional: runs in the copy before the agent, to make large files
//	hidden/    optional: anything check.sh needs that the agent must not see
package bench

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// Defaults for meta.json fields left out.
const (
	DefaultMaxSteps   = 40
	DefaultTimeoutSec = 300
)

// Meta is a task's meta.json.
type Meta struct {
	Category   string `json:"category"`
	MaxSteps   int    `json:"max_steps"`
	TimeoutSec int    `json:"timeout_sec"`
	Mode       string `json:"mode"` // full (default), auto or ask
}

// Task is one loaded task.
type Task struct {
	Name   string
	Dir    string // absolute path of the task folder
	Prompt string
	Meta   Meta
}

// HasFiles reports whether the task has a starting project.
func (t *Task) HasFiles() bool {
	fi, err := os.Stat(filepath.Join(t.Dir, "files"))
	return err == nil && fi.IsDir()
}

// HasSetup reports whether the task has a setup.sh.
func (t *Task) HasSetup() bool {
	_, err := os.Stat(filepath.Join(t.Dir, "setup.sh"))
	return err == nil
}

// Mode is the permission mode the task runs in.
func (t *Task) Mode() permission.Mode {
	m, _ := permission.ParseMode(t.Meta.Mode)
	return m
}

// LoadTask reads and checks one task folder.
func LoadTask(dir string) (*Task, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	name := filepath.Base(abs)
	t := &Task{Name: name, Dir: abs}
	b, err := os.ReadFile(filepath.Join(abs, "task.md"))
	if err != nil {
		return nil, fmt.Errorf("task %s: no task.md", name)
	}
	t.Prompt = strings.TrimSpace(string(b))
	if t.Prompt == "" {
		return nil, fmt.Errorf("task %s: task.md is empty", name)
	}
	if fi, err := os.Stat(filepath.Join(abs, "check.sh")); err != nil || fi.IsDir() {
		return nil, fmt.Errorf("task %s: no check.sh", name)
	}
	mb, err := os.ReadFile(filepath.Join(abs, "meta.json"))
	if err != nil {
		return nil, fmt.Errorf("task %s: no meta.json", name)
	}
	dec := json.NewDecoder(strings.NewReader(string(mb)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&t.Meta); err != nil {
		return nil, fmt.Errorf("task %s: meta.json: %v", name, err)
	}
	if t.Meta.Category == "" {
		return nil, fmt.Errorf("task %s: meta.json has no category", name)
	}
	if t.Meta.Mode == "" {
		t.Meta.Mode = "full"
	}
	if _, ok := permission.ParseMode(t.Meta.Mode); !ok {
		return nil, fmt.Errorf("task %s: unknown mode %q (full, auto, ask)", name, t.Meta.Mode)
	}
	if t.Meta.MaxSteps < 0 || t.Meta.TimeoutSec < 0 {
		return nil, fmt.Errorf("task %s: max_steps and timeout_sec cannot be negative", name)
	}
	if t.Meta.MaxSteps == 0 {
		t.Meta.MaxSteps = DefaultMaxSteps
	}
	if t.Meta.TimeoutSec == 0 {
		t.Meta.TimeoutSec = DefaultTimeoutSec
	}
	return t, nil
}

// LoadTasks reads every task under dir, sorted by name. Folders whose name
// starts with "." or "_" are skipped.
func LoadTasks(dir string) ([]*Task, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("cannot read the tasks folder: %w", err)
	}
	var out []*Task
	var errs []error
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") || strings.HasPrefix(e.Name(), "_") {
			continue
		}
		t, err := LoadTask(filepath.Join(dir, e.Name()))
		if err != nil {
			errs = append(errs, err)
			continue
		}
		out = append(out, t)
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Select keeps the named tasks, in the order given. An empty list keeps all.
func Select(all []*Task, names []string) ([]*Task, error) {
	if len(names) == 0 {
		return all, nil
	}
	by := map[string]*Task{}
	for _, t := range all {
		by[t.Name] = t
	}
	var out []*Task
	seen := map[string]bool{}
	var missing []string
	for _, n := range names {
		n = strings.TrimSpace(n)
		if n == "" || seen[n] {
			continue
		}
		seen[n] = true
		t, ok := by[n]
		if !ok {
			missing = append(missing, n)
			continue
		}
		out = append(out, t)
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("no task named %s", strings.Join(missing, ", "))
	}
	return out, nil
}
