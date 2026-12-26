package tui

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/bench"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// /bench runs a test of how Kyro does on a piece of work: a prompt, in a
// folder of its own (or a copy of the project), beside the conversation,
// which stays free. The sidebar, the jobs list and the work view follow
// it, and its result card comes into the conversation when it ends.

// benchState is the bench running now, or the last one, kept for the work
// view and /jobs once it has ended.
type benchState struct {
	live   *bench.Live
	cancel context.CancelFunc
	id     int
}

// benchDoneMsg is the end of the bench run id.
type benchDoneMsg struct {
	id int
	r  *bench.PromptResult
}

// benchHome is the bench folder: the runs, their logs, the history and the
// user's own tests for every project.
func benchHome() string { return config.Path("bench") }

// benchTitle is the picker's title.
const benchTitle = "Bench: pick a test, or type your own prompt"

// benchOwnRow is the picker's last row, which leaves the prompt to the user.
const benchOwnRow = "Type your own prompt"

// benchNow is the bench as it is now, without its steps, and whether
// there is one.
func (m *model) benchNow() (bench.LiveState, bool) {
	if m.bn == nil {
		return bench.LiveState{}, false
	}
	return m.bn.live.Brief(), true
}

// benchRunning reports a bench that has not ended.
func (m *model) benchRunning() bool {
	s, ok := m.benchNow()
	return ok && s.Running()
}

// benchShown reports a bench for the running lists: one running, or one
// that ended a few seconds ago.
func (m *model) benchShown() (bench.LiveState, bool) {
	s, ok := m.benchNow()
	if !ok || !s.Running() && time.Since(s.Ended) >= 8*time.Second {
		return s, false
	}
	return s, true
}

// cmdBench is /bench: the picker with nothing after it, /bench rate to
// score the last run, else a run of the words given.
func (m *model) cmdBench(args string) tea.Cmd {
	if n, note, rate := parseRate(args); rate {
		if n == 0 {
			return m.say(benchRateUsage, "info")
		}
		return m.rateBench(n, note)
	}
	if m.benchRunning() {
		return m.say(m.benchBusy(), "warn")
	}
	if strings.TrimSpace(args) == "" {
		return m.benchPicker()
	}
	return m.startBench(bench.Typed(args))
}

// benchBusy says a bench runs already.
func (m *model) benchBusy() string {
	s, _ := m.benchNow()
	return fmt.Sprintf("A bench is running already: %s, for %s. One runs at a time: wait for its result, or stop it with /jobs stop bench.", s.Test.Name, span(time.Since(s.Started)))
}

// benchItems are the picker's rows and its headings: the ready-made tests
// by category, the user's own, then the row to type a prompt.
func (m *model) benchItems() ([]pickItem, map[int]string, []string) {
	var items []pickItem
	groups := map[int]string{}
	group := ""
	add := func(it pickItem, heading string) {
		if heading != group || len(items) == 0 {
			groups[len(items)] = heading
			group = heading
		}
		items = append(items, it)
	}
	for _, t := range bench.Presets() {
		add(pickItem{Label: t.Name, Detail: t.Prompt, Value: t}, t.Category)
	}
	own, problems := bench.UserTests(filepath.Join(m.o.Root, ".kyro", "bench"), benchHome())
	for _, t := range own {
		detail := t.Prompt
		if t.Category != "" {
			detail = t.Category + " · " + detail
		}
		add(pickItem{Label: t.Name, Detail: detail, Value: t}, bench.YourTests)
	}
	add(pickItem{Label: benchOwnRow, Detail: "/bench and what Kyro should do, then enter"}, "Your prompt")
	return items, groups, problems
}

func (m *model) benchPicker() tea.Cmd {
	items, groups, problems := m.benchItems()
	m.pick = &picker{title: benchTitle, items: items, groups: groups, labelMax: 24, onPick: func(it pickItem) tea.Cmd {
		t, ok := it.Value.(bench.Test)
		if !ok {
			text := []rune("/bench ")
			m.setInput(text, len(text))
			m.deskBack(string(text)) // the window's box, where its user types
			return nil
		}
		if m.benchRunning() {
			return m.say(m.benchBusy(), "warn")
		}
		return m.startBench(t)
	}}
	if len(problems) > 0 {
		return m.say("Not read as a test: "+strings.Join(problems, "; ")+".", "warn")
	}
	return nil
}

