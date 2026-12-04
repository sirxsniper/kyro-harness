package tools

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/session"
)

// A running agent's progress view is what Kyro itself knows of its work:
// its task list, its latest actions with their outcomes, the files it
// changed and its last words, with an estimate of the time it still needs.
// The estimate is Kyro's own arithmetic, never the model's guess, and says
// what it is based on, so the main model answers "how is it going" and
// "when will it be done" from the work itself.

// Estimate is how long Kyro expects work still to take, and why.
type Estimate struct {
	Left  time.Duration
	Known bool   // there is a figure
	Over  bool   // it has run longer than the same kind of step took before
	Sure  string // how sure Kyro is: rough, fair or good
	Basis string // what the figure is based on
}

// Text says the estimate in a line: "about 6m left (rough: 2 of 5 steps
// done, 3m a step so far)".
func (e Estimate) Text() string {
	switch {
	case e.Over:
		return "longer than expected: " + e.Basis
	case !e.Known && e.Basis == "":
		return "none yet"
	case !e.Known:
		return "none yet: " + e.Basis
	case e.Left <= 0:
		return "finishing now (" + e.Basis + ")"
	}
	return fmt.Sprintf("%s left (%s: %s)", about(e.Left), e.Sure, e.Basis)
}

// mins writes a time to the minute: an estimate, and the times it comes
// from, are never as exact as the seconds would say.
func mins(d time.Duration) string {
	if d < time.Minute {
		return "under a minute"
	}
	return Took(d.Round(time.Minute))
}

// about writes a time still to come: "about 6m", "under a minute".
func about(d time.Duration) string {
	if d < time.Minute {
		return mins(d)
	}
	return "about " + mins(d)
}

// sureWord says how sure an estimate from n samples (steps done, earlier
// runs) is: rough with little to go by.
func sureWord(n int) string {
	switch {
	case n <= 2:
		return "rough"
	case n <= 4:
		return "fair"
	}
	return "good"
}

// sureRank orders sureWord's words, the least sure first.
func sureRank(s string) int {
	switch s {
	case "good":
		return 2
	case "fair":
		return 1
	}
	return 0
}

