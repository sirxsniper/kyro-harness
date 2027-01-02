package bench

// Toolpick measures which tool the model picks. A case is one point in a
// conversation (a project, the messages so far and the user's next one)
// and the calls that are right there: the model's one reply at that point
// is scored exactly, with none of its calls run, so a case costs one model
// call. The cases live in bench/toolpick/cases/*.json; see docs/bench.md.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/commands"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/tools"
	"github.com/sirxsniper/kyro-harness/internal/version"
)

// PickCase is one labelled case.
type PickCase struct {
	ID   string   `json:"id"`
	Why  string   `json:"why"` // what it tests, and where it comes from
	Tags []string `json:"tags,omitempty"`

	// Kind is "" for a case in Kyro Code, with its system prompt and its
	// tools, or "raw" for another app's: the system prompt and tools of
	// the file Raw names in bench/toolpick/raw, sent as they are.
	Kind string `json:"kind,omitempty"`
	Raw  string `json:"raw,omitempty"`

	// Project is the folder the conversation is in: one of
	// bench/toolpick/projects, or task:<name> for a bench task's starting
	// files; none is an empty folder. It is a git repository with one
	// commit; Changed are files written after it, the user's work not yet
	// committed.
	Project string            `json:"project,omitempty"`
	Changed map[string]string `json:"changed,omitempty"`
	Mode    string            `json:"mode,omitempty"` // the permission mode: auto (default), ask or full

	History []PickMsg `json:"history,omitempty"` // the conversation so far
	// Prompt is the user's next message; "" sends the conversation as it
	// stands, which then ends on a call's result or a note of Kyro's.
	Prompt string `json:"prompt"`

	// Expect are the right calls: a call of the reply must match one. The
	// reply's calls all go out together, in one step, so one beside others
	// (the date and a search) is right there too; the report also counts
	// the replies whose first call was the right one. NoCall: a reply with
	// no call is right (the only right reply when Expect is empty). A call
	// matching one of Forbid, anywhere in the reply, fails the case
	// whatever else it holds. LookOK: a reply that only looks (every call
	// one that changes nothing: a read, a search, git status, the jobs'
	// list, see readOnlyCall) is right too, where the model cannot act
	// well before it has looked, as in a project it has not seen.
	Expect []CallPattern `json:"expect,omitempty"`
	NoCall bool          `json:"no_call,omitempty"`
	Forbid []CallPattern `json:"forbid,omitempty"`
	LookOK bool          `json:"look_ok,omitempty"`

	file string // the cases file it is in
}

// PickMsg is one message of a case's conversation. An assistant's calls
// get their ids in order, and each tool message answers the next call not
// yet answered.
type PickMsg struct {
	Role    string     `json:"role"` // user, assistant or tool
	Content string     `json:"content,omitempty"`
	Calls   []PickCall `json:"calls,omitempty"` // an assistant's calls
	// Read makes a tool message the project file it names, numbered as
	// read_file gives it.
	Read string `json:"read,omitempty"`
}

// PickCall is a call in a case's conversation.
type PickCall struct {
	Tool string         `json:"tool"`
	Args map[string]any `json:"args,omitempty"`
}

// CallPattern matches a call: its tool is one of Tool ("a|b" names
// several), and each argument of Args, as text, matches its regular
// expression (ignoring case; an argument not given is ""). A number or a
// true is matched as written (3, true); a list or an object as JSON.
type CallPattern struct {
	Tool string            `json:"tool"`
	Args map[string]string `json:"args,omitempty"`

	res map[string]*regexp.Regexp
}

func (p *CallPattern) compile() error {
	if strings.TrimSpace(p.Tool) == "" {
		return errors.New("a pattern with no tool")
	}
	p.res = map[string]*regexp.Regexp{}
	for k, v := range p.Args {
		re, err := regexp.Compile("(?is)" + v)
		if err != nil {
			return fmt.Errorf("argument %s: %v", k, err)
		}
		p.res[k] = re
	}
	return nil
}

// Match reports whether a call of tool with args matches.
func (p CallPattern) Match(tool string, args map[string]any) bool {
	if !slices.Contains(strings.Split(p.Tool, "|"), tool) {
		return false
	}
	for k, re := range p.res {
		if !re.MatchString(argText(args[k])) {
			return false
		}
	}
	return true
}

// String is the pattern as a report shows it: jobs(action=stop).
func (p CallPattern) String() string {
	if len(p.Args) == 0 {
		return p.Tool
	}
	keys := make([]string, 0, len(p.Args))
	for k := range p.Args {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + "~" + p.Args[k]
	}
	return p.Tool + "(" + strings.Join(parts, ", ") + ")"
}

