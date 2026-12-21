package bench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// After the work, a judge with a clean context reads the prompt and the
// run folder, turns the prompt into a checklist and finds evidence for
// each line, and says whether the thing works. Kyro pictures a page
// itself at desktop and phone size, starts a server the run wrote so the
// judge can try it, and scores what the judge found.

// Sizes Kyro pictures a page at.
var shotSizes = [][2]int{{1280, 800}, {390, 844}}

// takePicture pictures a page (tools.Picture; tests put their own here).
var takePicture = tools.Picture

// shotName is the file a picture of the page is saved as in the run
// folder.
func shotName(w, h int) string { return fmt.Sprintf("shot-%dx%d.png", w, h) }

// judgeable reports whether a run's work is judged: it did its work, or
// as much as a limit let it, and the user did not stop it.
func judgeable(r *PromptResult) bool {
	switch {
	case r.Dir == "" || r.AgentMS == 0:
		return false
	case r.Outcome == Finished:
		return true
	case r.Outcome == Stopped:
		return !r.StoppedByYou()
	}
	return r.Outcome == Failed
}

// judgeSetup is what the judge runs with: the run's own models (the judge
// is a helper, on the subagent model when there is one), reasoning level,
// rules, web and shell.
type judgeSetup struct {
	o          PromptOptions
	dir, logs  string
	tmp, shell string
	web        tools.Web
	rules      permission.Rules
	made       []string // the files the run made, for the judge's task
}

// judgeStopped is why a run the user stopped while it was judged has no
// judgement.
const judgeStopped = "stopped while it was judged"

// Stopped reports a judge the user stopped, at any step: while Kyro
// started the run's server for it, pictured the page or the judge read the
// work.
func (j *Judgement) Stopped() bool { return j != nil && j.Error == judgeStopped }

