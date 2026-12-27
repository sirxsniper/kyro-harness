package bench

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/commands"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/snapshot"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// PromptOptions set up a run of one test from /bench.
type PromptOptions struct {
	Model        agent.Model
	Subagent     *agent.Model // nil uses Model
	Vision       *agent.Model // puts pictures into words for a model that cannot see (nil: none)
	Effort       string       // the wanted level, as the session has it
	ContextLimit int          // the most of the window to use, as the session has it (0: all of it)
	Subagents    int          // the most subagents at once (0 = off, negative: automatic)
	Web          tools.Web    // nil: no web
	Shell        string       // "" for the usual one

	// Rules are the user's own permission rules, which hold in a run as
	// they do in a session, after the folder's; ReservedPorts are the ports
	// its commands keep off, as in a session.
	Rules         permission.Rules
	ReservedPorts config.Ports

	Project  string // the project a test that starts from it copies
	Home     string // the bench folder: runs/, logs/ and history.jsonl
	TmpDir   string // Kyro's temporary folder for benches: each run has a folder of its own in it
	KyroHome string // Kyro's own folder: its files are asked about, as in a session

	CheckTimeout time.Duration // each check after the run (default 3 minutes)
	Redact       []string      // text never written to results (server address, key)

	// Picture pictures a page for the judge (nil: tools.Picture, in the
	// browser).
	Picture func(ctx context.Context, env *tools.Env, target string, w, h int, wait time.Duration) (tools.Shot, error)
}

// Outcomes of a run.
const (
	Finished = "finished"
	Stopped  = "stopped"
	Failed   = "failed"
)

// Why a run the user stopped ended.
const (
	stoppedByYou     = "you stopped it"
	stoppedInChecks  = "you stopped it while the checks ran"
	stoppedInJudging = "you stopped it while it was judged"
)

// stopWait is how long a run's jobs, and the judge's, are given to end once
// stopped: a little over the 2 s after which a job that does not end is
// killed.
const stopWait = 3 * time.Second

// PromptResult is what one run of a test came to: a line of the history.
type PromptResult struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Category    string    `json:"category,omitempty"`
	Prompt      string    `json:"prompt"`
	FromProject bool      `json:"from_project,omitempty"`
	Project     string    `json:"project,omitempty"` // the project it copied, for a test that starts from one
	Model       string    `json:"model"`
	Effort      string    `json:"effort,omitempty"`
	Started     time.Time `json:"started"`

	Outcome string `json:"outcome"`          // finished, stopped or failed
	Reason  string `json:"reason,omitempty"` // why it stopped or failed

	AgentMS int64 `json:"agent_ms"` // the work itself
	CheckMS int64 `json:"check_ms"` // the checks after it

	ModelCalls       int `json:"model_calls"`
	ToolCalls        int `json:"tool_calls"`
	PromptTokens     int `json:"prompt_tokens"` // read
	CompletionTokens int `json:"completion_tokens"`
	CachedTokens     int `json:"cached_tokens"`
	Questions        int `json:"questions"`   // questions it asked, answered with the sensible default
	Refused          int `json:"refused"`     // actions refused for want of approval
	ToolErrors       int `json:"tool_errors"` // tool calls that failed, those two aside

	// Files are the files the run made, or for a copy of the project made
	// or changed, the first ones by depth and name; FileCount counts all.
	Files     []string `json:"files,omitempty"`
	FileCount int      `json:"file_count"`
	Removed   int      `json:"removed,omitempty"` // files it deleted
	Dir       string   `json:"dir"`
	Log       string   `json:"log,omitempty"` // the run's session log

	// Reply is the run's last reply, cut to replyKept characters, with the
	// text never kept taken out: the answer itself for a test that asks a
	// question.
	Reply string `json:"reply,omitempty"`
	// Stopped is what the run left running, which Kyro stopped at its end
	// ("job 3 (php -S localhost:8000, port 8000)").
	Stopped string `json:"stopped,omitempty"`

	// Checks are the folder's checks Kyro found, run once the work ended.
	// ChecksRun says they were looked for and ran to their end (none found
	// when Checks is empty); ChecksStopped that the user stopped them.
	Checks        []CheckRun `json:"checks,omitempty"`
	ChecksRun     bool       `json:"checks_run,omitempty"`
	ChecksStopped bool       `json:"checks_stopped,omitempty"`

	// Judge is what the judge made of the work, Score what Kyro made of
	// that, and Rating the user's own score (each nil until there is one).
	Judge  *Judgement `json:"judge,omitempty"`
	Score  *Score     `json:"score,omitempty"`
	Rating *Rating    `json:"rating,omitempty"`
	// Product is what the run made, for the user to try; Report is the
	// run's report.html.
	Product *Product `json:"product,omitempty"`
	Report  string   `json:"report,omitempty"`

	// Previous is the last run of the same test before this one, from the
	// history (nil when there is none); Earlier are all of them, oldest
	// first.
	Previous *PromptResult   `json:"-"`
	Earlier  []*PromptResult `json:"-"`
}