// median is the middle of ds (the mean of the two middle ones for an even
// count).
func median(ds []time.Duration) time.Duration {
	if len(ds) == 0 {
		return 0
	}
	s := slices.Clone(ds)
	slices.Sort(s)
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

// spread writes how long samples took: "4m", or "3m to 7m".
func spread(ds []time.Duration) string {
	lo, hi := slices.Min(ds), slices.Max(ds)
	if mins(lo) == mins(hi) {
		return mins(lo)
	}
	return mins(lo) + " to " + mins(hi)
}

// stepPhases are a workflow's phases in order without the last, where it
// ends, which is not a step.
func stepPhases() []string {
	if len(Phases) == 0 {
		return nil
	}
	return Phases[:len(Phases)-1]
}

// flowEnd is the phase a workflow ends in.
func flowEnd() string {
	if len(Phases) == 0 {
		return ""
	}
	return Phases[len(Phases)-1]
}

// phaseWords is a phase as a sentence names it: "the final checks phase".
func phaseWords(p string) string { return "the " + strings.ToLower(phaseTitle(p)) + " phase" }

// began is when an agent began its work: when it had its turn and its
// seat on its model's server, or when it was started if that was not
// recorded. The time before it is waiting, not work.
func began(it BackgroundItem) time.Time {
	if it.Began.IsZero() {
		return it.Started
	}
	return it.Began
}

// agentEstimate is Kyro's estimate of the time a running agent still
// needs. It comes from the agent's own task list (the steps done of all,
// and the time per step it has worked so far); without a step done, from
// how long earlier agents of the same role took for the same phase in this
// session (earlier); else from how long its phase took in this project's
// earlier workflows (past); else there is none. phaseStart is when its
// phase started, when that phase is the running workflow's (else zero):
// an earlier phase time is a whole phase, so it is set against the time
// the phase has run, not only this agent's part of it.
func agentEstimate(it BackgroundItem, todos []Todo, earlier []time.Duration, past PhaseTimes, phaseStart, now time.Time) Estimate {
	ran := now.Sub(began(it))
	done := 0
	var current *Todo
	for i, t := range todos {
		switch t.Status {
		case "completed":
			done++
		case "in_progress":
			if current == nil {
				current = &todos[i]
			}
		}
	}
	if total := len(todos); total > 0 && done > 0 {
		if done >= total {
			return Estimate{Known: true, Sure: sureWord(done), Basis: fmt.Sprintf("all %d steps of its task list are done", total)}
		}
		per := ran / time.Duration(done)
		left := per * time.Duration(total-done)
		if current != nil && !current.Started.IsZero() {
			// The step in progress has had some of its time already.
			left -= min(max(now.Sub(current.Started), 0), per)
		}
		return Estimate{Left: max(left, 0), Known: true, Sure: sureWord(done),
			Basis: fmt.Sprintf("%d of %d steps done, %s a step so far", done, total, Took(per))}
	}
	if len(earlier) > 0 {
		basis := fmt.Sprintf("an earlier %s run this session took %s", it.Role, mins(earlier[0]))
		if len(earlier) > 1 {
			basis = fmt.Sprintf("%d earlier %s runs this session took %s", len(earlier), it.Role, spread(earlier))
		}
		return fromSamples(earlier, basis, "it", ran)
	}
	if ds := past[it.Phase]; it.Phase != "" && len(ds) > 0 {
		if phaseStart.IsZero() {
			return fromSamples(ds, phaseWords(it.Phase)+" "+pastWords(ds), "it", ran)
		}
		return fromSamples(ds, phaseWords(it.Phase)+" "+pastWords(ds), "the phase", now.Sub(phaseStart))
	}
	if len(todos) == 0 {
		return Estimate{Basis: "it keeps no task list, and nothing earlier of the same kind to go by"}
	}
	return Estimate{Basis: "no step of its task list is done, and nothing earlier of the same kind to go by"}
}

// pastWords says how long a phase took in earlier workflows: "took 4m in
// an earlier workflow of this project".
func pastWords(ds []time.Duration) string {
	if len(ds) == 1 {
		return "took " + mins(ds[0]) + " in an earlier workflow of this project"
	}
	return fmt.Sprintf("took %s in %d earlier workflows of this project", spread(ds), len(ds))
}

// fromSamples estimates the time left of work that has run for ran, from
// how long the same kind of work took before (the middle of samples); who
// is the work as a sentence names it ("it", "the phase").
func fromSamples(samples []time.Duration, basis, who string, ran time.Duration) Estimate {
	left := median(samples) - ran
	if left <= 0 {
		return Estimate{Over: true, Basis: fmt.Sprintf("%s has run %s, and %s", who, Took(ran), basis)}
	}
	return Estimate{Left: left, Known: true, Sure: sureWord(len(samples)), Basis: basis}
}

// sameKind is how long the agents of items that did the same kind of work
// as it worked: the same role in the same phase, started before it, ended
// with a report. Oldest first.
func sameKind(items []BackgroundItem, it BackgroundItem) []time.Duration {
	var out []time.Duration
	for _, o := range items {
		if o.Kind != KindAgent || o.ID == it.ID || o.Running || o.State != "finished" {
			continue
		}
		if o.Role != it.Role || o.Phase != it.Phase || o.Started.After(it.Started) {
			continue
		}
		out = append(out, o.Ended.Sub(began(o)))
	}
	return out
}

// ---- the phase times of earlier workflows ------------------------------------

// PhaseTimes are how long each phase took in a project's earlier
// workflows, by phase, the newest last.
type PhaseTimes map[string][]time.Duration

// flowTimes is one workflow a session log kept: when it started and how
// long each of its phases took.
type flowTimes struct {
	started time.Time
	took    map[string]time.Duration
}

// pastLogs is how many of the newest session logs are read for phase
// times, and pastKeep how many of the newest workflows count for each
// phase: the way the work goes now, not a year ago.
const (
	pastLogs = 50
	pastKeep = 10
)

// phaseLogs keeps what each session log said and how far it was read,
// so a log is read once, and the open session's own log, which grows,
// only from where the last read stopped.
var phaseLogs = struct {
	sync.Mutex
	byPath map[string]*phaseLog
}{byPath: map[string]*phaseLog{}}

type phaseLog struct {
	read    int64     // how far the log was read
	mod     time.Time // when it last changed, as it was then
	flows   []flowTimes
	byStart map[int64]int // each workflow's place in flows, by when it started
}

// pastPhaseTimes reads how long each phase took in the workflows the
// session logs in dir kept, leaving out the one that started at skip (the
// workflow running now). A workflow found in more than one log (a copy of
// a session) counts once.
func pastPhaseTimes(dir string, skip time.Time) PhaseTimes {
	out := PhaseTimes{}
	if dir == "" {
		return out
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return out
	}
	type logFile struct {
		path string
		info os.FileInfo
	}
	var logs []logFile
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".jsonl") {
			continue
		}
		if fi, err := e.Info(); err == nil {
			logs = append(logs, logFile{filepath.Join(dir, e.Name()), fi})
		}
	}
	sort.Slice(logs, func(i, j int) bool { return logs[i].info.ModTime().After(logs[j].info.ModTime()) })
	if len(logs) > pastLogs {
		logs = logs[:pastLogs]
	}
	seen := map[int64]bool{}
	var flows []flowTimes
	for _, l := range logs {
		for _, f := range logFlows(l.path, l.info) {
			k := f.started.UnixNano()
			if seen[k] || f.started.Equal(skip) {
				continue
			}
			seen[k] = true
			flows = append(flows, f)
		}
	}
	sort.Slice(flows, func(i, j int) bool { return flows[i].started.Before(flows[j].started) })
	for _, p := range stepPhases() {
		var ds []time.Duration
		for _, f := range flows {
			if d, ok := f.took[p]; ok {
				ds = append(ds, d)
			}
		}
		if len(ds) > pastKeep {
			ds = ds[len(ds)-pastKeep:]
		}
		if len(ds) > 0 {
			out[p] = ds
		}
	}
	return out
}

