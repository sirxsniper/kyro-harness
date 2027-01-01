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

	// Expect are the right first calls: the reply's first call must match
	// one. NoCall: a reply with no call is right (the only right reply
	// when Expect is empty). A call matching one of Forbid, anywhere in
	// the reply, fails the case whatever comes first.
	Expect []CallPattern `json:"expect,omitempty"`
	NoCall bool          `json:"no_call,omitempty"`
	Forbid []CallPattern `json:"forbid,omitempty"`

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
	Effort    string // as kyro --effort takes it; "default" sends none
	Codemode  bool   // the model has the codemode tool
	GuidesOff bool   // no guidance notes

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

// PickRun is one toolpick run.
type PickRun struct {
	Kind     string       `json:"kind"` // "toolpick"
	Label    string       `json:"label,omitempty"`
	Version  string       `json:"version"`
	Model    string       `json:"model"`
	Effort   string       `json:"effort,omitempty"`
	Levels   []string     `json:"levels,omitempty"` // the reasoning levels the model's server lists
	Codemode bool         `json:"codemode,omitempty"`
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
	// Outcome is right, or why not: wrong_tool, forbidden, no_call,
	// promise, text_call, called, cut or error (see PickOutcomes).
	Outcome string `json:"outcome"`
	// RightTool: the first call is a right one, though it came written as
	// text.
	RightTool bool         `json:"right_tool,omitempty"`
	Expected  string       `json:"expected"`
	Calls     []CallRecord `json:"calls,omitempty"` // the reply's calls: each tool and its arguments
	Reply     string       `json:"reply,omitempty"` // the start of its words
	Finish    string       `json:"finish,omitempty"`
	Error     string       `json:"error,omitempty"`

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
	{"right", "the first call is a right one (or no call, where none is right)"},
	{"wrong_tool", "the first call is another tool, or the right tool with other arguments"},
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
	if o.Model.Client == nil {
		return nil, errors.New("no model connected")
	}
	if o.WorkDir == "" {
		o.WorkDir = filepath.Join(os.TempDir(), "kyro-bench")
	}
	repeat, par := max(o.Repeat, 1), max(o.Parallel, 1)
	run := &PickRun{
		Kind: "toolpick", Label: o.Label, Version: version.Version, Model: o.Model.Info.ID,
		Effort: agent.ShownEffort(o.Effort, o.Model.Info), Levels: o.Model.Info.EffortLevels, Codemode: o.Codemode, Skills: SkillsBuiltIn,
		Started: time.Now(), Parallel: par,
	}
	if o.GuidesOff {
		run.Guidance = "off"
	}
	if repeat > 1 {
		run.Repeat = repeat
	}
	root := filepath.Join(o.WorkDir, "toolpick-"+run.Started.Format(StampFormat))
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	defer tools.StopAllJobs()
	out := make([]PickResult, len(cases)*repeat)
	sem := make(chan struct{}, par)
	var wg sync.WaitGroup
	var pmu sync.Mutex
	for n := 1; n <= repeat; n++ {
		for k, c := range cases {
			i := k*repeat + n - 1
			select {
			case sem <- struct{}{}:
			case <-ctx.Done():
				out[i] = PickResult{ID: c.ID, Tags: c.Tags, Expected: c.Expected(), Outcome: "error", Error: "not run: the bench was stopped"}
				continue
			}
			wg.Add(1)
			go func(i, n int, c *PickCase) {
				defer wg.Done()
				defer func() { <-sem }()
				dir := filepath.Join(root, c.ID)
				if repeat > 1 {
					dir += fmt.Sprintf(".%d", n)
				}
				r := RunPickCase(ctx, c, o, dir)
				if repeat > 1 {
					r.Run = n
				}
				out[i] = r
				if o.Progress != nil {
					pmu.Lock()
					fmt.Fprintln(o.Progress, pickLine(r, repeat))
					pmu.Unlock()
				}
			}(i, n, c)
		}
	}
	wg.Wait()
	run.Cases = out
	run.WallMS = time.Since(run.Started).Milliseconds()
	if !o.Keep {
		os.RemoveAll(root)
	}
	return run, nil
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
// the system prompt of a bench task for the project, with Kyro's built-in
// skills, and every tool a session there has.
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
		System:   taskSystem(work, shell, notesName, notes) + ex.Skills.Prompt(),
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
	effort := o.Effort
	if effort == provider.DefaultEffort {
		effort = ""
	}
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
	type call struct {
		tool string
		args map[string]any
	}
	var calls []call
	for _, tc := range res.ToolCalls {
		args := map[string]any{}
		what := ""
		if strings.TrimSpace(tc.Function.Arguments) != "" {
			if err := json.Unmarshal([]byte(tc.Function.Arguments), &args); err != nil {
				what = "(arguments not valid JSON) "
			}
		}
		calls = append(calls, call{tc.Function.Name, args})
		r.Calls = append(r.Calls, CallRecord{Tool: tc.Function.Name, What: what + cutText(compactJSON(tc.Function.Arguments), 200)})
	}
	text := agent.WroteCallAsText(res)
	forbidden := false
	for _, cl := range calls {
		for _, p := range c.Forbid {
			if p.Match(cl.tool, cl.args) {
				forbidden = true
			}
		}
	}
	if len(calls) > 0 {
		for _, p := range c.Expect {
			if p.Match(calls[0].tool, calls[0].args) {
				r.RightTool = true
			}
		}
	}
	switch {
	case forbidden:
		r.Outcome = "forbidden"
	case len(calls) > 0 && text:
		r.Outcome = "text_call"
	case len(calls) > 0 && len(c.Expect) == 0:
		r.Outcome = "called"
	case len(calls) > 0 && r.RightTool:
		r.Outcome = "right"
	case len(calls) > 0:
		r.Outcome = "wrong_tool"
	case text:
		r.Outcome = "text_call"
	case c.NoCall:
		r.Outcome = "right"
	case res.FinishReason == "length":
		r.Outcome = "cut"
	case agent.AnnouncesWork(res.Content):
		r.Outcome = "promise"
	default:
		r.Outcome = "no_call"
	}
	r.Pass = r.Outcome == "right"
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