// Tokens is what was read and written.
func (r *PromptResult) Tokens() int { return r.PromptTokens + r.CompletionTokens }

// Typed reports a run of a prompt typed after /bench, whose name is the
// prompt's first line, cut short.
func (r *PromptResult) Typed() bool { return strings.HasPrefix(r.ID, typedID) }

// StoppedByYou reports a run the user stopped, not one a limit ended.
func (r *PromptResult) StoppedByYou() bool {
	return r.Outcome == Stopped && (r.Reason == stoppedByYou || r.Reason == stoppedInChecks || r.Reason == stoppedInJudging)
}

// CheckRun is one check run after the work.
type CheckRun struct {
	Command string `json:"command"`
	OK      bool   `json:"ok"`
	MS      int64  `json:"ms"`
	Tail    string `json:"tail,omitempty"` // the end of a failing one's output
}

// filesKept is how many file names a result keeps.
const filesKept = 20

// replyKept is how much of the run's last reply a result keeps.
const replyKept = 6000

// keptReply is the run's last reply as a result keeps it: trimmed, the
// text never kept taken out, and cut to replyKept characters.
func keptReply(s string, secrets []string) string {
	s = strings.TrimSpace(redact(s, secrets))
	if r := []rune(s); len(r) > replyKept {
		s = strings.TrimSpace(string(r[:replyKept])) + " [cut]"
	}
	return s
}