// judgeRun judges the run's work and keeps what it found on r.
func judgeRun(ctx context.Context, t Test, r *PromptResult, js judgeSetup, live *Live) {
	start := time.Now()
	j := &Judgement{Works: Works{Starts: true}}
	r.Judge = j
	defer func() {
		if ctx.Err() != nil {
			j.Error = judgeStopped // however far it got, it gave no answer
		}
		j.MS = time.Since(start).Milliseconds()
	}()

	p := FindProduct(js.dir)
	r.Product = &p
	tmp := filepath.Join(js.tmp, "judge")
	if js.tmp == "" {
		dir, err := os.MkdirTemp("", "kyro-judge-")
		if err != nil {
			j.Error = "no scratch folder for the judge: " + err.Error()
			return
		}
		defer os.RemoveAll(dir)
		tmp = dir
	}
	os.MkdirAll(tmp, 0o700)

	var notes []string // what Kyro found itself, for the judge
	target := ""
	switch p.Kind {
	case ProductPage:
		target = filepath.Join(js.dir, filepath.FromSlash(p.Path))
	case ProductServer:
		live.set(func(l *Live) { l.stage = "starting " + p.Command })
		bg := tools.NewBackground()
		defer func() {
			for _, it := range bg.List() {
				if it.Running {
					bg.Stop(it.ID, "Kyro")
					bg.Wait(context.Background(), it.ID, 5*time.Second)
				}
			}
		}()
		watch := PortToWatch(ctx, p.Port)
		it, err := bg.StartJob(tools.JobStart{Shell: js.shell, Dir: js.dir, Root: js.dir, Command: p.Command, Tmp: tmp, Owner: "bench", Env: ServerEnv})
		if err == nil {
			var addr string
			addr, err = WaitForServer(ctx, func() (tools.BackgroundItem, bool) { return bg.Get(it.ID) }, watch, ServerWait)
			err = WithTakenPort(err, p.Port, watch)
			if err == nil {
				// The address is the judge's alone: this server stops once
				// judging ends, and the one the user tries is Kyro's own job.
				target = addr
				notes = append(notes, fmt.Sprintf("Kyro started it with `%s` in the folder, and it answers at %s; Kyro stops it when you are done.", p.Command, addr))
			}
		}
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			j.Works.Starts = false
			j.Works.Problems = append(j.Works.Problems, fmt.Sprintf("%s did not start: %v", p.Command, err))
			notes = append(notes, fmt.Sprintf("Kyro ran `%s` in the folder to start it, and it did not start: %v.", p.Command, err))
		}
	}
	if target != "" {
		live.set(func(l *Live) { l.stage = "picturing the page" })
		env := &tools.Env{Root: js.dir, TmpDir: tmp, State: tools.NewState(), Secrets: tools.NewSecrets()}
		picture := takePicture
		if js.o.Picture != nil {
			picture = js.o.Picture
		}
		for _, sz := range shotSizes {
			shot, err := picture(ctx, env, target, sz[0], sz[1], 1500*time.Millisecond)
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				notes = append(notes, fmt.Sprintf("Kyro could not picture it at %dx%d: %v.", sz[0], sz[1], err))
				continue
			}
			name := shotName(sz[0], sz[1])
			if err := os.WriteFile(filepath.Join(js.dir, name), shot.PNG, 0o644); err != nil {
				continue
			}
			j.Shots = append(j.Shots, Shot{File: name, Width: sz[0], Height: sz[1], ScriptErrors: shot.ScriptErrors, Console: shot.Console})
		}
	}

	live.set(func(l *Live) { l.stage = "judging" })
	logDir := filepath.Join(js.logs, "judge")
	log, err := session.New(logDir)
	if err != nil {
		j.Error = "the judge's log could not be made: " + err.Error()
		return
	}
	notesName, projNotes, _ := agent.ProjectNotes(js.dir, "")
	scratch := "$KYRO_TMP, the scratch folder, is " + filepath.ToSlash(tools.ScratchPath(tmp)) + " here; write_file, edit and read_file take $KYRO_TMP/name as a path.\n"
	cfg := agent.Config{
		Root: js.dir, Main: js.o.Model, Subagent: js.o.Subagent, Vision: js.o.Vision, Effort: js.o.Effort, ContextLimit: js.o.ContextLimit,
		Mode: permission.Auto, Rules: js.rules, Web: js.web, Log: log, Headless: true, Unattended: true,
		System: agent.SystemPrompt(js.dir, js.shell, notesName, projNotes, "", nil, scratch+tools.PlatformNote(js.shell)),
		MemDir: filepath.Join(logDir, "memory"), TmpDir: tmp, KyroHome: js.o.KyroHome, Shell: js.shell,
		Conv: "bench-judge",
	}
	ui := &judgeUI{live: live}
	ja := agent.New(cfg, ui)
	task := judgeTask(t, r, p, j.Shots, notes, js.made)
	var parsed *Judgement
	reply, err := ja.Judge(ctx, task, func(reply string) string {
		v, err := parseVerdict(reply)
		if err != nil {
			return "[Kyro] Kyro cannot read the JSON object in your reply: " + err.Error() + ". Reply with only the JSON object, as asked, in a json code block."
		}
		parsed = v
		return ""
	})
	ja.StopAllBackgroundWait(stopWait)
	log.Close()
	var used TaskResult
	readLog(log.Path, &used)
	j.Calls, j.Tokens = used.ModelCalls, used.PromptTokens+used.CompletionTokens
	ui.mu.Lock()
	j.Tools = ui.calls
	ui.mu.Unlock()
	switch {
	case ctx.Err() != nil:
		return
	case err != nil:
		j.Error = "the judge failed: " + shortLine(err.Error(), 200)
		return
	}
	if parsed == nil {
		v, perr := parseVerdict(reply)
		if perr != nil {
			j.Error = "the judge's answer could not be read: " + perr.Error()
			return
		}
		parsed = v
	}
	// What Kyro saw itself stands, whatever the judge says.
	w := parsed.Works
	w.Problems = append(append([]string(nil), j.Works.Problems...), w.Problems...)
	if !j.Works.Starts {
		w.Starts = false
	}
	for _, s := range j.Shots {
		if s.ScriptErrors > 0 && !w.ScriptErrors {
			w.ScriptErrors = true
			w.Problems = append(w.Problems, fmt.Sprintf("the page logged %s at %dx%d", countWords(s.ScriptErrors, "script error", "script errors"), s.Width, s.Height))
		}
	}
	for _, c := range r.Checks {
		if !c.OK && !w.TestsFail {
			w.TestsFail = true
			w.Problems = append(w.Problems, "Kyro's check failed: "+c.Command)
		}
	}
	j.Checklist, j.Works, j.Run = parsed.Checklist, w, parsed.Run
}