// startBench runs t in the background with the session's model and
// reasoning level.
func (m *model) startBench(t bench.Test) tea.Cmd {
	if !m.a.HasModel() {
		if s := m.o.Settings; s != nil && len(s.Providers) > 0 {
			return m.say("No model is chosen. Pick one with /model, then /bench.", "warn")
		}
		return m.say("No model connected yet: /connect first, then /bench.", "warn")
	}
	m.stopBenchApp() // the last bench's server makes way for this one's
	main := m.a.Model()
	live := bench.NewLive(t)
	ctx, cancel := context.WithCancel(context.Background())
	id := 1
	if m.bn != nil {
		id = m.bn.id + 1
	}
	m.bn = &benchState{live: live, cancel: cancel, id: id}
	o := m.benchOptions(main)
	where := "in a fresh folder under " + tildify(filepath.Join(benchHome(), "runs"))
	if t.FromProject {
		where = "on a copy of this project, which stays as it is"
	}
	m.dirty()
	run := func() tea.Msg {
		defer cancel()
		return benchDoneMsg{id: id, r: bench.RunPrompt(ctx, t, o, live)}
	}
	shows := "Tab shows its steps"
	if m.desk != nil {
		shows = "The work view (Ctrl E) shows it" // Kyro Desktop's window
	}
	note := "Bench: " + t.Name + ", " + where + ", in Auto with no one to answer. " + shows + "; the result comes here when it ends."
	return tea.Batch(m.say(note, "info"), m.startTick(), run)
}

// benchOptions set a run up as the session is: its models, reasoning
// level, context limit, subagents, web and the user's own permission
// rules.
func (m *model) benchOptions(main agent.Model) bench.PromptOptions {
	o := bench.PromptOptions{
		Model: main, Subagent: m.a.SubagentModel(), Vision: m.a.VisionModel(),
		Effort: m.a.Effort(), ContextLimit: m.a.ContextLimit(), Subagents: m.a.Subagents(),
		Web: m.o.Web, Project: m.o.Root,
		Home: benchHome(), TmpDir: config.Path("tmp", "bench"), KyroHome: config.Dir(),
	}
	if s := m.o.Settings; s != nil {
		o.Rules = permission.Rules{Allow: s.Permissions.Allow, Ask: s.Permissions.Ask, Deny: s.Permissions.Deny}
		o.ReservedPorts = s.ReservedPorts
	}
	if main.Client != nil {
		o.Redact = []string{main.Client.BaseURL, main.Client.APIKey}
	}
	o.Picture = benchPicture
	return o
}

// benchPicture pictures a page for a bench's judge (nil: in the browser;
// tests set their own).
var benchPicture func(ctx context.Context, env *tools.Env, target string, w, h int, wait time.Duration) (tools.Shot, error)

// stopBench stops the bench that runs ("" when none does).
func (m *model) stopBench() string {
	if !m.benchRunning() {
		return ""
	}
	s, _ := m.benchNow()
	m.bn.cancel()
	return "the bench (" + s.Test.Name + ")"
}

// benchDone prints the result card of the run that ended, and opens what
// it made and its report.
func (m *model) benchDone(msg benchDoneMsg) tea.Cmd {
	if m.bn == nil || msg.id != m.bn.id || msg.r == nil {
		return nil
	}
	r := msg.r
	m.bnLast = r
	m.dirty()
	// A window or a console page learns at once that the bench ended, with
	// its result card: its running lists and chip no longer say it runs
	// beside that card until the next look at the state (2 s idle).
	m.rcState(false)
	op, wait := m.openBenchResult(r)
	cmds := []tea.Cmd{m.printBenchCardWith(r, op)}
	if !r.StoppedByYou() {
		cmds = append(cmds, m.alert("Bench ended · "+m.folderName(), r.Name+": "+outcomeWords(r)))
	}
	if wait != nil {
		cmds = append(cmds, wait)
	}
	return tea.Batch(cmds...)
}