// RunPrompt runs a test as Kyro's own agent does a task: in a fresh folder
// under o.Home/runs (a copy of the project for a test that starts from
// it), in Auto mode with no one to answer (a question gets the sensible
// default, an action that needs approval is refused), then runs the
// folder's checks and adds the run to the history. live, when given,
// follows it as it goes.
func RunPrompt(ctx context.Context, t Test, o PromptOptions, live *Live) *PromptResult {
	if live == nil {
		live = NewLive(t)
	}
	r := &PromptResult{ID: t.ID, Name: t.Name, Category: t.Category, Prompt: t.Prompt, FromProject: t.FromProject,
		Model: o.Model.Info.ID, Effort: agent.ShownEffort(o.Effort, o.Model.Info), Started: time.Now()}
	if t.FromProject && o.Project != "" {
		r.Project = o.Project
		if abs, err := filepath.Abs(o.Project); err == nil {
			r.Project = abs
		}
	}
	// Set against the last run on the same start: a test on a copy of a
	// project, against the last on this project, not on another's code.
	r.Earlier = Earlier(o.Home, t, r.Project)
	if n := len(r.Earlier); n > 0 {
		r.Previous = r.Earlier[n-1]
	}
	defer func() {
		if p := recover(); p != nil {
			r.Outcome, r.Reason = Failed, fmt.Sprintf("the run crashed: %v", p)
		}
		r.Reason = redact(r.Reason, o.Redact)
		for i := range r.Checks {
			r.Checks[i].Tail = redact(r.Checks[i].Tail, o.Redact)
		}
		redactJudgement(r.Judge, o.Redact)
		r.Score = ComputeScore(r, r.Earlier)
		if r.Dir != "" {
			if err := WriteReport(r); err != nil {
				r.Report = ""
			}
			AppendHistory(o.Home, r)
		}
		live.finish(r)
	}()
	if o.Model.Client == nil {
		r.Outcome, r.Reason = Failed, "no model is connected"
		return r
	}
	dir, logs, err := newRunDir(o.Home, r.Started, t.Slug)
	if err != nil {
		r.Outcome, r.Reason = Failed, "the run folder could not be made: "+err.Error()
		return r
	}
	r.Dir = dir
	live.set(func(l *Live) { l.dir = dir })
	// The run's scratch is a folder of its own, named as the run, so a
	// bench in another Kyro window never meets it; it goes when the run
	// ends.
	tmp := ""
	if o.TmpDir != "" {
		tmp = filepath.Join(o.TmpDir, filepath.Base(dir))
		defer os.RemoveAll(tmp)
	}
	if t.FromProject {
		live.set(func(l *Live) { l.stage = "copying the project" })
		if err := CopyProject(ctx, o.Project, dir); err != nil {
			r.Outcome, r.Reason = Failed, "the project could not be copied: "+err.Error()
			if ctx.Err() != nil {
				r.Outcome, r.Reason = Stopped, stoppedByYou
			}
			return r
		}
	}
	before := manifest(dir)

	log, err := session.New(logs)
	if err != nil {
		r.Outcome, r.Reason = Failed, err.Error()
		return r
	}
	r.Log = log.Path
	shell := o.Shell
	if shell == "" {
		shell = tools.DefaultShell()
	}
	web := o.Web
	if web == nil {
		web = offlineWeb{}
	}
	notesName, notes, _ := agent.ProjectNotes(dir, "")
	// The folder's rules, then the user's own, as a session has them.
	rules := config.ProjectRules(dir)
	allow := append(append([]string(nil), rules.Allow...), o.Rules.Allow...)
	ask := append(append([]string(nil), rules.Ask...), o.Rules.Ask...)
	deny := append(append([]string(nil), rules.Deny...), o.Rules.Deny...)
	scratch := "$KYRO_TMP, the scratch folder, is " + filepath.ToSlash(tools.ScratchPath(tmp)) + " here; write_file, edit and read_file take $KYRO_TMP/name as a path.\n"
	cfg := agent.Config{
		Root: dir, Main: o.Model, Subagent: o.Subagent, Vision: o.Vision, Effort: o.Effort, ContextLimit: o.ContextLimit,
		Mode:     permission.Auto,
		Rules:    permission.Rules{Allow: allow, Ask: ask, Deny: deny},
		Web:      web,
		Snap:     snapshot.Open(dir, filepath.Join(logs, "snapshots")),
		Log:      log,
		Commands: commands.Load("", filepath.Join(dir, ".kyro", "commands")),
		Headless: true,
		System:   agent.SystemPrompt(dir, shell, notesName, notes, "", nil, scratch+tools.PlatformNote(shell)),
		Checks:   agent.ChecksFromNotes(notes),
		MemDir:   filepath.Join(logs, "memory"),
		TmpDir:   tmp, KyroHome: o.KyroHome, ReservedPorts: o.ReservedPorts,
		Shell: shell, MaxSubagents: o.Subagents,
		// The session's own conversation goes first on a server that
		// serves one at a time: no one waits to read the bench's.
		Conv: "bench", Unattended: true,
	}
	ui := &promptUI{r: r, live: live}
	a := agent.New(cfg, ui)
	live.set(func(l *Live) { l.agent, l.stage = a, "" })

	start := time.Now()
	runErr := runPrompt(ctx, a, cfg.Commands, t.Prompt)
	// A server the run left running has let go of its port before the
	// judge starts its own copy; a job that will not end on a stop is
	// killed 2 s after it.
	r.Stopped = tools.StoppedLine(a.StopJobs())
	a.StopAllBackgroundWait(stopWait)
	r.AgentMS = time.Since(start).Milliseconds()
	log.Close()
	ui.mu.Lock()
	ui.done = true // what a stopping agent still sends is not counted
	ui.mu.Unlock()

	var used TaskResult
	readLog(log.Path, &used)
	r.ModelCalls, r.PromptTokens, r.CompletionTokens, r.CachedTokens = used.ModelCalls, used.PromptTokens, used.CompletionTokens, used.CachedTokens
	ui.mu.Lock()
	stepLimit, limit := ui.stepLimit, ui.limit
	last := ui.last
	if s := a.Answer(); s != "" {
		last = s // the report, when a note of Kyro's drew a shorter reply after it
	}
	if t := strings.TrimSpace(ui.text.String()); t != "" {
		last = t // a reply cut short by a stop or a limit
	}
	ui.mu.Unlock()
	r.Reply = keptReply(last, o.Redact)
	switch {
	case ctx.Err() != nil:
		r.Outcome, r.Reason = Stopped, stoppedByYou
	case runErr != nil:
		r.Outcome, r.Reason = Failed, shortLine(runErr.Error(), 300)
	case limit != "":
		r.Outcome, r.Reason = Failed, limit
	case stepLimit != "":
		r.Outcome, r.Reason = Stopped, stepLimit
	default:
		r.Outcome = Finished
	}

	made, changed, removed := compare(before, manifest(dir))
	files := made
	if t.FromProject {
		files = append(append([]string(nil), made...), changed...)
		sortByDepth(files)
	}
	r.FileCount, r.Removed = len(files), removed
	r.Files = files[:min(len(files), filesKept)]

	if ctx.Err() == nil {
		live.set(func(l *Live) { l.stage = "running the checks" })
		cstart := time.Now()
		r.Checks = runChecks(ctx, dir, shell, tmp, o.CheckTimeout)
		r.CheckMS = time.Since(cstart).Milliseconds()
		r.ChecksRun = true
		if ctx.Err() != nil {
			// Stopped while the checks ran: what they came to is not known,
			// and a run that had finished its work did not end by itself.
			r.Checks, r.ChecksRun, r.ChecksStopped = nil, false, true
			if r.Outcome == Finished {
				r.Outcome, r.Reason = Stopped, stoppedInChecks
			}
		}
	}
	if ctx.Err() == nil && judgeable(r) {
		judgeRun(ctx, t, r, judgeSetup{o: o, dir: dir, logs: logs, tmp: tmp, shell: shell, web: web,
			rules: permission.Rules{Allow: allow, Ask: ask, Deny: deny}, made: r.Files}, live)
		if ctx.Err() != nil && r.Outcome == Finished {
			r.Outcome, r.Reason = Stopped, stoppedInJudging
		}
		live.set(func(l *Live) { l.stage = "" })
	}
	return r
}

