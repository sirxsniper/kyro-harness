package bench

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// TaskResult is what one task run measured.
type TaskResult struct {
	Name     string `json:"name"`
	Set      string `json:"set,omitempty"` // basic or hard; none in results from before there were sets
	Category string `json:"category"`
	Run      int    `json:"run,omitempty"` // which run of the task this is, when each ran more than once
	Mode     string `json:"mode"`
	Pass     bool   `json:"pass"`

	// Why it failed, when it did.
	Error       string `json:"error,omitempty"`        // the agent stopped with an error
	CheckOutput string `json:"check_output,omitempty"` // the end of check.sh's output
	TimedOut    bool   `json:"timed_out,omitempty"`
	StepLimit   bool   `json:"step_limit,omitempty"` // stopped at max_steps
	// Stopped is what the run left running, which Kyro stopped at its end.
	Stopped string `json:"stopped,omitempty"`

	Steps         int      `json:"steps"`               // model replies in the main conversation
	ModelCalls    int      `json:"model_calls"`         // every model call, subagents and summaries included
	ToolCalls     int      `json:"tool_calls"`          // tool calls made (subagents included)
	ToolErrors    int      `json:"tool_errors"`         // tool calls that ended in an error
	TextToolSteps int      `json:"text_tool_steps"`     // replies whose tool calls were read from text
	TextToolCalls int      `json:"text_tool_calls"`     // tool calls read from text
	BadJSON       int      `json:"bad_json"`            // tool calls with arguments that were not valid JSON
	UnknownTools  int      `json:"unknown_tools"`       // calls to tools that do not exist
	Refused       int      `json:"refused"`             // calls refused because they needed approval
	Blocked       int      `json:"blocked"`             // calls blocked outright
	GatePrompts   int      `json:"gate_prompts"`        // times the project's checks failed and went back to the model
	Guides        int      `json:"guides"`              // guidance notes given
	GuideIDs      []string `json:"guide_ids,omitempty"` // which guides, in order
	VerifyPasses  int      `json:"verify_passes"`       // verify calls that passed
	Verified      bool     `json:"verified"`            // no unchecked changes at the end
	Changed       bool     `json:"changed"`             // the agent changed the project's files

	// How the model proved its work: the times Kyro asked it to prove a
	// change or to picture a changed screen, its screenshots of a page
	// ShotWide or more wide and ShotNarrow or less, and whether its last
	// reply said the work is not verified.
	ProofAsks   int  `json:"proof_asks,omitempty"`
	ShotsWide   int  `json:"shots_wide,omitempty"`
	ShotsNarrow int  `json:"shots_narrow,omitempty"`
	NotVerified bool `json:"not_verified,omitempty"`

	// A run with codemode on: the scripts run and the tool calls they made.
	Scripts     int `json:"scripts,omitempty"`
	ScriptCalls int `json:"script_calls,omitempty"`

	// Calls are the model's tool calls, its subagents' included, in the
	// order they began: which tool, and what the call did in a line.
	// Skills are the skills it loaded with the skill tool, in order.
	Calls  []CallRecord `json:"calls,omitempty"`
	Skills []string     `json:"skills,omitempty"`

	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	CachedTokens     int `json:"cached_tokens"`
	PeakPrompt       int `json:"peak_prompt"` // largest single prompt

	WallMS  int64 `json:"wall_ms"`  // the agent's time
	CheckMS int64 `json:"check_ms"` // check.sh's time
}

// CallRecord is one tool call of a run.
type CallRecord struct {
	Tool  string `json:"tool"`
	What  string `json:"what,omitempty"` // Kyro's line for it: the command, the file, the skill
	Args  string `json:"args,omitempty"` // toolpick: its arguments whole, as JSON, for scoring again
	Sub   string `json:"sub,omitempty"`  // the subagent that made it ("" for the main conversation)
	Error bool   `json:"error,omitempty"`
}

// Tokens is prompt plus completion tokens.
func (r TaskResult) Tokens() int { return r.PromptTokens + r.CompletionTokens }

// SetName is the task's set.
func (r TaskResult) SetName() string {
	if r.Set == "" {
		return SetBasic
	}
	return r.Set
}