// ---- trying what a bench made --------------------------------------------------------

// openTarget opens a page, an address or a folder for the user, and
// canOpenHere says whether anything opens here at all (tests set their
// own).
var (
	openTarget  = bench.Open
	canOpenHere = bench.CanOpen
)

// benchOpen is what the card says of trying what the run made, and of
// its report ("" leaves the row out).
type benchOpen struct{ try, report string }

// benchAppMsg is the end of the wait for the server a bench made: the
// address it answers at, or why it did not.
type benchAppMsg struct {
	r   *bench.PromptResult
	job int
	url string
	err error
}

// openBenchResult opens what a judged run made for the user to try, then
// its report in a second tab, when the setting is on and there is a
// screen to open them on; a server is started first, as a job, and opened
// once it answers. It says on the card what it did, or the paths. A run
// the user stopped, the judging included, opens nothing and starts no
// server: the card gives the report's place only.
func (m *model) openBenchResult(r *bench.PromptResult) (*benchOpen, tea.Cmd) {
	op := &benchOpen{}
	on := m.o.Settings.OpenBenchResults()
	can, why := canOpenHere()
	opening := on && can
	note := ""
	if on && !can {
		note = " (not opened: " + why + ")"
	}
	report := func() {
		switch {
		case r.Report == "":
		case opening && openTarget(r.Report) == nil:
			op.report = filepath.Base(r.Report) + ", opened in a second tab"
		default:
			op.report = filepath.Base(r.Report) + " in the folder" + note
		}
	}
	p := r.Product
	if p == nil || r.Judge == nil || r.StoppedByYou() || r.Judge.Stopped() {
		if r.Report != "" {
			op.report = filepath.Base(r.Report) + " in the folder"
		}
		return op, nil
	}
	switch p.Kind {
	case bench.ProductPage:
		page := filepath.Join(r.Dir, filepath.FromSlash(p.Path))
		if opening && openTarget(page) == nil {
			op.try = p.Path + ", opened in the browser"
		} else {
			op.try = p.Path + " in the folder" + note
		}
	case bench.ProductServer:
		if !opening {
			op.try = "start it with " + p.Command + " in the folder" + note
			break
		}
		watch := bench.PortToWatch(context.Background(), p.Port)
		it, err := m.a.StartJob(r.Dir, p.Command, "bench", bench.ServerEnv...)
		if err != nil {
			op.try = p.Command + " did not start: " + err.Error()
			break
		}
		m.bnApp = it.ID
		op.try = fmt.Sprintf("%s, started as job %d: opens in the browser once it answers; /jobs stop %d stops it", p.Command, it.ID, it.ID)
		if r.Report != "" {
			op.report = filepath.Base(r.Report) + ", opens in a second tab after it"
		}
		return op, m.waitBenchApp(r, it.ID, p.Port, watch)
	default:
		run := strings.TrimSpace(r.Judge.Run)
		if run == "" {
			run = p.Command
		}
		if opening && openTarget(r.Dir) == nil {
			op.try = "the folder, opened in the file manager"
			if run != "" {
				op.try += " · run it with " + run
			}
		} else if run != "" {
			op.try = "run it with " + run + " in the folder"
		}
	}
	report()
	return op, nil
}

// waitBenchApp waits in the background for the bench's server, job, to
// answer: at the address it prints, or at watch, the port its code names
// (named) when nothing else listened there before it started.
func (m *model) waitBenchApp(r *bench.PromptResult, job, named, watch int) tea.Cmd {
	a := m.a
	return func() tea.Msg {
		get := func() (tools.BackgroundItem, bool) {
			for _, it := range a.Background() {
				if it.ID == job {
					return it, true
				}
			}
			return tools.BackgroundItem{}, false
		}
		url, err := bench.WaitForServer(context.Background(), get, watch, bench.ServerWait)
		return benchAppMsg{r: r, job: job, url: url, err: bench.WithTakenPort(err, named, watch)}
	}
}