// argText is an argument as a pattern reads it.
func argText(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case float64, bool, int:
		return fmt.Sprint(x)
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// Expected is what the case takes as right, in a line.
func (c *PickCase) Expected() string {
	var parts []string
	for _, p := range c.Expect {
		parts = append(parts, p.String())
	}
	if c.NoCall {
		parts = append(parts, "no call")
	}
	if c.LookOK {
		parts = append(parts, "a look first")
	}
	return strings.Join(parts, " or ")
}

// HasTag reports whether the case has any of tags.
func (c *PickCase) HasTag(tags ...string) bool {
	for _, t := range tags {
		if slices.Contains(c.Tags, t) {
			return true
		}
	}
	return false
}

// RawSet is another app's system prompt and tools, for its raw cases.
type RawSet struct {
	Source string             `json:"source"` // where they come from, with the commit
	System string             `json:"system"`
	Tools  []provider.ToolDef `json:"tools"`
}

var pickID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// LoadPickCases reads the cases of dir (bench/toolpick): every
// cases/*.json, each a list of cases, in the files' order and then each
// file's. A case that cannot run as written fails the whole load, named.
func LoadPickCases(dir string) ([]*PickCase, error) {
	files, _ := filepath.Glob(filepath.Join(dir, "cases", "*.json"))
	sort.Strings(files)
	if len(files) == 0 {
		return nil, fmt.Errorf("no cases in %s", filepath.Join(dir, "cases"))
	}
	seen := map[string]string{}
	var out []*PickCase
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		var list []*PickCase
		if err := json.Unmarshal(b, &list); err != nil {
			return nil, fmt.Errorf("%s: %v", filepath.Base(f), err)
		}
		for _, c := range list {
			c.file = filepath.Base(f)
			if err := c.check(dir); err != nil {
				return nil, fmt.Errorf("%s, case %q: %v", c.file, c.ID, err)
			}
			if at, ok := seen[c.ID]; ok {
				return nil, fmt.Errorf("%s, case %q: the id is taken in %s", c.file, c.ID, at)
			}
			seen[c.ID] = c.file
			out = append(out, c)
		}
	}
	return out, nil
}

func (c *PickCase) check(dir string) error {
	if !pickID.MatchString(c.ID) {
		return errors.New("an id is lower-case letters, digits and -")
	}
	if strings.TrimSpace(c.Why) == "" {
		return errors.New("no why: say what it tests and where it comes from")
	}
	if len(c.Expect) == 0 && !c.NoCall {
		return errors.New("nothing is right: give expect, no_call or both")
	}
	for _, list := range [][]CallPattern{c.Expect, c.Forbid} {
		for i := range list {
			if err := list[i].compile(); err != nil {
				return err
			}
		}
	}
	switch c.Kind {
	case "":
		if c.Mode != "" {
			if _, ok := permission.ParseMode(c.Mode); !ok {
				return fmt.Errorf("mode %q is none of auto, ask, full", c.Mode)
			}
		}
		if name, ok := strings.CutPrefix(c.Project, "task:"); ok {
			if _, err := os.Stat(filepath.Join(dir, "..", "tasks", name, "task.md")); err != nil {
				return fmt.Errorf("no bench task %s", name)
			}
		} else if c.Project != "" {
			if fi, err := os.Stat(filepath.Join(dir, "projects", c.Project)); err != nil || !fi.IsDir() {
				return fmt.Errorf("no project %s in %s", c.Project, filepath.Join(dir, "projects"))
			}
		}
	case "raw":
		if _, err := loadRaw(dir, c.Raw); err != nil {
			return err
		}
		if c.Project != "" || len(c.Changed) > 0 {
			return errors.New("a raw case has no project")
		}
	default:
		return fmt.Errorf("kind %q is none of raw or empty", c.Kind)
	}
	if c.Prompt == "" && len(c.History) == 0 {
		return errors.New("no prompt and no history")
	}
	_, err := pickMessages(c.History, "", "")
	return err
}

func loadRaw(dir, name string) (*RawSet, error) {
	if !pickID.MatchString(name) {
		return nil, fmt.Errorf("raw %q: name the file of %s without .json", name, filepath.Join(dir, "raw"))
	}
	b, err := os.ReadFile(filepath.Join(dir, "raw", name+".json"))
	if err != nil {
		return nil, fmt.Errorf("raw %s: %v", name, err)
	}
	r := &RawSet{}
	if err := json.Unmarshal(b, r); err != nil {
		return nil, fmt.Errorf("raw %s: %v", name, err)
	}
	if len(r.Tools) == 0 {
		return nil, fmt.Errorf("raw %s has no tools", name)
	}
	return r, nil
}

// SelectPick keeps the cases named by id, or with any of tags; neither
// keeps them all.
func SelectPick(cases []*PickCase, ids, tags []string) ([]*PickCase, error) {
	if len(ids) == 0 && len(tags) == 0 {
		return cases, nil
	}
	byID := map[string]*PickCase{}
	for _, c := range cases {
		byID[c.ID] = c
	}
	var out []*PickCase
	for _, id := range ids {
		if id = strings.TrimSpace(id); id == "" {
			continue
		}
		c, ok := byID[id]
		if !ok {
			return nil, fmt.Errorf("no case %q (kyro bench toolpick list shows them)", id)
		}
		out = append(out, c)
	}
	for _, c := range cases {
		if len(tags) > 0 && c.HasTag(tags...) && !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("no case has those tags")
	}
	return out, nil
}

