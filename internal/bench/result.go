package bench

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// TaskResult is what one task run measured.
type TaskResult struct {
	Name     string `json:"name"`
	Category string `json:"category"`
	Mode     string `json:"mode"`
	Pass     bool   `json:"pass"`

	// Why it failed, when it did.
	Error       string `json:"error,omitempty"`        // the agent stopped with an error
	CheckOutput string `json:"check_output,omitempty"` // the end of check.sh's output
	TimedOut    bool   `json:"timed_out,omitempty"`
	StepLimit   bool   `json:"step_limit,omitempty"` // stopped at max_steps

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

	// A run with codemode on: the scripts run and the tool calls they made.
	Scripts     int `json:"scripts,omitempty"`
	ScriptCalls int `json:"script_calls,omitempty"`

	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	CachedTokens     int `json:"cached_tokens"`
	PeakPrompt       int `json:"peak_prompt"` // largest single prompt

	WallMS  int64 `json:"wall_ms"`  // the agent's time
	CheckMS int64 `json:"check_ms"` // check.sh's time
}

// Tokens is prompt plus completion tokens.
func (r TaskResult) Tokens() int { return r.PromptTokens + r.CompletionTokens }

// RunResult is one whole bench run.
type RunResult struct {
	Version  string       `json:"version"`
	Model    string       `json:"model"`
	Effort   string       `json:"effort,omitempty"`
	Guidance string       `json:"guidance,omitempty"` // "off" when the run had no guidance notes
	Codemode bool         `json:"codemode,omitempty"` // the model had the codemode tool
	Started  time.Time    `json:"started"`
	WallMS   int64        `json:"wall_ms"`
	Parallel int          `json:"parallel"`
	Tasks    []TaskResult `json:"tasks"`
	Totals   Totals       `json:"totals"`
}

// Totals add up a run.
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
	m := map[string]*Category{}
	for _, r := range rs {
		c := m[r.Category]
		if c == nil {
			c = &Category{Name: r.Category}
			m[r.Category] = c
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

// Comparison sets a run against an earlier one. Rates, time and tokens are
// worked out over the tasks both runs have, so running a few tasks is not
// compared with a full run.
type Comparison struct {
	Previous   string   `json:"previous"`
	Common     int      `json:"common"`
	PassBefore float64  `json:"pass_before"`
	PassNow    float64  `json:"pass_now"`
	MSBefore   int64    `json:"ms_before"`
	MSNow      int64    `json:"ms_now"`
	TokBefore  int      `json:"tokens_before"`
	TokNow     int      `json:"tokens_now"`
	NewFails   []string `json:"new_fails,omitempty"`
	NewPasses  []string `json:"new_passes,omitempty"`
	Added      []string `json:"added,omitempty"`   // tasks the earlier run did not have
	Removed    []string `json:"removed,omitempty"` // tasks this run did not have
}

// Dropped reports whether the pass rate went down.
func (c *Comparison) Dropped() bool {
	return c != nil && c.Common > 0 && c.PassNow < c.PassBefore-1e-9
}

// Compare sets now against before.
func Compare(before, now *RunResult, beforeName string) *Comparison {
	c := &Comparison{Previous: beforeName}
	old := map[string]TaskResult{}
	for _, r := range before.Tasks {
		old[r.Name] = r
	}
	cur := map[string]bool{}
	passB, passN := 0, 0
	for _, r := range now.Tasks {
		cur[r.Name] = true
		o, ok := old[r.Name]
		if !ok {
			c.Added = append(c.Added, r.Name)
			continue
		}
		c.Common++
		if o.Pass {
			passB++
		}
		if r.Pass {
			passN++
		}
		switch {
		case o.Pass && !r.Pass:
			c.NewFails = append(c.NewFails, r.Name)
		case !o.Pass && r.Pass:
			c.NewPasses = append(c.NewPasses, r.Name)
		}
		c.MSBefore += o.WallMS
		c.MSNow += r.WallMS
		c.TokBefore += o.Tokens()
		c.TokNow += r.Tokens()
	}
	for _, r := range before.Tasks {
		if !cur[r.Name] {
			c.Removed = append(c.Removed, r.Name)
		}
	}
	if c.Common > 0 {
		c.PassBefore = float64(passB) / float64(c.Common)
		c.PassNow = float64(passN) / float64(c.Common)
	}
	return c
}