// benchAppReady opens the bench's server once it answers, then the report,
// written again to open the address; one that did not answer is said, and
// one stopped meanwhile is left alone.
func (m *model) benchAppReady(msg benchAppMsg) tea.Cmd {
	if msg.job == 0 || msg.job != m.bnApp {
		return nil
	}
	r := msg.r
	if msg.err != nil {
		for _, it := range m.a.Background() {
			if it.ID == msg.job && it.StoppedBy != "" {
				return nil
			}
		}
		setBenchURL(r, "") // the report says how to start it, not an address
		if r.Report != "" {
			openTarget(r.Report)
		}
		return m.say(fmt.Sprintf("Bench: %s (job %d) did not answer: %v. The report is open in the browser; /jobs shows the job's output.", r.Product.Command, msg.job, msg.err), "warn")
	}
	setBenchURL(r, msg.url)
	openTarget(msg.url)
	if r.Report != "" {
		openTarget(r.Report)
	}
	return m.say(fmt.Sprintf("Bench: %s answers at %s, open in the browser with its report in a second tab. /jobs stop %d stops it.", r.Name, msg.url, msg.job), "ok")
}

// setBenchURL keeps the address the run's server answers at ("" when it
// did not) on the run, in its history line, so /bench rate writes the
// report with it later, and in its report, written again.
func setBenchURL(r *bench.PromptResult, url string) {
	r.Product.URL = url
	if r.Dir != "" {
		bench.UpdateRun(benchHome(), r.Dir, func(h *bench.PromptResult) {
			if h.Product != nil {
				h.Product.URL = url
			}
		})
	}
	if r.Report != "" {
		bench.WriteReport(r)
	}
}

// stopBenchApp stops the server the last bench made, if it still runs.
func (m *model) stopBenchApp() {
	if m.bnApp == 0 {
		return
	}
	for _, it := range m.a.Background() {
		if it.ID == m.bnApp && it.Running {
			m.a.StopBackground(it.ID)
		}
	}
	m.bnApp = 0
}

// ---- the user's own score ------------------------------------------------------------

// benchRateUsage says how /bench rate is used.
const benchRateUsage = "Rate the last bench run from 1 to 10, with a note if you like: /bench rate 7 clean design, slow to load. Your score shows beside Kyro's on its card, in its report and when later runs of the test are compared. A prompt that starts with rate runs from a test file in .kyro/bench/."

// parseRate reads /bench rate: rate says the words are a rating, n is
// the score (0 when the word after rate is not a whole number from 1 to
// 10, so the use is said) and note what follows it.
func parseRate(args string) (n int, note string, rate bool) {
	f := strings.Fields(args)
	if len(f) == 0 || !strings.EqualFold(f[0], "rate") {
		return 0, "", false
	}
	if len(f) == 1 {
		return 0, "", true
	}
	v, err := strconv.Atoi(strings.TrimSuffix(f[1], "/10"))
	if err != nil || v < 1 || v > 10 {
		return 0, "", true
	}
	_, rest, _ := strings.Cut(strings.TrimSpace(args), f[1])
	return v, strings.TrimSpace(rest), true
}

// rateBench keeps the user's score on the last bench run that ended: this
// window's, else the latest in the history.
func (m *model) rateBench(n int, note string) tea.Cmd {
	dir := ""
	if m.bnLast != nil {
		dir = m.bnLast.Dir
	}
	r, err := bench.RateRun(benchHome(), dir, n, note)
	if err != nil {
		return m.say("Not rated: "+err.Error()+".", "warn")
	}
	if m.bnLast != nil && m.bnLast.Dir == r.Dir {
		m.bnLast.Rating = r.Rating // its card shows both scores from now on
		m.dirty()
	}
	what := "Kept in the history"
	if r.Report != "" {
		what += " and in " + filepath.Base(r.Report)
	}
	return m.say(fmt.Sprintf("Rated %s: %s. %s.", r.Name, bench.BothScores(r), what), "ok")
}

// benchLine is the bench in one line, for /jobs: "bench · Landing page ·
// 2m 13s · now: write_file index.html".
func benchLine(s bench.LiveState) string {
	line := "bench · " + s.Test.Name + " · "
	if s.Running() {
		line += span(time.Since(s.Started))
		if now := benchDoing(s); now != "" {
			line += " · now: " + now
		}
		return line
	}
	return line + outcomeWords(s.Result) + " after " + span(s.Ended.Sub(s.Started))
}