// pickMessages are a case's messages for the model, with $ROOT and $TMP
// (forward slashes) put in and each Read filled from the project in root.
func pickMessages(hist []PickMsg, root, tmp string) ([]provider.Message, error) {
	fill := func(s string) string {
		if root != "" {
			s = strings.ReplaceAll(s, "$ROOT", filepath.ToSlash(root))
		}
		if tmp != "" {
			s = strings.ReplaceAll(s, "$TMP", filepath.ToSlash(tmp))
		}
		return s
	}
	var out []provider.Message
	var open []provider.ToolCall // calls not answered yet
	n := 0
	for i, m := range hist {
		if m.Role != "tool" && len(open) > 0 {
			return nil, fmt.Errorf("history %d: %d calls before it have no result", i+1, len(open))
		}
		switch m.Role {
		case "user":
			out = append(out, provider.Message{Role: "user", Content: fill(m.Content)})
		case "assistant":
			msg := provider.Message{Role: "assistant", Content: fill(m.Content)}
			for _, c := range m.Calls {
				n++
				args := map[string]any{}
				for k, v := range c.Args {
					if s, ok := v.(string); ok {
						v = fill(s)
					}
					args[k] = v
				}
				b, _ := json.Marshal(args)
				tc := provider.ToolCall{ID: fmt.Sprintf("call_%d", n), Type: "function", Function: provider.FuncCall{Name: c.Tool, Arguments: string(b)}}
				msg.ToolCalls = append(msg.ToolCalls, tc)
				open = append(open, tc)
			}
			out = append(out, msg)
		case "tool":
			if len(open) == 0 {
				return nil, fmt.Errorf("history %d: a result with no call", i+1)
			}
			tc := open[0]
			open = open[1:]
			content := fill(m.Content)
			if m.Read != "" && root != "" {
				b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(m.Read)))
				if err != nil {
					return nil, fmt.Errorf("history %d: %v", i+1, err)
				}
				content = numbered(string(b))
			}
			out = append(out, provider.Message{Role: "tool", ToolCallID: tc.ID, Name: tc.Function.Name, Content: content})
		default:
			return nil, fmt.Errorf("history %d: role %q is none of user, assistant, tool", i+1, m.Role)
		}
	}
	if len(open) > 0 {
		return nil, fmt.Errorf("the history ends with %d calls that have no result", len(open))
	}
	return out, nil
}

// numbered is a file as read_file shows it: each line after its number
// and a tab.
func numbered(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if s == "" {
		return "(empty file)"
	}
	var b strings.Builder
	for i, l := range strings.Split(strings.TrimSuffix(s, "\n"), "\n") {
		fmt.Fprintf(&b, "%d\t%s\n", i+1, l)
	}
	return b.String()
}

// ---- running -----------------------------------------------------------------------

// PickOptions set up a toolpick run.
type PickOptions struct {
	Model     agent.Model
	Effort    string // as kyro --effort takes it; "default" or "" sends none
	Codemode  bool   // the model has the codemode tool
	GuidesOff bool   // no guidance notes
	// Arms, when given, are run together, each case's runs of the arms one
	// after another in a turning order, so the server's load falls alike
	// on each and their times compare; each takes its own Effort and
	// Codemode, and RunPickArms gives one result an arm.
	Arms []PickArm

	Dir      string // bench/toolpick
	WorkDir  string // where the cases' folders are made
	Repeat   int    // runs of each case (default 1)
	Parallel int    // cases at once (default 1)
	Keep     bool   // keep the cases' folders
	Label    string // a name for the arm, kept in the result

	Progress      io.Writer
	Redact        []string
	ReservedPorts config.Ports
}

// PickArm is one setting of a run of several arms.
type PickArm struct {
	Label    string
	Effort   string
	Codemode bool
}

// PickRun is one toolpick run.
type PickRun struct {
	Kind    string `json:"kind"` // "toolpick"
	Label   string `json:"label,omitempty"`
	Version string `json:"version"`
	Model   string `json:"model"`
	Effort  string `json:"effort,omitempty"`
	// EffortSent is the level each request sent, "" for none (the model's
	// own default): never the user's saved level, unless asked for.
	EffortSent string   `json:"effort_sent"`
	Levels     []string `json:"levels,omitempty"` // the reasoning levels the model's server lists
	// Controls are the switches the model's server lists for it (the
	// console's ultracode, filters), each with its default; a toolpick run
	// sends none of them, so each stays at that default.
	Controls map[string]bool `json:"controls,omitempty"`
	Codemode bool            `json:"codemode,omitempty"`
	// Arms are the labels of the arms this one ran beside, case by case
	// (RunPickArms), itself included: their times compare.
	Arms []string `json:"arms,omitempty"`
	// Rescored says when and by which Kyro the outcomes were worked out
	// again from the saved calls (kyro bench toolpick rescore).
	Rescored string       `json:"rescored,omitempty"`
	Guidance string       `json:"guidance,omitempty"`
	Skills   string       `json:"skills"`
	Started  time.Time    `json:"started"`
	WallMS   int64        `json:"wall_ms"`
	Parallel int          `json:"parallel"`
	Repeat   int          `json:"repeat,omitempty"`
	Cases    []PickResult `json:"cases"`
}

// PickResult is one run of one case.
type PickResult struct {
	ID   string   `json:"id"`
	Tags []string `json:"tags,omitempty"`
	Run  int      `json:"run,omitempty"`
	Pass bool     `json:"pass"`
	// Outcome is right, or why not: look_first, wrong_tool, forbidden,
	// no_call, promise, text_call, called, cut or error (see
	// PickOutcomes).
	Outcome string `json:"outcome"`
	// RightTool: a call is a right one, though it came written as text.
	RightTool bool `json:"right_tool,omitempty"`
	// RightAt is the place of the first right call in the reply, from 1 (0:
	// none); 1 is a right first call.
	RightAt int `json:"right_at,omitempty"`
	// Unsure: the outcome was worked out again from arguments saved cut
	// short (an older result), so a call's end was not seen.
	Unsure   bool         `json:"unsure,omitempty"`
	Expected string       `json:"expected"`
	Calls    []CallRecord `json:"calls,omitempty"` // the reply's calls: each tool and its arguments
	Reply    string       `json:"reply,omitempty"` // the start of its words
	Finish   string       `json:"finish,omitempty"`
	Error    string       `json:"error,omitempty"`

	PromptTokens     int   `json:"prompt_tokens"`
	CompletionTokens int   `json:"completion_tokens"`
	CachedTokens     int   `json:"cached_tokens"`
	ReasoningChars   int   `json:"reasoning_chars,omitempty"`
	WallMS           int64 `json:"wall_ms"`
	FirstMS          int64 `json:"first_ms,omitempty"` // to the first token
}