// logFlows is the workflows one session log kept, each as its last record
// has it. What was read of the log before is kept: a log that grew is read
// on from there, one that is as it was not at all, and one that shrank
// (written anew) from its start.
func logFlows(path string, fi os.FileInfo) []flowTimes {
	phaseLogs.Lock()
	defer phaseLogs.Unlock()
	c := phaseLogs.byPath[path]
	switch {
	case c != nil && c.read == fi.Size() && c.mod.Equal(fi.ModTime()):
		return slices.Clone(c.flows)
	case c == nil || fi.Size() < c.read || fi.Size() == c.read:
		c = &phaseLog{byStart: map[int64]int{}}
		phaseLogs.byPath[path] = c
	}
	events, read := session.EventsFrom(path, "state", c.read)
	for _, e := range events {
		if f, ok := flowOf(e.Data); ok {
			k := f.started.UnixNano()
			if i, ok := c.byStart[k]; ok {
				c.flows[i] = f
				continue
			}
			c.byStart[k] = len(c.flows)
			c.flows = append(c.flows, f)
		}
	}
	c.read, c.mod = read, fi.ModTime()
	return slices.Clone(c.flows)
}

// flowOf is the workflow a session log's state record holds, with how long
// each phase took. A phase counts once it ended, unless the workflow was
// stopped in it; one that ended at once (skipped, or the end itself) does
// not count.
func flowOf(data json.RawMessage) (flowTimes, bool) {
	var rec struct {
		Workflow *struct {
			Started    time.Time            `json:"started"`
			PhaseStart map[string]time.Time `json:"phase_start"`
			PhaseEnd   map[string]time.Time `json:"phase_end"`
			StoppedIn  string               `json:"stopped_in"`
		} `json:"workflow"`
	}
	if json.Unmarshal(data, &rec) != nil || rec.Workflow == nil || rec.Workflow.Started.IsZero() {
		return flowTimes{}, false
	}
	w := rec.Workflow
	f := flowTimes{started: w.Started, took: map[string]time.Duration{}}
	for p, start := range w.PhaseStart {
		end, ok := w.PhaseEnd[p]
		if !ok || p == w.StoppedIn || p == flowEnd() {
			continue
		}
		if d := end.Sub(start); d >= time.Second {
			f.took[p] = d
		}
	}
	return f, true
}