// benchDoing is what the bench is doing: its call now, what Kyro does
// before or after the work, or thinking.
func benchDoing(s bench.LiveState) string {
	switch {
	case s.Activity != "":
		return s.Activity
	case s.Stage != "":
		return s.Stage
	case s.Running():
		return "thinking"
	}
	return ""
}

// benchMark is the bench's state as a mark: working, or how it ended.
func benchMark(s bench.LiveState, frame int) string {
	if s.Running() {
		return sAccent.Render(spinnerFrames[frame%len(spinnerFrames)])
	}
	if s.Result == nil {
		return sOK.Render(glyphOK)
	}
	switch s.Result.Outcome {
	case bench.Finished:
		return sOK.Render(glyphOK)
	case bench.Stopped:
		return sWarn.Render("■")
	}
	return sBad.Render(glyphFail)
}

// outcomeWords is how a run ended, in a few words: "finished", "stopped:
// you stopped it", "failed: the server did not answer".
func outcomeWords(r *bench.PromptResult) string {
	if r == nil {
		return "ended"
	}
	if r.Reason == "" {
		return r.Outcome
	}
	return r.Outcome + ": " + r.Reason
}

// ---- the result card ----------------------------------------------------------------

// printBenchCard prints a run's result card into the conversation. In the
// full window, a card taller than the middle shows from its title while
// it is the last thing there, so the test and how it ended are in sight
// when it lands.
func (m *model) printBenchCard(r *bench.PromptResult) tea.Cmd { return m.printBenchCardWith(r, nil) }

// printBenchCardWith is printBenchCard with what was opened.
func (m *model) printBenchCardWith(r *bench.PromptResult, op *benchOpen) tea.Cmd {
	id := m.fv.keep.id + 1
	m.fv.keep = keepTop{id: id, on: true}
	return m.emit(func(w int) string {
		card := renderBenchCardWith(r, op, w, m.benchCardRoom())
		if m.cv.drawing && m.fv.keep.id == id {
			m.fv.keep.pass, m.fv.keep.line, m.fv.keep.rows = m.cv.pass, m.cv.drawAt, strings.Count(card, "\n")+1
		}
		return card
	})
}

// benchCardRoom is how many rows of the conversation are in sight: the
// middle's in the full window, as last drawn; the window's less the input
// area's on the classic screen.
func (m *model) benchCardRoom() int {
	if m.full {
		return m.fv.shown
	}
	return m.height - lipgloss.Height(strings.TrimRight(m.bottomArea(), "\n"))
}

// renderBenchCard is a run's result, boxed, w wide at most. A card taller
// than room rows (0: no limit) leaves out the prompt: the name stands for
// the test, and the work view and the history keep the prompt.
func renderBenchCard(r *bench.PromptResult, w, room int) string {
	return renderBenchCardWith(r, nil, w, room)
}

// renderBenchCardWith is renderBenchCard with what was opened (nil: the
// report's path alone).
func renderBenchCardWith(r *bench.PromptResult, op *benchOpen, w, room int) string {
	if op == nil {
		op = &benchOpen{}
		if r.Report != "" {
			op.report = filepath.Base(r.Report) + " in the folder"
		}
	}
	card := benchCard(r, op, w, true)
	if room > 0 && lipgloss.Height(card) > room {
		card = benchCard(r, op, w, false)
	}
	return card
}