// RunResult is one whole bench run.
type RunResult struct {
	Version  string       `json:"version"`
	Model    string       `json:"model"`
	Effort   string       `json:"effort,omitempty"`
	Guidance string       `json:"guidance,omitempty"` // "off" when the run had no guidance notes
	Codemode bool         `json:"codemode,omitempty"` // the model had the codemode tool
	Skills   string       `json:"skills,omitempty"`   // "built-in": the skill tool with Kyro's built-in skills; "": no skill tool
	Started  time.Time    `json:"started"`
	WallMS   int64        `json:"wall_ms"`
	Parallel int          `json:"parallel"`
	Repeat   int          `json:"repeat,omitempty"` // runs of each task, when more than one
	Tasks    []TaskResult `json:"tasks"`
	Totals   Totals       `json:"totals"`
}

// Totals add up a run. Tasks counts runs of tasks: three for one that ran
// three times.
type Totals struct {
	Tasks            int     `json:"tasks"`
	Passed           int     `json:"passed"`
	PassRate         float64 `json:"pass_rate"`
	Changed          int     `json:"changed"`  // runs that changed files
	Verified         int     `json:"verified"` // of those, runs that ended verified
	Steps            int     `json:"steps"`
	ToolCalls        int     `json:"tool_calls"`
	ToolErrors       int     `json:"tool_errors"`
	TextToolCalls    int     `json:"text_tool_calls"`
	BadJSON          int     `json:"bad_json"`
	GatePrompts      int     `json:"gate_prompts"`
	Guides           int     `json:"guides"`
	TimedOut         int     `json:"timed_out"`
	PromptTokens     int     `json:"prompt_tokens"`
	CompletionTokens int     `json:"completion_tokens"`
	CachedTokens     int     `json:"cached_tokens"`
	AgentMS          int64   `json:"agent_ms"` // the agents' time added up

	Scripts     int `json:"scripts,omitempty"`      // codemode scripts run
	ScriptCalls int `json:"script_calls,omitempty"` // tool calls those scripts made

	ProofAsks   int `json:"proof_asks,omitempty"`
	ShotsWide   int `json:"shots_wide,omitempty"`
	ShotsNarrow int `json:"shots_narrow,omitempty"`
	NotVerified int `json:"not_verified,omitempty"` // runs whose last reply said not verified
}

// Sum adds up task results.
func Sum(rs []TaskResult) Totals {
	var t Totals
	for _, r := range rs {
		t.Tasks++
		if r.Pass {
			t.Passed++
		}
		if r.Changed {
			t.Changed++
			if r.Verified {
				t.Verified++
			}
		}
		if r.TimedOut {
			t.TimedOut++
		}
		t.Steps += r.Steps
		t.ToolCalls += r.ToolCalls
		t.ToolErrors += r.ToolErrors
		t.TextToolCalls += r.TextToolCalls
		t.BadJSON += r.BadJSON
		t.GatePrompts += r.GatePrompts
		t.Guides += r.Guides
		t.PromptTokens += r.PromptTokens
		t.CompletionTokens += r.CompletionTokens
		t.CachedTokens += r.CachedTokens
		t.AgentMS += r.WallMS
		t.Scripts += r.Scripts
		t.ScriptCalls += r.ScriptCalls
		t.ProofAsks += r.ProofAsks
		t.ShotsWide += r.ShotsWide
		t.ShotsNarrow += r.ShotsNarrow
		if r.NotVerified {
			t.NotVerified++
		}
	}
	if t.Tasks > 0 {
		t.PassRate = float64(t.Passed) / float64(t.Tasks)
	}
	return t
}

// Category is one category's totals.
type Category struct {
	Name   string
	Tasks  int
	Passed int
}

// ByCategory groups results by category, sorted by name.
func ByCategory(rs []TaskResult) []Category {
	return groupBy(rs, func(r TaskResult) string { return r.Category })
}

// BySet groups results by set, sorted by name.
func BySet(rs []TaskResult) []Category { return groupBy(rs, TaskResult.SetName) }