// judgeTask is what the judge is asked: the prompt word for word, the
// folder, the run's last reply, what Kyro found itself, and the answer to
// give.
func judgeTask(t Test, r *PromptResult, p Product, shots []Shot, notes []string, made []string) string {
	var b strings.Builder
	b.WriteString("Judge the work a run did for this request. The request, word for word:\n\n<<<\n" + strings.TrimSpace(t.Prompt) + "\n>>>\n\n")
	b.WriteString("The work is in your working folder, " + r.Dir)
	if t.FromProject {
		b.WriteString(", a copy of the user's project with the run's changes in it")
	}
	b.WriteString(".")
	if len(made) > 0 {
		verb := "made"
		if t.FromProject {
			verb = "made or changed"
		}
		names := made
		if len(names) > 30 {
			names = names[:30]
		}
		fmt.Fprintf(&b, " The run %s %d files: %s", verb, r.FileCount, strings.Join(names, ", "))
		if r.FileCount > len(names) {
			fmt.Fprintf(&b, " and %d more", r.FileCount-len(names))
		}
		b.WriteString(".")
	}
	b.WriteString("\n")
	if r.Outcome != Finished {
		b.WriteString("The run did not finish: " + outcomeLine(r) + ".\n")
	}
	if r.Reply != "" {
		b.WriteString("The run's last reply, word for word:\n<<<\n" + r.Reply + "\n>>>\n")
	} else {
		b.WriteString("The run gave no reply in words.\n")
	}
	if len(r.Checks) > 0 {
		var cs []string
		for _, c := range r.Checks {
			if c.OK {
				cs = append(cs, "`"+c.Command+"` passed")
			} else {
				cs = append(cs, "`"+c.Command+"` failed")
			}
		}
		b.WriteString("Kyro ran the folder's checks: " + strings.Join(cs, ", ") + ".\n")
	}
	switch p.Kind {
	case ProductPage:
		b.WriteString("The page is " + p.Path + ", opened as a file.\n")
	case ProductServer:
		b.WriteString("It is served with `" + p.Command + "`.\n")
	}
	for _, n := range notes {
		b.WriteString(n + "\n")
	}
	for _, s := range shots {
		fmt.Fprintf(&b, "Kyro pictured the page at %dx%d (%s in the folder, Kyro's own file)", s.Width, s.Height, s.File)
		if s.ScriptErrors > 0 {
			fmt.Fprintf(&b, "; its console logged %d script errors", s.ScriptErrors)
		}
		if len(s.Console) > 0 {
			b.WriteString("; the console said: " + strings.Join(s.Console, " | "))
		}
		b.WriteString(".\n")
	}
	if len(shots) > 0 {
		b.WriteString("Look at it yourself with the screenshot tool, at 1280x800 and at 390x844, and further down the page where it matters.\n")
	}
	b.WriteString(`
1. Turn the request into a checklist of every requirement it states: one short line each, in the request's order. Invent none and leave none out; where it names several things ("services, projects and testimonials"), each is a requirement of its own.
2. Mark each met, partial or missing, with one line of evidence: a file and what is in it, a command and what it printed, a screenshot and what it shows, or the reply and what it says.
3. Say whether it works. starts: false when it does not open or start without errors. script_errors: true when the page's console shows script errors. tests_fail: true when its own tests fail. phone_broken: true when a page breaks at 390x844 (cut off, overlapping, scrolling sideways). problems: one line for each problem.
4. run: the command a person types to use it, when it is not a page or a document ("" otherwise).

End your reply with the JSON object in a json code block:
{"checklist": [{"requirement": "...", "result": "met", "evidence": "..."}], "works": {"starts": true, "script_errors": false, "tests_fail": false, "phone_broken": false, "problems": []}, "run": ""}
`)
	return b.String()
}

// outcomeLine is how a run ended, in a few words.
func outcomeLine(r *PromptResult) string {
	if r.Reason == "" {
		return r.Outcome
	}
	return r.Outcome + ", " + r.Reason
}