// ---- the views --------------------------------------------------------------

// briefLine is the first line of an agent's brief that says what to do:
// not a "You are ..." line, and not a lead-in that ends with a colon.
func briefLine(task string) string {
	first := ""
	for _, line := range strings.Split(task, "\n") {
		line = plainLine(line)
		if line == "" {
			continue
		}
		if first == "" {
			first = line
		}
		if strings.HasPrefix(line, "You are") || strings.HasSuffix(line, ":") {
			continue
		}
		return cutWords(line, 160)
	}
	return cutWords(first, 160)
}

// lastWords is the end of what an agent last wrote, about n characters,
// on one line and cut at a word.
func lastWords(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	cut := string(r[len(r)-n:])
	if i := strings.IndexByte(cut, ' '); i >= 0 && i < len(cut)-1 {
		cut = cut[i+1:]
	}
	return "…" + cut
}

// maxFilesShown is how many changed files the progress view names.
const maxFilesShown = 12

// filesHead starts the progress view's line of changed files, naming what
// it counts.
const filesHead = "Files changed with edit and write_file: "

// agentView is a running agent's progress view, in this order: its task,
// role, phase, time so far, tool calls and tokens, what it is doing now;
// its own task list; its latest actions with their outcomes; the files it
// changed; its last words; and Kyro's estimate.
func agentView(it BackgroundItem, tokens int64, todos []Todo, est Estimate, now time.Time) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s (%s) is running. What Kyro sees of its work:\n", capital(it.Name()), it.Label)
	task := briefLine(it.Task)
	if task == "" {
		task = it.Label
	}
	b.WriteString("Task: " + task + "\n")
	meta := []string{"Role: " + it.Role}
	if it.Phase != "" {
		meta = append(meta, "phase: "+phaseTitle(it.Phase))
	}
	meta = append(meta, Took(now.Sub(it.Started))+" so far")
	if w := it.Began.Sub(it.Started); !it.Began.IsZero() && w >= time.Minute {
		meta = append(meta, "waited "+mins(w)+" to start")
	}
	meta = append(meta, countText(it.Tools, "tool call", "tool calls"))
	if tokens > 0 {
		meta = append(meta, Tokens(int(tokens))+" tokens")
	}
	b.WriteString(strings.Join(meta, " · ") + "\n")
	doing := it.Activity
	if doing == "" {
		doing = "between tool calls (thinking or writing)"
	}
	b.WriteString("Now: " + doing + "\n")
	if len(todos) == 0 {
		b.WriteString("Its task list: none\n")
	} else {
		done, doingN := 0, 0
		var list strings.Builder
		for _, t := range todos {
			mark := "[ ]"
			switch t.Status {
			case "completed":
				mark = "[x]"
				done++
			case "in_progress":
				mark = "[>]"
				doingN++
			}
			list.WriteString("  " + mark + " " + t.Content + "\n")
		}
		fmt.Fprintf(&b, "Its task list: %d done, %d in progress, %d in all\n%s", done, doingN, len(todos), list.String())
	}
	acts, head := it.Acts, "Latest actions, oldest first:"
	if len(acts) == 0 && len(it.Recent) > 0 {
		acts, head = it.Recent, "Latest tool calls, oldest first:"
	}
	if len(acts) == 0 {
		b.WriteString("Latest actions: none yet\n")
	} else {
		b.WriteString(head + "\n- " + strings.Join(acts, "\n- ") + "\n")
	}
	// Only edit and write_file tell Kyro what they changed: a command
	// that changes files is not counted, and the line says so.
	if len(it.Files) == 0 {
		b.WriteString(filesHead + "none\n")
	} else {
		var names []string
		for i, f := range it.Files {
			if i == maxFilesShown {
				names = append(names, fmt.Sprintf("and %d more", len(it.Files)-maxFilesShown))
				break
			}
			names = append(names, fmt.Sprintf("%s +%d -%d", f.Path, f.Added, f.Removed))
		}
		b.WriteString(filesHead + strings.Join(names, ", ") + "\n")
	}
	if w := lastWords(it.Words, 400); w != "" {
		b.WriteString("Last words: " + w + "\n")
	}
	b.WriteString("Estimate: " + est.Text())
	return b.String()
}