// redactJudgement takes out of what the judge wrote the text never kept.
func redactJudgement(j *Judgement, words []string) {
	if j == nil {
		return
	}
	j.Error, j.Run = redact(j.Error, words), redact(j.Run, words)
	for i := range j.Checklist {
		j.Checklist[i].Text = redact(j.Checklist[i].Text, words)
		j.Checklist[i].Evidence = redact(j.Checklist[i].Evidence, words)
	}
	for i := range j.Works.Problems {
		j.Works.Problems[i] = redact(j.Works.Problems[i], words)
	}
	for i := range j.Shots {
		for k := range j.Shots[i].Console {
			j.Shots[i].Console[k] = redact(j.Shots[i].Console[k], words)
		}
	}
}

// runChecks runs the folder's checks, as its KYRO.md lists them or as
// found from its files, each at most timeout.
func runChecks(ctx context.Context, dir, shell, tmpDir string, timeout time.Duration) []CheckRun {
	if timeout == 0 {
		timeout = 3 * time.Minute
	}
	_, notes, _ := agent.ProjectNotes(dir, "")
	list := agent.ChecksFromNotes(notes)
	if len(list) == 0 {
		list = tools.DetectChecks(dir)
	}
	var out []CheckRun
	for _, c := range list {
		if ctx.Err() != nil {
			break
		}
		start := time.Now()
		text, err := tools.RunLine(ctx, shell, dir, tools.ScratchPath(tmpDir), c, timeout)
		cr := CheckRun{Command: c, OK: err == nil, MS: time.Since(start).Milliseconds()}
		if err != nil {
			// What the check said, its last lines; a check that said
			// nothing, or ran out of time, says why it stopped.
			msg := strings.TrimSpace(text)
			if msg == "" || strings.HasSuffix(err.Error(), "timeout") {
				msg = strings.TrimSpace(msg + "\n" + err.Error())
			}
			cr.Tail = tail(msg, 400)
		}
		out = append(out, cr)
	}
	return out
}