func groupBy(rs []TaskResult, key func(TaskResult) string) []Category {
	m := map[string]*Category{}
	for _, r := range rs {
		k := key(r)
		c := m[k]
		if c == nil {
			c = &Category{Name: k}
			m[k] = c
		}
		c.Tasks++
		if r.Pass {
			c.Passed++
		}
	}
	var out []Category
	for _, c := range m {
		out = append(out, *c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// TaskRuns is one task with all its runs in a result.
type TaskRuns struct {
	Name   string
	Runs   []TaskResult
	Passed int
}

// Rate is the share of the runs that passed.
func (t TaskRuns) Rate() float64 { return float64(t.Passed) / float64(max(len(t.Runs), 1)) }

// Score is the pass rate in words: "2 of 3".
func (t TaskRuns) Score() string { return fmt.Sprintf("%d of %d", t.Passed, len(t.Runs)) }

// mean is the mean of a figure over the runs.
func (t TaskRuns) mean(f func(TaskResult) int64) int64 {
	var sum int64
	for _, r := range t.Runs {
		sum += f(r)
	}
	n := int64(max(len(t.Runs), 1))
	return (sum + n/2) / n
}

// ByTask groups the results of each task, in the order the tasks first come.
func ByTask(rs []TaskResult) []TaskRuns {
	var out []TaskRuns
	at := map[string]int{}
	for _, r := range rs {
		i, ok := at[r.Name]
		if !ok {
			i = len(out)
			at[r.Name] = i
			out = append(out, TaskRuns{Name: r.Name})
		}
		out[i].Runs = append(out[i].Runs, r)
		if r.Pass {
			out[i].Passed++
		}
	}
	return out
}

// StampFormat names result files; it sorts in time order.
const StampFormat = "2006-01-02T15-04-05"

// Save writes the run to dir/<stamp>.json and returns the path.
func Save(dir string, r *RunResult) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	r.Totals = Sum(r.Tasks)
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return "", err
	}
	stamp := r.Started.Format(StampFormat)
	p := filepath.Join(dir, stamp+".json")
	for i := 2; ; i++ { // two runs in the same second keep both files
		if _, err := os.Stat(p); err != nil {
			break
		}
		p = filepath.Join(dir, fmt.Sprintf("%s-%d.json", stamp, i))
	}
	return p, os.WriteFile(p, append(b, '\n'), 0o644)
}

// Load reads a result file.
func Load(path string) (*RunResult, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	r := &RunResult{}
	if err := json.Unmarshal(b, r); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	r.Totals = Sum(r.Tasks)
	return r, nil
}

// ResultFiles lists the result files in dir, oldest first.
func ResultFiles(dir string) []string {
	entries, _ := os.ReadDir(dir)
	var out []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	sort.Slice(out, func(i, j int) bool { return resultKey(out[i]) < resultKey(out[j]) })
	return out
}

// resultKey orders result files by time; a second run in the same second
// (stamp-2.json) comes after the first (stamp.json).
func resultKey(path string) string { return strings.TrimSuffix(filepath.Base(path), ".json") }

// Previous returns the newest result file in dir older than path ("" if none).
func Previous(dir, path string) string {
	key := resultKey(path)
	prev := ""
	for _, f := range ResultFiles(dir) {
		if resultKey(f) < key {
			prev = f
		}
	}
	return prev
}

// CompareWithPrevious sets the result in path against the newest earlier one
// in its folder that shares a task with it, so a run of the hard set is not
// put beside one of the basic set. It is nil when there is none.
func CompareWithPrevious(dir, path string, now *RunResult) *Comparison {
	for p := Previous(dir, path); p != ""; p = Previous(dir, p) {
		before, err := Load(p)
		if err != nil {
			continue
		}
		if c := Compare(before, now, p); c.Common > 0 {
			return c
		}
	}
	return nil
}

// Comparison sets a run against an earlier one. Rates, time and tokens are
// worked out over the tasks both runs have, so running a few tasks is not
// compared with a full run. A task that ran more than once counts as much as
// one that ran once: with its pass rate, and the time and tokens of one run.
type Comparison struct {
	Previous   string  `json:"previous"`
	Before     string  `json:"before,omitempty"` // what the earlier run was: model and version
	Now        string  `json:"now,omitempty"`
	Common     int     `json:"common"`
	RunsBefore int     `json:"runs_before"` // runs of the shared tasks
	RunsNow    int     `json:"runs_now"`
	PassBefore float64 `json:"pass_before"`
	PassNow    float64 `json:"pass_now"`
	MSBefore   int64   `json:"ms_before"`
	MSNow      int64   `json:"ms_now"`
	TokBefore  int     `json:"tokens_before"`
	TokNow     int     `json:"tokens_now"`

	Sets []SetRates `json:"sets,omitempty"` // the pass rates by set, when the shared tasks are of more than one

	NewFails  []string `json:"new_fails,omitempty"`  // tasks that pass less often
	NewPasses []string `json:"new_passes,omitempty"` // tasks that pass more often
	Added     []string `json:"added,omitempty"`      // tasks the earlier run did not have
	Removed   []string `json:"removed,omitempty"`    // tasks this run did not have
}

// SetRates are the pass rates of one set's shared tasks.
type SetRates struct {
	Name   string  `json:"name"`
	Common int     `json:"common"`
	Before float64 `json:"before"`
	Now    float64 `json:"now"`
}

// ByChance is how far apart the two pass rates can be when nothing changed:
// two standard errors, for this many runs at the pass rate of both together.
func (c *Comparison) ByChance() float64 {
	if c.RunsBefore == 0 || c.RunsNow == 0 {
		return 0
	}
	b, n := float64(c.RunsBefore), float64(c.RunsNow)
	p := (c.PassBefore*b + c.PassNow*n) / (b + n)
	return 2 * math.Sqrt(p*(1-p)*(1/b+1/n))
}

// Dropped reports whether the pass rate went down.
func (c *Comparison) Dropped() bool {
	return c != nil && c.Common > 0 && c.PassNow < c.PassBefore-1e-9
}

// Compare sets now against before.
func Compare(before, now *RunResult, beforeName string) *Comparison {
	c := &Comparison{Previous: beforeName, Before: before.what(), Now: now.what()}
	old := map[string]TaskRuns{}
	for _, t := range ByTask(before.Tasks) {
		old[t.Name] = t
	}
	cur := map[string]bool{}
	sets := map[string]*SetRates{}
	ms := func(r TaskResult) int64 { return r.WallMS }
	tok := func(r TaskResult) int64 { return int64(r.Tokens()) }
	for _, t := range ByTask(now.Tasks) {
		cur[t.Name] = true
		o, ok := old[t.Name]
		if !ok {
			c.Added = append(c.Added, t.Name)
			continue
		}
		c.Common++
		c.RunsBefore += len(o.Runs)
		c.RunsNow += len(t.Runs)
		c.PassBefore += o.Rate()
		c.PassNow += t.Rate()
		name := t.Name
		if len(o.Runs) > 1 || len(t.Runs) > 1 {
			name += fmt.Sprintf(" (%s, now %s)", o.Score(), t.Score())
		}
		switch d := t.Rate() - o.Rate(); {
		case d < -1e-9:
			c.NewFails = append(c.NewFails, name)
		case d > 1e-9:
			c.NewPasses = append(c.NewPasses, name)
		}
		c.MSBefore += o.mean(ms)
		c.MSNow += t.mean(ms)
		c.TokBefore += int(o.mean(tok))
		c.TokNow += int(t.mean(tok))

		k := t.Runs[0].SetName()
		s := sets[k]
		if s == nil {
			s = &SetRates{Name: k}
			sets[k] = s
		}
		s.Common++
		s.Before += o.Rate()
		s.Now += t.Rate()
	}
	for _, t := range ByTask(before.Tasks) {
		if !cur[t.Name] {
			c.Removed = append(c.Removed, t.Name)
		}
	}
	if c.Common > 0 {
		c.PassBefore /= float64(c.Common)
		c.PassNow /= float64(c.Common)
	}
	if len(sets) > 1 {
		for _, s := range sets {
			s.Before /= float64(s.Common)
			s.Now /= float64(s.Common)
			c.Sets = append(c.Sets, *s)
		}
		sort.Slice(c.Sets, func(i, j int) bool { return c.Sets[i].Name < c.Sets[j].Name })
	}
	return c
}

// what names a run beside another: the model and version, and what else sets
// it apart.
func (r *RunResult) what() string {
	s := fmt.Sprintf("`%s`, Kyro %s", r.Model, r.Version)
	if r.Effort != "" {
		s += ", effort " + r.Effort
	}
	if r.Guidance == "off" {
		s += ", guidance off"
	}
	if r.Codemode {
		s += ", codemode on"
	}
	if r.Skills != "" {
		s += ", skills " + r.Skills
	}
	if r.Repeat > 1 {
		s += fmt.Sprintf(", %d runs of each task", r.Repeat)
	}
	return s
}