// benchCard is the result card, whole or, short, without the prompt and
// the blank row under it.
func benchCard(r *bench.PromptResult, op *benchOpen, w int, whole bool) string {
	cw := min(max(w-2, 40), 100)
	inner := cw - 4 // the border and a space of padding either side
	const labelW = 12
	var b strings.Builder
	mark, word := sOK.Render(glyphOK), sOK.Bold(true).Render("Finished")
	switch r.Outcome {
	case bench.Stopped:
		mark, word = sWarn.Render("■"), sWarn.Bold(true).Render("Stopped")
	case bench.Failed:
		mark, word = sBad.Render(glyphFail), sBad.Bold(true).Render("Failed")
	}
	name, category, prompt := r.Name, r.Category, strings.TrimSpace(r.Prompt)
	withPrompt := whole && prompt != name // else the title says it whole
	if withPrompt && r.Typed() && category != "" {
		// A typed prompt's name is the prompt cut short: the title says
		// what kind of test it is, and the prompt follows whole.
		name, category = category, ""
	}
	// How it ended always shows: the category goes first, then the name
	// is cut, to leave it room.
	right := mark + " " + word
	room := inner - cellWidth(right) - 2
	title := sAccent.Bold(true).Render("BENCH") + "  " + sWhite.Bold(true).Render(name)
	if category != "" && cellWidth(title)+cellWidth(" · "+category) <= room {
		title += sDim.Render(" · " + category)
	}
	b.WriteString(spread(fit(title, room), right, inner) + "\n")
	if withPrompt {
		for _, l := range wrapLine(prompt, inner) {
			b.WriteString(sDim.Render(l) + "\n")
		}
	}
	if whole {
		b.WriteString("\n")
	}
	row := func(label, value string) {
		lead := sDim.Render(fmt.Sprintf("%-*s", labelW, label))
		for i, l := range wrapLine(value, inner-labelW) {
			if i > 0 {
				lead = strings.Repeat(" ", labelW)
			}
			b.WriteString(lead + sWhite.Render(l) + "\n")
		}
	}
	if r.Outcome != bench.Finished {
		row("Outcome", capitalise(outcomeWords(r)))
	}
	if j := r.Judge; j != nil {
		switch {
		case r.Score != nil:
			row("Score", bench.ScoreWords(r))
		case j.Error != "":
			row("Score", "not judged: "+j.Error)
		}
	}
	took := span(time.Duration(r.AgentMS) * time.Millisecond)
	if r.CheckMS >= 1000 {
		took += " · the checks " + span(time.Duration(r.CheckMS)*time.Millisecond)
	}
	if j := r.Judge; j != nil && j.MS > 0 {
		took += " · " + bench.JudgeTime(j, span(time.Duration(j.MS)*time.Millisecond))
	}
	row("Time", took)
	model := r.Model
	switch r.Effort {
	case "":
	case "none":
		model += " · no reasoning"
	default:
		model += " · " + r.Effort + " reasoning"
	}
	row("Model", model+" · Auto")
	row("Calls", plural(r.ModelCalls, "model call")+" · "+plural(r.ToolCalls, "tool call"))
	tokens := kTokens(r.PromptTokens) + " read"
	if r.CachedTokens > 0 {
		tokens += " (" + kTokens(r.CachedTokens) + " from the cache)"
	}
	row("Tokens", tokens+" · "+kTokens(r.CompletionTokens)+" written")
	row("Questions", countOrNone(r.Questions, "answered with a default", "answered with a default"))
	row("Refused", countOrNone(r.Refused, "action that needed approval", "actions that needed approval"))
	row("Tool errors", countOrNone(r.ToolErrors, "", ""))
	row("Files", filesWords(r))
	row("Folder", tildify(r.Dir))
	row("Checks", checksWords(r))
	if op != nil && op.try != "" {
		row("Try it", op.try)
	}
	if op != nil && op.report != "" {
		row("Report", op.report)
	}
	row("Last run", lastRunWords(r))
	return boxLook{border: cLine, width: cw - 2, padX: 1, margin: 1}.draw(strings.TrimRight(b.String(), "\n"))
}

// lastLineOf is the last line of s that says something.
func lastLineOf(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(untab(ansi.Strip(lines[len(lines)-1])))
}