// workflowTimeline is a running workflow's phases in their order: each
// finished phase and how long it took, the current one and its time so
// far, and those left with the time they took in this project's earlier
// workflows (past), then the total Kyro expects. cur is the estimate of
// the current phase from the agents working on it (phaseEstimate).
func workflowTimeline(wf *Workflow, past PhaseTimes, cur Estimate, now time.Time) string {
	steps := stepPhases()
	at := slices.Index(steps, wf.Phase)
	var b strings.Builder
	fmt.Fprintf(&b, "Workflow timeline (%s so far): %s\n", Took(now.Sub(wf.Started)), cutWords(oneLine(wf.Goal), 80))
	if at < 0 {
		fmt.Fprintf(&b, "- %s: now, %s so far", phaseTitle(wf.Phase), Took(now.Sub(wf.PhaseStart[wf.Phase])))
		return b.String()
	}
	var total time.Duration
	sure, parts := "good", 0
	var unknown []string
	part := func(e Estimate) {
		total += max(e.Left, 0)
		parts++
		if sureRank(e.Sure) < sureRank(sure) {
			sure = e.Sure
		}
	}
	for i, p := range steps {
		start, ran := wf.PhaseStart[p]
		end, ended := wf.PhaseEnd[p]
		switch {
		case i < at && ran && ended && !end.Before(start):
			fmt.Fprintf(&b, "- %s: took %s\n", phaseTitle(p), Took(end.Sub(start)))
		case i < at:
			fmt.Fprintf(&b, "- %s: skipped\n", phaseTitle(p))
		case i == at:
			in := now.Sub(start)
			e := cur
			if !e.Known && !e.Over {
				if ds := past[p]; len(ds) > 0 {
					e = fromSamples(ds, phaseWords(p)+" "+pastWords(ds), "the phase", in)
				}
			}
			fmt.Fprintf(&b, "- %s: now, %s so far; estimate %s\n", phaseTitle(p), Took(in), e.Text())
			if e.Known {
				part(e)
			} else {
				unknown = append(unknown, strings.ToLower(phaseTitle(p)))
			}
		default:
			ds := past[p]
			if len(ds) == 0 {
				fmt.Fprintf(&b, "- %s: no earlier time\n", phaseTitle(p))
				unknown = append(unknown, strings.ToLower(phaseTitle(p)))
				continue
			}
			e := Estimate{Left: median(ds), Known: true, Sure: sureWord(len(ds))}
			fmt.Fprintf(&b, "- %s: %s (%s: it %s)\n", phaseTitle(p), about(e.Left), e.Sure, pastWords(ds))
			part(e)
		}
	}
	switch {
	case parts == 0:
		b.WriteString("Total: none yet: not enough earlier times to go by")
	case len(unknown) > 0:
		fmt.Fprintf(&b, "Total: %s left (%s), not counting %s", about(total), sure, joinAnd(unknown))
	default:
		fmt.Fprintf(&b, "Total: %s left (%s)", about(total), sure)
	}
	return b.String()
}

// joinAnd joins words as a sentence lists them: "a", "a and b", "a, b and c".
func joinAnd(words []string) string {
	switch len(words) {
	case 0:
		return ""
	case 1:
		return words[0]
	}
	return strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1]
}

// runningFlow is the workflow that is running now (nil when none is).
func runningFlow(env *Env) *Workflow {
	if env.State == nil {
		return nil
	}
	_, wf := env.State.Snapshot()
	if wf == nil || wf.Phase == flowEnd() {
		return nil
	}
	return wf
}