// newRunDir makes the run's folder, home/runs/<date>-<time>-<slug>, and
// names its logs folder beside the runs.
func newRunDir(home string, at time.Time, slug string) (dir, logs string, err error) {
	if home == "" {
		return "", "", errors.New("no bench folder")
	}
	if slug == "" {
		slug = "test"
	}
	runs := filepath.Join(home, "runs")
	if err := os.MkdirAll(runs, 0o755); err != nil {
		return "", "", err
	}
	name := at.Format("2006-01-02-150405") + "-" + slug
	for i := 2; i < 100; i++ {
		dir = filepath.Join(runs, name)
		err = os.Mkdir(dir, 0o755)
		if err == nil {
			return dir, filepath.Join(home, "logs", name), nil
		}
		if !errors.Is(err, os.ErrExist) {
			return "", "", err
		}
		name = fmt.Sprintf("%s-%s-%d", at.Format("2006-01-02-150405"), slug, i)
	}
	return "", "", err
}

// ---- following a run --------------------------------------------------------------

// Live is a run as it goes, for the screen to read with Now.
type Live struct {
	mu       sync.Mutex
	test     Test
	started  time.Time
	ended    time.Time
	stage    string // what Kyro does before or after the work ("" while the agent works)
	dir      string
	activity string
	steps    []LiveStep
	calls    int
	agent    *agent.Agent
	result   *PromptResult
}

// LiveStep is one tool call of the run.
type LiveStep struct {
	Tool, Summary, Display string
	Sub                    string // the subagent that made it ("" for the main agent)
	IsError                bool
	Auto                   bool // Kyro's own check, not the model's call
}

// LiveState is a run as it is at one moment.
type LiveState struct {
	Test           Test
	Started, Ended time.Time
	Stage, Dir     string
	Activity       string     // the call running now ("" between calls)
	Steps          []LiveStep // left out by Brief
	ToolCalls      int
	Tokens         int64
	Result         *PromptResult // set once it ended
}

// Running reports whether the run has not ended yet.
func (s LiveState) Running() bool { return s.Ended.IsZero() }

// stepsKept bounds the steps a Live keeps, the latest.
const stepsKept = 2000

// NewLive starts following a run of t, which starts now.
func NewLive(t Test) *Live { return &Live{test: t, started: time.Now(), stage: "starting"} }

// Now is the run as it is now, every step with it.
func (l *Live) Now() LiveState {
	s := l.Brief()
	l.mu.Lock()
	s.Steps = append([]LiveStep(nil), l.steps...)
	l.mu.Unlock()
	return s
}

// Last is the run's latest n steps, oldest first (Kyro Desktop's work view
// lists what the bench has done).
func (l *Live) Last(n int) []LiveStep {
	l.mu.Lock()
	defer l.mu.Unlock()
	from := max(0, len(l.steps)-n)
	return append([]LiveStep(nil), l.steps[from:]...)
}