func capitalise(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// countOrNone is "none", or n and what of it.
func countOrNone(n int, one, many string) string {
	if n == 0 {
		return "none"
	}
	what := many
	if n == 1 {
		what = one
	}
	return strings.TrimSpace(fmt.Sprintf("%d %s", n, what))
}

// filesWords is how many files the run made (or, in a copy of the
// project, made or changed) and the first of them.
func filesWords(r *bench.PromptResult) string {
	verb := "made"
	if r.FromProject {
		verb = "made or changed"
	}
	if r.FileCount == 0 {
		s := "none " + verb
		if r.Removed > 0 {
			s += fmt.Sprintf(" · %d deleted", r.Removed)
		}
		return s
	}
	names := r.Files
	if len(names) > 4 {
		names = names[:4]
	}
	s := fmt.Sprintf("%d %s: %s", r.FileCount, verb, strings.Join(names, ", "))
	if r.FileCount > len(names) {
		s += fmt.Sprintf(" and %d more", r.FileCount-len(names))
	}
	if r.Removed > 0 {
		s += fmt.Sprintf(" · %d deleted", r.Removed)
	}
	return s
}

// checksWords is what the folder's checks came to, or why they did not
// run.
func checksWords(r *bench.PromptResult) string {
	switch {
	case len(r.Checks) > 0:
	case r.ChecksStopped:
		return "stopped while they ran"
	case r.ChecksRun:
		return "none found: no tests or build Kyro can run in the folder"
	case r.Outcome == bench.Stopped:
		return "not run, as the run was stopped"
	case r.Outcome == bench.Failed && r.AgentMS == 0:
		return "not run, as the run failed before the work started"
	case r.Outcome == bench.Failed:
		return "not run, as the run failed"
	default:
		return "not run"
	}
	passed := 0
	var parts []string
	for _, c := range r.Checks {
		if c.OK {
			passed++
			parts = append(parts, glyphOK+" "+c.Command)
		} else if why := lastLineOf(c.Tail); why != "" {
			parts = append(parts, glyphFail+" "+c.Command+" ("+truncate(why, 60)+")")
		} else {
			parts = append(parts, glyphFail+" "+c.Command)
		}
	}
	head := fmt.Sprintf("%d of %d passed", passed, len(r.Checks))
	if passed == len(r.Checks) {
		head = "all passed"
		if len(r.Checks) == 1 {
			head = "passed"
		}
	}
	return head + ": " + strings.Join(parts, " · ")
}

// lastRunWords sets the run against the last one of the same test: time
// and tokens, and how that one ended when it did not finish. A test on a
// copy of a project is set against its last run on that project only, so
// with none there it may still have run on another.
func lastRunWords(r *bench.PromptResult) string {
	p := r.Previous
	if p == nil {
		return "none: " + bench.FirstRunWords(r)
	}
	s := span(time.Duration(p.AgentMS)*time.Millisecond) + ", " + kTokens(p.Tokens()) + " tokens"
	if p.Outcome != bench.Finished {
		s += ", " + p.Outcome
	}
	if both := bench.BothScores(p); both != "" {
		s += " (" + both + ")"
	}
	d := time.Duration(r.AgentMS-p.AgentMS) * time.Millisecond
	var diff []string
	switch {
	case d.Abs() < time.Second:
		diff = append(diff, "the same time")
	case d < 0:
		diff = append(diff, span(-d)+" faster")
	default:
		diff = append(diff, span(d)+" slower")
	}
	switch t := r.Tokens() - p.Tokens(); {
	case t == 0:
		diff = append(diff, "the same tokens")
	case t < 0:
		diff = append(diff, kTokens(-t)+" fewer tokens")
	default:
		diff = append(diff, kTokens(t)+" more tokens")
	}
	return s + " · now " + strings.Join(diff, " and ")
}

// benchAge is how long the bench has run, or ran.
func benchAge(s bench.LiveState) time.Duration {
	if s.Running() {
		return time.Since(s.Started)
	}
	return s.Ended.Sub(s.Started)
}

// benchNowLine is the second line of the bench in the running lists: what
// it is doing, or how it ended.
func benchNowLine(s bench.LiveState) string {
	if !s.Running() {
		return outcomeWords(s.Result)
	}
	return untab(ansi.Strip(tools.TerminalText(headLine(benchDoing(s)))))
}

// benchRunningWords is the bench's state in the work view while it runs.
const benchRunningWords = "running · Auto, with no one to answer: a question gets the sensible default"

// benchDetail is the bench in the work view: the test, its prompt and
// folder, every step it has taken as it goes, and once it ends what it
// came to.
func (m *model) benchDetail(s bench.LiveState, w int) []string {
	head := sAccent.Bold(true).Render("BENCH") + "  " + sWhite.Bold(true).Render(s.Test.Name)
	if s.Test.Category != "" {
		head += sDim.Render("  · " + s.Test.Category)
	}
	stats := sDim.Render(fmt.Sprintf("%s · %s tokens · %s", plural(s.ToolCalls, "tool call"), kTokens(int(s.Tokens)), span(benchAge(s))))
	out := []string{""}
	if cellWidth(head)+2+cellWidth(stats) <= w {
		out = append(out, spread(head, stats, w))
	} else {
		out = append(out, fit(head, w), stats)
	}
	if s.Running() {
		for i, l := range strings.Split(wrap(benchRunningWords, w-2), "\n") {
			if rest, ok := strings.CutPrefix(l, "running"); ok && i == 0 {
				l = sLight.Render("running") + sDim.Render(rest)
			} else {
				l = sDim.Render(l)
			}
			out = append(out, l)
		}
	} else {
		out = append(out, benchMark(s, m.frame)+" "+sWhite.Render(truncate(capitalise(outcomeWords(s.Result)), w-2)))
	}
	out = append(out, "", caps("the prompt"))
	for i, l := range strings.Split(wrap(s.Test.Prompt, w-2), "\n") {
		if i == 6 {
			out = append(out, sFaint.Render("…"))
			break
		}
		out = append(out, sDim.Render(l))
	}
	where := "folder"
	if s.Test.FromProject {
		where = "folder · a copy of the project"
	}
	out = append(out, "", caps(where))
	dir := s.Dir
	if dir == "" {
		dir = "being made"
	}
	for _, l := range cutCells(untab(tildify(dir)), max(w-2, 8), max(w-2, 8), false) {
		out = append(out, sFaint.Render(l))
	}
	var steps []bench.LiveStep
	if m.bn != nil && m.bn.live.Brief().Started.Equal(s.Started) {
		steps = m.bn.live.Now().Steps
	}
	if len(steps) > 0 || s.Running() {
		out = append(out, "", caps("what it has done"))
	}
	for _, st := range steps {
		icon, col := toolLook(st.Tool)
		if st.IsError {
			icon, col = glyphFail, cBad
		}
		style := lipgloss.NewStyle().Foreground(col)
		who := ""
		if st.Sub != "" {
			who = sDim.Render(st.Sub + " · ")
		}
		line := style.Render(icon) + " " + who + style.Bold(true).Render(fmt.Sprintf("%-8s", label(st.Tool))) + " " + truncate(untab(headLine(st.Summary)), max(w/2, 10))
		if d := agent.AfterPath(st.Tool, untab(st.Summary), untab(st.Display)); d != "" {
			line += sDim.Render(" · " + headLine(d))
		}
		out = append(out, fit(line, w))
	}
	if s.Running() {
		what := benchDoing(s)
		if what == "thinking" {
			what = "thinking…"
		}
		out = append(out, sAccent.Render(spinnerFrames[m.frame%len(spinnerFrames)])+" "+sLight.Render(truncate(headLine(what), w-4)))
	}
	if r := s.Result; r != nil {
		out = append(out, "", caps("what it came to"))
		rows := [][2]string{{"Files", filesWords(r)}, {"Checks", checksWords(r)}, {"Last run", lastRunWords(r)}}
		if r.Score != nil {
			rows = append([][2]string{{"Score", bench.ScoreWords(r)}}, rows...)
		}
		for _, kv := range rows {
			lead := sDim.Render(fmt.Sprintf("%-10s", kv[0]))
			for i, l := range wrapLine(kv[1], max(w-10, 10)) {
				if i > 0 {
					lead = strings.Repeat(" ", 10)
				}
				out = append(out, lead+sWhite.Render(l))
			}
		}
	}
	return out
}

// endBench stops a bench still running when Kyro closes, and gives it a
// few seconds to stop its commands and keep its line in the history.
func (m *model) endBench() {
	if !m.benchRunning() {
		return
	}
	m.bn.cancel()
	for i := 0; i < 50 && m.benchRunning(); i++ {
		time.Sleep(100 * time.Millisecond)
	}
}