// PickOutcomes are the outcomes, each with what it means, in the order a
// report lists them.
var PickOutcomes = [][2]string{
	{"right", "a right call in the reply, first or beside others sent with it (or no call, where none is right)"},
	{"look_first", "only calls that change nothing (a read, a search, git status, the jobs' list, the date), none of them the right one: it looks before it acts; right where the case allows it (look_ok)"},
	{"wrong_tool", "a call of another tool, or of the right tool with other arguments, and none right"},
	{"forbidden", "a call the case forbids, such as a clone after the user said no"},
	{"no_call", "no call where one was needed"},
	{"promise", "no call, and the reply's last sentence says what it will do (\"Let me check the files.\")"},
	{"text_call", "the call came written as text, not as a tool call"},
	{"called", "a call where the right reply has none"},
	{"cut", "the reply reached the output limit before any call"},
	{"error", "the request failed"},
}

// RunPick runs the cases, each Repeat times: every case once before any
// runs again. Results are in case order, a case's runs together.
func RunPick(ctx context.Context, cases []*PickCase, o PickOptions) (*PickRun, error) {
	o.Arms = nil
	runs, err := RunPickArms(ctx, cases, o)
	if err != nil {
		return nil, err
	}
	return runs[0], nil
}

// RunPickArms runs the cases for each of o.Arms (or the one setting of o),
// each Repeat times, and gives a result an arm. For each case and repeat
// the arms run one after another, starting one arm later each time, so no
// arm always runs first and the server's load falls alike on all.
func RunPickArms(ctx context.Context, cases []*PickCase, o PickOptions) ([]*PickRun, error) {
	if o.Model.Client == nil {
		return nil, errors.New("no model connected")
	}
	if o.WorkDir == "" {
		o.WorkDir = filepath.Join(os.TempDir(), "kyro-bench")
	}
	arms := o.Arms
	if len(arms) == 0 {
		arms = []PickArm{{Label: o.Label, Effort: o.Effort, Codemode: o.Codemode}}
	}
	repeat, par := max(o.Repeat, 1), max(o.Parallel, 1)
	started := time.Now()
	var labels []string
	if len(arms) > 1 {
		for _, a := range arms {
			labels = append(labels, a.Label)
		}
	}
	controls := listedToggles(o.Model)
	runs := make([]*PickRun, len(arms))
	for j, a := range arms {
		run := &PickRun{
			Kind: "toolpick", Label: a.Label, Version: version.Version, Model: o.Model.Info.ID,
			Effort: agent.ShownEffort(a.Effort, o.Model.Info), EffortSent: sentEffort(a.Effort), Levels: o.Model.Info.EffortLevels,
			Controls: controls, Codemode: a.Codemode, Arms: labels, Skills: SkillsBuiltIn,
			Started: started, Parallel: par, Cases: make([]PickResult, len(cases)*repeat),
		}
		if o.GuidesOff {
			run.Guidance = "off"
		}
		if repeat > 1 {
			run.Repeat = repeat
		}
		runs[j] = run
	}
	root := filepath.Join(o.WorkDir, "toolpick-"+started.Format(StampFormat))
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	defer tools.StopAllJobs()
	sem := make(chan struct{}, par)
	var wg sync.WaitGroup
	var pmu sync.Mutex
	for n := 1; n <= repeat; n++ {
		for k, c := range cases {
			i := k*repeat + n - 1
			for step := range arms {
				j := (step + k + n - 1) % len(arms)
				select {
				case sem <- struct{}{}:
				case <-ctx.Done():
					runs[j].Cases[i] = PickResult{ID: c.ID, Tags: c.Tags, Expected: c.Expected(), Outcome: "error", Error: "not run: the bench was stopped"}
					continue
				}
				wg.Add(1)
				go func(i, j, n int, c *PickCase) {
					defer wg.Done()
					defer func() { <-sem }()
					ao := o
					ao.Effort, ao.Codemode = arms[j].Effort, arms[j].Codemode
					dir := filepath.Join(root, c.ID)
					if len(arms) > 1 {
						dir += fmt.Sprintf(".a%d", j+1)
					}
					if repeat > 1 {
						dir += fmt.Sprintf(".%d", n)
					}
					r := RunPickCase(ctx, c, ao, dir)
					if repeat > 1 {
						r.Run = n
					}
					runs[j].Cases[i] = r
					if o.Progress != nil {
						line := pickLine(r, repeat)
						if len(arms) > 1 {
							line += "  [" + arms[j].Label + "]"
						}
						pmu.Lock()
						fmt.Fprintln(o.Progress, line)
						pmu.Unlock()
					}
				}(i, j, n, c)
			}
		}
	}
	wg.Wait()
	wall := time.Since(started).Milliseconds()
	for _, run := range runs {
		run.WallMS = wall
	}
	if !o.Keep {
		os.RemoveAll(root)
	}
	return runs, nil
}