// phaseStartOf is when an agent's phase started, when that phase is the
// running workflow's; else zero.
func phaseStartOf(wf *Workflow, it BackgroundItem) time.Time {
	if wf == nil || it.Phase == "" || it.Phase != wf.Phase {
		return time.Time{}
	}
	return wf.PhaseStart[it.Phase]
}

// phaseEstimate is the time the running workflow's current phase still
// needs, from every agent the main agent runs in it: the phase ends with
// its slowest. One that has run longer than expected makes the phase
// longer than expected; one with no figure leaves the phase to its earlier
// times (no estimate here); else it is the largest time left, as sure as
// the least sure of them.
func phaseEstimate(b *Background, items []BackgroundItem, wf *Workflow, past PhaseTimes, now time.Time) Estimate {
	var ests []Estimate
	for _, it := range items {
		if it.Kind != KindAgent || !it.Running || it.Owner != "" || it.Phase != wf.Phase {
			continue
		}
		_, todos := b.Live(it.ID)
		ests = append(ests, agentEstimate(it, todos, sameKind(items, it), past, phaseStartOf(wf, it), now))
	}
	for _, e := range ests {
		if e.Over {
			return e
		}
	}
	if len(ests) == 0 {
		return Estimate{}
	}
	out, sure := ests[0], ests[0].Sure
	for _, e := range ests {
		if !e.Known {
			return Estimate{}
		}
		if e.Left > out.Left {
			out = e
		}
		if sureRank(e.Sure) < sureRank(sure) {
			sure = e.Sure
		}
	}
	out.Sure = sure
	return out
}

// AgentProgress is a running agent's progress view as the model reads it,
// with the timeline of the workflow running now, if any.
func AgentProgress(env *Env, it BackgroundItem) string {
	now := time.Now()
	b := env.bg()
	tokens, todos := b.Live(it.ID)
	wf := runningFlow(env)
	var past PhaseTimes
	if wf != nil {
		past = pastPhaseTimes(env.SessionsDir, wf.Started)
	}
	items := b.List()
	est := agentEstimate(it, todos, sameKind(items, it), past, phaseStartOf(wf, it), now)
	view := env.Secrets.Scrub(agentView(it, tokens, todos, est, now))
	if wf != nil {
		view += "\n" + env.Secrets.Scrub(workflowTimeline(wf, past, phaseEstimate(b, items, wf, past, now), now))
	}
	return view
}

// FlowTimeline is the timeline of the workflow running now, with the
// estimate of the agents working on its phase ("" when no workflow runs).
func FlowTimeline(env *Env) string {
	wf := runningFlow(env)
	if wf == nil {
		return ""
	}
	now := time.Now()
	b := env.bg()
	past := pastPhaseTimes(env.SessionsDir, wf.Started)
	return env.Secrets.Scrub(workflowTimeline(wf, past, phaseEstimate(b, b.List(), wf, past, now), now))
}

// Short says the estimate in a few words, for a line of the jobs list:
// "about 6m left (rough)".
func (e Estimate) Short() string {
	switch {
	case e.Over:
		return "longer than expected"
	case !e.Known:
		return "no estimate yet"
	case e.Left <= 0:
		return "finishing now"
	}
	return fmt.Sprintf("%s left (%s)", about(e.Left), e.Sure)
}

// listTail is what the main agent's jobs list adds to a running agent's
// line: its task list's tally and Kyro's estimate, " · 2 of 5 steps done ·
// about 6m left (rough)".
func listTail(b *Background, items []BackgroundItem, it BackgroundItem, wf *Workflow, past PhaseTimes, now time.Time) string {
	_, todos := b.Live(it.ID)
	s := ""
	if len(todos) > 0 {
		done := 0
		for _, t := range todos {
			if t.Status == "completed" {
				done++
			}
		}
		s = fmt.Sprintf(" · %d of %d steps done", done, len(todos))
	}
	e := agentEstimate(it, todos, sameKind(items, it), past, phaseStartOf(wf, it), now)
	return s + " · " + e.Short()
}