// Brief is Now without the steps, for the lists the screen draws many
// times a second.
func (l *Live) Brief() LiveState {
	l.mu.Lock()
	defer l.mu.Unlock()
	s := LiveState{Test: l.test, Started: l.started, Ended: l.ended, Stage: l.stage, Dir: l.dir, Activity: l.activity,
		ToolCalls: l.calls, Result: l.result}
	if l.agent != nil {
		s.Tokens = l.agent.SessionTokens()
	}
	if l.result != nil {
		s.Tokens = int64(l.result.Tokens())
	}
	return s
}

func (l *Live) set(f func(l *Live)) {
	l.mu.Lock()
	f(l)
	l.mu.Unlock()
}

func (l *Live) finish(r *PromptResult) {
	l.set(func(l *Live) { l.ended, l.result, l.stage, l.activity = time.Now(), r, "", "" })
}

// promptUI is the run's screen: it counts what happens and tells the Live.
type promptUI struct {
	mu        sync.Mutex
	r         *PromptResult
	live      *Live
	stepLimit string
	limit     string
	done      bool // the work ended: the counts are final

	text strings.Builder // the reply of the step under way
	last string          // the last reply with words in it
}

func (u *promptUI) Event(e agent.Event) {
	u.mu.Lock()
	done := u.done
	u.mu.Unlock()
	if done {
		return
	}
	switch e.Kind {
	case agent.EvText:
		if e.Sub == "" {
			u.mu.Lock()
			u.text.WriteString(e.Text)
			u.mu.Unlock()
		}
	case agent.EvReplyDone:
		if e.Sub == "" {
			u.mu.Lock()
			if t := strings.TrimSpace(u.text.String()); t != "" {
				u.last = t
			}
			u.text.Reset()
			u.mu.Unlock()
		}
	case agent.EvToolStart:
		what := strings.TrimSpace(e.Tool + " " + e.Summary)
		if e.Sub != "" {
			what = e.Sub + ": " + what
		}
		u.live.set(func(l *Live) { l.activity = what })
	case agent.EvToolEnd:
		u.live.set(func(l *Live) {
			l.activity = ""
			l.steps = append(l.steps, LiveStep{Tool: e.Tool, Summary: e.Summary, Display: e.Display, Sub: e.Sub, IsError: e.IsError, Auto: e.Auto})
			if len(l.steps) > stepsKept {
				l.steps = append([]LiveStep(nil), l.steps[len(l.steps)-stepsKept:]...)
			}
			if !e.Auto {
				l.calls++
			}
		})
		if e.Auto {
			return
		}
		u.mu.Lock()
		u.r.ToolCalls++
		switch {
		case e.Tool == "ask_user":
			u.r.Questions++
		case strings.HasPrefix(e.Display, dispApproval):
			u.r.Refused++
		case e.IsError:
			u.r.ToolErrors++
		}
		u.mu.Unlock()
	case agent.EvNotice:
		if e.Sub != "" {
			return
		}
		u.mu.Lock()
		switch {
		case e.Level == "limit":
			u.limit = e.Text
		case strings.HasPrefix(e.Text, noteStepCap):
			var n int
			fmt.Sscanf(e.Text, noteStepCap+" %d", &n)
			u.stepLimit = fmt.Sprintf("it reached Kyro's limit of %d steps", n)
		}
		u.mu.Unlock()
	}
}

func (u *promptUI) Permission(ctx context.Context, p agent.PermissionRequest) agent.PermissionAnswer {
	u.mu.Lock()
	if !u.done {
		u.r.Refused++
	}
	u.mu.Unlock()
	return agent.PermissionAnswer{Allow: false, Reason: "nobody can approve during the bench"}
}

func (u *promptUI) Ask(ctx context.Context, q tools.Question) (string, error) {
	return "", errors.New("no one to ask in headless mode")
}