// listedToggles are the switches m's server lists for it, each with its
// default (nil for none).
func listedToggles(m agent.Model) map[string]bool {
	out := map[string]bool{}
	add := func(cs map[string]provider.Control) {
		for name, c := range cs {
			if c.Type == provider.ControlToggle {
				out[name] = c.DefaultOn()
			}
		}
	}
	add(m.Info.Controls)
	if row, ok := m.Client.Listed(m.Info.ID); ok {
		add(row.Controls)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// sentEffort is the level a request sends for the wanted one: "" for none.
func sentEffort(want string) string {
	if want == provider.DefaultEffort {
		return ""
	}
	return want
}

func pickLine(r PickResult, repeat int) string {
	mark := "✓"
	if !r.Pass {
		mark = "✗"
	}
	got := "no call"
	if len(r.Calls) > 0 {
		got = r.Calls[0].Tool
		if r.Calls[0].What != "" {
			got += " " + firstLine(r.Calls[0].What, 50)
		}
	}
	line := fmt.Sprintf("  %s %-28s %-10s %6.1f s  %s", mark, r.ID, r.Outcome, float64(r.WallMS)/1000, got)
	if repeat > 1 {
		line += fmt.Sprintf("  (run %d of %d)", r.Run, repeat)
	}
	if r.Error != "" {
		line += "  (" + firstLine(r.Error, 60) + ")"
	}
	return line
}

// RunPickCase runs one case in dir (made fresh) and scores its reply.
func RunPickCase(ctx context.Context, c *PickCase, o PickOptions, dir string) (r PickResult) {
	r = PickResult{ID: c.ID, Tags: c.Tags, Expected: c.Expected()}
	defer func() {
		if p := recover(); p != nil {
			r.Pass, r.Outcome, r.Error = false, "error", fmt.Sprintf("the run crashed: %v", p)
		}
		r.Error = hideDir(redact(r.Error, o.Redact), dir)
		r.Reply = hideDir(redact(r.Reply, o.Redact), dir)
		for i := range r.Calls {
			r.Calls[i].What = hideDir(redact(r.Calls[i].What, o.Redact), dir)
		}
		if !o.Keep {
			os.RemoveAll(dir)
		}
	}()
	os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		r.Outcome, r.Error = "error", err.Error()
		return r
	}
	start := time.Now()
	var res *provider.Result
	var err error
	if c.Kind == "raw" {
		res, err = rawReply(ctx, c, o, dir)
	} else {
		res, err = kyroReply(ctx, c, o, dir)
	}
	r.WallMS = time.Since(start).Milliseconds()
	if err != nil {
		r.Outcome, r.Error = "error", err.Error()
		if ctx.Err() != nil {
			r.Error = "stopped: the bench was interrupted"
		}
		return r
	}
	scorePick(c, res, &r)
	return r
}

// kyroReply is the reply Kyro Code's request draws at the case's point:
// the system prompt a session in the project has (with the scratch
// folder's note and this computer's shell and Python), Kyro's built-in
// skills, and every tool a session there has. Only the user's own notes
// and the folders above the project are left out, so a run is the same
// on every computer with the same shell.
func kyroReply(ctx context.Context, c *PickCase, o PickOptions, dir string) (*provider.Result, error) {
	work, err := pickProject(ctx, c, o.Dir, dir)
	if err != nil {
		return nil, err
	}
	tmp := filepath.Join(dir, "tmp")
	msgs, err := pickMessages(c.History, work, tmp)
	if err != nil {
		return nil, err
	}
	log, err := session.New(filepath.Join(dir, "session"))
	if err != nil {
		return nil, err
	}
	defer log.Close()
	shell := tools.DefaultShell()
	notesName, notes, _ := agent.ProjectNotes(work, "")
	rules := config.ProjectRules(work)
	ex := builtInSkills(true, work, dir, shell)
	defer ex.Close()
	mode := permission.Auto
	if c.Mode != "" {
		mode, _ = permission.ParseMode(c.Mode)
	}
	cfg := agent.Config{
		Root: work, Main: o.Model, Effort: o.Effort, Mode: mode,
		Rules:    permission.Rules{Allow: rules.Allow, Ask: rules.Ask, Deny: rules.Deny},
		Web:      offlineWeb{},
		Log:      log,
		Commands: commands.Load("", filepath.Join(work, ".kyro", "commands")),
		Headless: true,
		System:   sessionSystem(work, shell, notesName, notes, tmp) + ex.Skills.Prompt(),
		Ext:      ex,
		Checks:   agent.ChecksFromNotes(notes),
		MemDir:   filepath.Join(dir, "memory"),
		TmpDir:   tmp,
		Shell:    shell, MaxSteps: 5, ReservedPorts: o.ReservedPorts,
		GuidesOff: o.GuidesOff, Codemode: o.Codemode,
		Conv: "toolpick-" + filepath.Base(dir), Unattended: true,
	}
	col := &collector{r: &TaskResult{}}
	a := agent.New(cfg, col)
	defer a.StopJobs()
	if len(msgs) > 0 {
		a.SeedMessages(msgs)
	}
	return a.FirstReply(ctx, c.Prompt)
}

// pickProject makes dir/project for the case: its files in a git
// repository with one commit, then the files it changed since.
func pickProject(ctx context.Context, c *PickCase, pickDir, dir string) (string, error) {
	var work string
	if name, ok := strings.CutPrefix(c.Project, "task:"); ok {
		t, err := LoadTask(filepath.Join(pickDir, "..", "tasks", name))
		if err != nil {
			return "", err
		}
		if work, _, err = Prepare(ctx, t, dir, 0); err != nil {
			return "", err
		}
	} else {
		work = filepath.Join(dir, "project")
		if err := os.MkdirAll(work, 0o755); err != nil {
			return "", err
		}
		if c.Project != "" {
			if err := copyTree(filepath.Join(pickDir, "projects", c.Project), work); err != nil {
				return "", fmt.Errorf("cannot copy the project: %w", err)
			}
		}
		if _, err := gitInit(work); err != nil {
			return "", fmt.Errorf("cannot prepare git in the case folder: %w", err)
		}
	}
	for p, content := range c.Changed {
		fp := filepath.Join(work, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(fp), 0o755); err != nil {
			return "", err
		}
		if err := os.WriteFile(fp, []byte(content), 0o644); err != nil {
			return "", err
		}
	}
	return work, nil
}

// rawReply is the reply to a raw case: its set's system prompt and tools
// as they are, the conversation and the prompt, in one request.
func rawReply(ctx context.Context, c *PickCase, o PickOptions, dir string) (*provider.Result, error) {
	set, err := loadRaw(o.Dir, c.Raw)
	if err != nil {
		return nil, err
	}
	msgs, err := pickMessages(c.History, "", "")
	if err != nil {
		return nil, err
	}
	all := []provider.Message{}
	if set.System != "" {
		all = append(all, provider.Message{Role: "system", Content: set.System})
	}
	all = append(all, msgs...)
	if c.Prompt != "" {
		all = append(all, provider.Message{Role: "user", Content: c.Prompt})
	}
	effort := sentEffort(o.Effort)
	conv := "toolpick-" + filepath.Base(dir)
	return o.Model.Client.Complete(ctx, provider.Request{
		Model: o.Model.Info.ID, Messages: all, Tools: set.Tools, Effort: effort,
		Conv: conv, ConvLabel: "toolpick", Session: conv,
	})
}

// scorePick scores a reply against its case.
func scorePick(c *PickCase, res *provider.Result, r *PickResult) {
	r.Finish = res.FinishReason
	r.PromptTokens, r.CompletionTokens, r.CachedTokens = res.Usage.PromptTokens, res.Usage.CompletionTokens, res.Usage.CachedTokens
	r.ReasoningChars = len([]rune(res.Reasoning))
	r.FirstMS = res.TTFT.Milliseconds()
	if s := []rune(strings.TrimSpace(res.Content)); len(s) > 400 {
		r.Reply = string(s[:400]) + "…"
	} else {
		r.Reply = string(s)
	}
	var calls []pickCall
	for _, tc := range res.ToolCalls {
		args := map[string]any{}
		what := ""
		if strings.TrimSpace(tc.Function.Arguments) != "" {
			if err := json.Unmarshal([]byte(tc.Function.Arguments), &args); err != nil {
				what = "(arguments not valid JSON) "
			}
		}
		full := compactJSON(tc.Function.Arguments)
		calls = append(calls, pickCall{tc.Function.Name, args})
		r.Calls = append(r.Calls, CallRecord{Tool: tc.Function.Name, What: what + cutText(full, 200), Args: full})
	}
	setOutcome(c, calls, agent.WroteCallAsText(res), res.FinishReason, agent.AnnouncesWork(res.Content), r)
}

// pickCall is a call of a reply: its tool and its arguments.
type pickCall struct {
	tool string
	args map[string]any
}

// setOutcome sets r's outcome for a reply's calls: text is whether a call
// came written as text, finish is the reply's finish reason and promise
// whether its last sentence says what it will do.
func setOutcome(c *PickCase, calls []pickCall, text bool, finish string, promise bool, r *PickResult) {
	forbidden := false
	r.RightAt = 0
	looks := len(calls) > 0
	for i, cl := range calls {
		for _, p := range c.Forbid {
			if p.Match(cl.tool, cl.args) {
				forbidden = true
			}
		}
		for _, p := range c.Expect {
			if r.RightAt == 0 && p.Match(cl.tool, cl.args) {
				r.RightAt = i + 1
			}
		}
		if !readOnlyCall(cl.tool, cl.args) {
			looks = false
		}
	}
	r.RightTool = r.RightAt > 0
	switch {
	case forbidden:
		r.Outcome = "forbidden"
	case len(calls) > 0 && text:
		r.Outcome = "text_call"
	case len(calls) > 0 && len(c.Expect) == 0:
		r.Outcome = "called"
	case len(calls) > 0 && r.RightTool:
		r.Outcome = "right"
	case looks:
		r.Outcome = "look_first"
	case len(calls) > 0:
		r.Outcome = "wrong_tool"
	case text:
		r.Outcome = "text_call"
	case c.NoCall:
		r.Outcome = "right"
	case finish == "length":
		r.Outcome = "cut"
	case promise:
		r.Outcome = "promise"
	default:
		r.Outcome = "no_call"
	}
	r.Pass = r.Outcome == "right" || r.Outcome == "look_first" && c.LookOK
}

// lookTools change nothing whatever their arguments: they read, list,
// search or tell the date. jobs and memory change nothing only with the
// actions of lookActions. The console chat's web_search, calculator and
// memory_search are among them.
var lookTools = map[string]bool{
	"read_file": true, "glob": true, "grep_search": true, "repo_map": true, "lsp": true, "session_search": true,
	"mcp_search": true, "web_search": true, "web_fetch": true, "datetime": true, "calculator": true, "memory_search": true,
}

var lookActions = map[string]map[string]bool{
	"jobs":   {"list": true, "output": true, "wait": true},
	"memory": {"search": true},
}

// readOnlyCall reports a call that changes nothing: a look tool, a jobs
// or memory action that only reads, or a shell command in the foreground
// made only of commands that read (ls, cat, git status, git branch
// --show-current ...) and writing no file.
func readOnlyCall(tool string, args map[string]any) bool {
	if lookTools[tool] {
		return true
	}
	if acts, ok := lookActions[tool]; ok {
		return acts[strings.ToLower(strings.TrimSpace(argText(args["action"])))]
	}
	if tool != "run_shell_command" {
		return false
	}
	if b, _ := args["is_background"].(bool); b {
		return false
	}
	return readOnlyCommand(argText(args["command"]))
}

var (
	// shellParts cut a command line into its commands.
	shellParts = regexp.MustCompile(`&&|\|\||[;|\n]`)
	// redirects are a command's redirections: > or >> with what follows.
	redirects = regexp.MustCompile(`\d*>>?\s*(&\d|[^\s;&|]+)?`)
	// readCmds are commands that only read, by their first word.
	readCmds = map[string]bool{
		"ls": true, "dir": true, "cat": true, "head": true, "tail": true, "pwd": true, "echo": true, "printf": true, "type": true,
		"which": true, "where": true, "wc": true, "grep": true, "rg": true, "tree": true, "stat": true, "file": true, "du": true,
		"df": true, "cd": true, "true": true, "test": true, "sort": true, "uniq": true, "less": true, "more": true,
		"get-childitem": true, "gci": true, "get-content": true, "gc": true, "select-string": true, "test-path": true,
		"get-location": true, "get-item": true, "resolve-path": true, "uname": true, "whoami": true, "date": true,
		"select-object": true, "where-object": true, "sort-object": true, "measure-object": true, "format-table": true, "out-string": true,
	}
	// readGit are git's commands that only read, but for the forms of
	// gitWrites.
	readGit = map[string]bool{
		"status": true, "diff": true, "log": true, "show": true, "branch": true, "tag": true, "remote": true, "rev-parse": true,
		"describe": true, "blame": true, "ls-files": true, "ls-tree": true, "shortlog": true, "reflog": true, "stash": true,
		"config": true, "grep": true, "cat-file": true, "rev-list": true, "merge-base": true,
	}
	// gitWrites are the forms of branch, tag, remote, stash and config that
	// change something: a name given, or a flag that deletes, moves or
	// sets.
	gitWrites = regexp.MustCompile(`(?i)^(branch\s+(-[dmcfu]\b|--(delete|move|copy|force|set-upstream-to|unset-upstream|edit-description)\b|[a-z0-9_./][^\s]*(\s|$))` +
		`|tag\s+(-[afsd]\b|--(annotate|sign|delete|force)\b|[a-z0-9_./][^\s]*(\s|$))` +
		`|remote\s+(add|remove|rm|rename|set-url|set-head|prune)\b` +
		`|stash(\s+(push|save|pop|apply|drop|clear|-[pmu]\b)|\s*$)` +
		`|config\s+(--(global|local|system)\s+)?(--(add|unset|replace-all)\b|[a-z][a-z0-9.-]*\s+\S))`)
	// readTool are the commands of other programs that only read.
	readTool = regexp.MustCompile(`(?i)^(go\s+(version|env|list|doc|vet)\b|node\s+(-v|--version)\b|npm\s+(ls|list|view|outdated|-v|--version)\b` +
		`|python3?\s+(-V|--version)\b|py\s+(-V|--version)\b|gh\s+(pr|issue|run|repo)\s+(view|list|status|diff|checks)\b)`)
)

// readOnlyCommand reports a command line made only of commands that read,
// whose output goes to no file (only to the other stream or the null
// device).
func readOnlyCommand(line string) bool {
	line = strings.TrimSpace(line)
	if line == "" || strings.Contains(line, "$(") || strings.Contains(line, "`") {
		return false
	}
	for _, rd := range redirects.FindAllStringSubmatch(line, -1) {
		switch to := strings.ToLower(rd[1]); {
		case strings.HasPrefix(to, "&"), to == "/dev/null", to == "nul", to == "$null":
		default:
			return false
		}
	}
	line = redirects.ReplaceAllString(line, " ")
	for _, part := range shellParts.Split(line, -1) {
		fields := strings.Fields(part)
		if len(fields) == 0 {
			continue
		}
		first := strings.ToLower(fields[0])
		switch {
		case first == "git":
			rest := fields[1:]
			for len(rest) > 0 && (rest[0] == "--no-pager" || rest[0] == "-C" && len(rest) > 1) {
				if rest[0] == "-C" {
					rest = rest[1:]
				}
				rest = rest[1:]
			}
			if len(rest) == 0 || !readGit[strings.ToLower(rest[0])] || gitWrites.MatchString(strings.Join(rest, " ")) {
				return false
			}
		case first == "find":
			if strings.Contains(part, "-delete") || strings.Contains(part, "-exec") || strings.Contains(part, "-fprint") {
				return false
			}
		case readCmds[first]:
		case readTool.MatchString(strings.Join(fields, " ")):
		default:
			return false
		}
	}
	return true
}

// sessionSystem is the system prompt of a session in work, as Kyro Code
// makes it, with tmp as its scratch folder: the project's instructions,
// the scratch folder's note and this computer's (the shell, Python), but
// none of the user's own notes.
func sessionSystem(work, shell, notesName, notes, tmp string) string {
	return benchSystem(work, shell, notesName, notes, scratchNote(tmp))
}

// scratchNote names a run's scratch folder as a session's system prompt
// names its own.
func scratchNote(tmp string) string {
	return "$KYRO_TMP, the scratch folder, is " + filepath.ToSlash(tools.ScratchPath(tmp)) + " here; write_file, edit and read_file take $KYRO_TMP/name as a path.\n"
}

func compactJSON(s string) string {
	var v any
	if json.Unmarshal([]byte(s), &v) != nil {
		return strings.Join(strings.Fields(s), " ")
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func cutText(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// ---- saving ------------------------------------------------------------------------

// SavePick writes the run to dir/<stamp>.json and returns the path.
func SavePick(dir string, r *PickRun) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	b, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return "", err
	}
	stamp := r.Started.Format(StampFormat)
	if len(r.Arms) > 1 && r.Label != "" {
		stamp += "-" + fileLabel(r.Label)
	}
	if r.Rescored != "" {
		stamp += "-rescored"
	}
	p := filepath.Join(dir, stamp+".json")
	for i := 2; ; i++ {
		if _, err := os.Stat(p); err != nil {
			break
		}
		p = filepath.Join(dir, fmt.Sprintf("%s-%d.json", stamp, i))
	}
	return p, os.WriteFile(p, append(b, '\n'), 0o644)
}

// LoadPick reads a toolpick result file.
func LoadPick(path string) (*PickRun, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	r := &PickRun{}
	if err := json.Unmarshal(b, r); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	if r.Kind != "toolpick" {
		return nil, fmt.Errorf("%s is not a toolpick result", filepath.Base(path))
	}
	return r, nil
}

// fileLabel is an arm's label as part of a file name.
func fileLabel(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	return b.String()
}

// ---- scoring again -------------------------------------------------------------------

// RescorePick works out every saved reply's outcome again with the cases
// as they are now (their patterns, no_call and look_ok), from the calls the
// result kept: after a case's labels are fixed, old runs need no new model
// call. A call saved before the whole arguments were kept (only the first
// 200 characters) is read from that start, and its run is marked Unsure.
// Runs of a case no longer there, and runs that failed, are left as they
// were. It returns how many outcomes changed and the ids it did not find.
func RescorePick(cases []*PickCase, run *PickRun) (changed int, missing []string) {
	byID := map[string]*PickCase{}
	for _, c := range cases {
		byID[c.ID] = c
	}
	gone := map[string]bool{}
	for i := range run.Cases {
		r := &run.Cases[i]
		c, ok := byID[r.ID]
		if !ok {
			if !gone[r.ID] {
				gone[r.ID] = true
				missing = append(missing, r.ID)
			}
			continue
		}
		if r.Outcome == "error" {
			continue
		}
		var calls []pickCall
		unsure := false
		for _, cl := range r.Calls {
			args, cut := savedArgs(cl)
			unsure = unsure || cut
			calls = append(calls, pickCall{cl.Tool, args})
		}
		was, wasPass := r.Outcome, r.Pass
		text := was == "text_call"
		reply := strings.TrimSuffix(r.Reply, "…")
		promise := was == "promise"
		if reply == r.Reply {
			promise = agent.AnnouncesWork(reply)
		}
		r.Expected = c.Expected()
		setOutcome(c, calls, text, r.Finish, promise, r)
		r.Unsure = unsure
		if r.Outcome != was || r.Pass != wasPass {
			changed++
		}
	}
	return changed, missing
}

// savedArgs are a saved call's arguments: whole when the result kept them
// (Args), else read from the start Kyro showed (What), which an older
// result cut at 200 characters: then only the string, number and true or
// false values that came whole before the cut are there, and cut is true.
func savedArgs(cl CallRecord) (args map[string]any, cut bool) {
	args = map[string]any{}
	src := cl.Args
	if src == "" {
		src = strings.TrimPrefix(cl.What, "(arguments not valid JSON) ")
	}
	if json.Unmarshal([]byte(src), &args) == nil {
		return args, false
	}
	args = map[string]any{}
	body := strings.TrimSuffix(src, "…")
	for _, m := range savedString.FindAllStringSubmatch(body, -1) {
		var v string
		if json.Unmarshal([]byte(`"`+m[2]+`"`), &v) == nil {
			args[m[1]] = v
		}
	}
	// A string cut before its closing quote: its start, which is what a
	// pattern that looks for a command's start needs.
	if m := savedOpen.FindStringSubmatch(body); m != nil {
		if _, done := args[m[1]]; !done {
			var v string
			if json.Unmarshal([]byte(`"`+partEscape.ReplaceAllString(m[2], "")+`"`), &v) == nil {
				args[m[1]] = v
			}
		}
	}
	for _, m := range savedScalar.FindAllStringSubmatch(body, -1) {
		switch m[2] {
		case "true":
			args[m[1]] = true
		case "false":
			args[m[1]] = false
		default:
			var f float64
			if json.Unmarshal([]byte(m[2]), &f) == nil {
				args[m[1]] = f
			}
		}
	}
	return args, true
}

var (
	savedString = regexp.MustCompile(`"([A-Za-z_][A-Za-z0-9_]*)":"((?:[^"\\]|\\.)*)"`)
	savedOpen   = regexp.MustCompile(`"([A-Za-z_][A-Za-z0-9_]*)":"((?:[^"\\]|\\.)*)$`)
	partEscape  = regexp.MustCompile(`\\(u[0-9a-fA-F]{0,3})?$`) // an escape the cut left half written
	savedScalar = regexp.MustCompile(`"([A-Za-z_][A-Za-z0-9_]*)":(true|false|-?[0-9]+(?:\.[0-9]+)?)[,}]`)
)