// verdict is the judge's answer as it writes it.
type verdict struct {
	Checklist []Requirement `json:"checklist"`
	Works     struct {
		Starts       *bool    `json:"starts"`
		ScriptErrors bool     `json:"script_errors"`
		TestsFail    bool     `json:"tests_fail"`
		PhoneBroken  bool     `json:"phone_broken"`
		Problems     []string `json:"problems"`
	} `json:"works"`
	Run string `json:"run"`
}

// resultWords are the ways a judge says how a requirement is met.
var resultWords = map[string]string{
	"met": Met, "yes": Met, "done": Met, "pass": Met, "passed": Met,
	"partial": Partial, "partly": Partial, "partially": Partial, "part": Partial, "partially met": Partial,
	"missing": Missing, "not met": Missing, "no": Missing, "absent": Missing, "fail": Missing, "failed": Missing, "unmet": Missing,
}

// parseVerdict reads the judge's JSON object from its reply: the last one
// with a checklist, in a code block or not.
func parseVerdict(reply string) (*Judgement, error) {
	var found *verdict
	for i := 0; i < len(reply); i++ {
		if reply[i] != '{' {
			continue
		}
		var v verdict
		var raw map[string]json.RawMessage
		dec := json.NewDecoder(strings.NewReader(reply[i:]))
		if dec.Decode(&raw) != nil || raw["checklist"] == nil {
			continue
		}
		if json.Unmarshal(mustJSON(raw), &v) != nil {
			continue
		}
		found = &v
		i += int(dec.InputOffset()) - 1
	}
	if found == nil {
		return nil, errors.New("no JSON object with a checklist")
	}
	j := &Judgement{Run: strings.TrimSpace(found.Run)}
	for _, q := range found.Checklist {
		q.Text, q.Evidence = strings.TrimSpace(q.Text), strings.TrimSpace(q.Evidence)
		res, ok := resultWords[strings.ToLower(strings.TrimSpace(q.Result))]
		if q.Text == "" {
			continue
		}
		if !ok {
			return nil, fmt.Errorf("%q is marked %q, not met, partial or missing", shortLine(q.Text, 60), q.Result)
		}
		q.Result = res
		j.Checklist = append(j.Checklist, q)
	}
	if len(j.Checklist) == 0 {
		return nil, errors.New("the checklist is empty")
	}
	w := found.Works
	j.Works = Works{Starts: w.Starts == nil || *w.Starts, ScriptErrors: w.ScriptErrors, TestsFail: w.TestsFail, PhoneBroken: w.PhoneBroken}
	for _, p := range w.Problems {
		if p = strings.TrimSpace(p); p != "" {
			j.Works.Problems = append(j.Works.Problems, p)
		}
	}
	return j, nil
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// judgeUI follows the judge for the work view, and refuses what needs an
// approval: no one is there to give one.
type judgeUI struct {
	mu    sync.Mutex
	live  *Live
	calls int
}

func (u *judgeUI) Event(e agent.Event) {
	switch e.Kind {
	case agent.EvToolStart:
		u.live.set(func(l *Live) { l.activity = strings.TrimSpace("judge: " + e.Tool + " " + e.Summary) })
	case agent.EvToolEnd:
		if e.Auto {
			return
		}
		u.mu.Lock()
		u.calls++
		u.mu.Unlock()
		u.live.set(func(l *Live) {
			l.activity = ""
			l.steps = append(l.steps, LiveStep{Tool: e.Tool, Summary: e.Summary, Display: e.Display, Sub: agent.RoleJudge, IsError: e.IsError})
			if len(l.steps) > stepsKept {
				l.steps = append([]LiveStep(nil), l.steps[len(l.steps)-stepsKept:]...)
			}
		})
	}
}

func (u *judgeUI) Permission(ctx context.Context, p agent.PermissionRequest) agent.PermissionAnswer {
	return agent.PermissionAnswer{Allow: false, Reason: "nobody can approve during the bench"}
}

func (u *judgeUI) Ask(ctx context.Context, q tools.Question) (string, error) {
	return "", errors.New("no one to ask in headless mode")
}
