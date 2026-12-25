package agent

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Guidance: short notes Kyro gives the model when it sees a situation where
// models often go wrong: the same failing call again, searches that find
// nothing, a placeholder written into a file, a test changed right after it
// failed, a long task without a task list, the request drifting out of
// sight. The user's own guides (.kyro/guides) fire the same way.
//
// Each note states what Kyro saw and one thing to do, fires once, and is
// kept rare: at most two in one step and eight in one turn. A note goes at
// the end of the latest tool result, never as a new user message in the
// middle of a turn, for every model alike: a chat template may drop the
// turn's earlier reasoning after a user message, and the server's prompt
// cache would be lost from there. Notes for the start of a turn ride on the
// user's message; notes for the end of one (the model is about to finish)
// are a message of their own, as the done gate's is.

const (
	maxNotesPerStep = 2
	maxNotesPerTurn = 8
	restateFirst    = 25 // tool calls before the request is repeated
	restateEvery    = 40
	staleTodoCalls  = 12
)

// builtinGuides are Kyro's own guides. They are part of Kyro: not a
// setting, and neither changed nor turned off by users or projects.
var builtinGuides = []struct{ ID, What string }{
	{"repeat-failure", "the same call failed twice with the same result"},
	{"same-call", "the same call made 3 times with the same result"},
	{"empty-search", "two searches in a row found nothing"},
	{"edit-misses", "two edits of one file could not find their text"},
	{"placeholder", "a placeholder line such as \"// ... existing code ...\" was written into a file"},
	{"large-removal", "a write removed much of an existing file"},
	{"test-change", "a test file was changed right after the tests failed"},
	{"verify-fails", "verify failed 3 times in one task"},
	{"task-list-update", "the task list not updated for a while"},
	{"task-list-open", "about to finish with items of the task list not done"},
	{"announced", "about to finish right after saying what it would do next"},
	{"request", "the user's request repeated, word for word, in a long task"},
	{"correction", "the user says an earlier change did not work"},
	{"git-skill", "git work asked for, or done, without the git skill"},
}

type guideNote struct {
	id      string // the guide; with a key after ":" when it can fire once per thing
	label   string // what the screen shows
	text    string
	session bool // once in the session, not once a turn
}

type callRec struct {
	key    string // the tool and its arguments
	failed bool
	result uint64 // hash of what it returned
}

// guidance is one agent's guidance state.
type guidance struct {
	mu sync.Mutex

	request   string
	calls     []callRec
	turnFired map[string]bool
	sessFired map[string]bool
	pending   []guideNote
	given     int // notes given this turn

	edited      map[string]bool // files written or edited this turn
	sinceTodo   int             // tool calls since the task list last changed
	testFailed  bool            // a test run failed, and none passed since
	emptyRun    int             // searches in a row that found nothing
	verifyFails int
	editMisses  map[string]int
	nextRestate int
}

// guidesOn reports whether notes are given: always, but for the bench's
// comparison runs.
func (a *Agent) guidesOn(string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return !a.cfg.GuidesOff
}

// BuiltinGuideCount is how many situations Kyro's own guidance covers.
func BuiltinGuideCount() int { return len(builtinGuides) }

func (a *Agent) userGuides() []ext.Guide {
	if a.cfg.Ext == nil || a.cfg.Ext.Guides == nil || a.sub != "" {
		return nil
	}
	return a.cfg.Ext.Guides.List()
}

// guideTurnStart begins a turn's guidance and returns what goes with the
// user's message: the user's guides for it, the correction note and the
// user_prompt hooks' output ("" when nothing). text is what the model is
// sent; typed is what the user typed (for a command, "/plan add …"), and
// only the user's own words choose a note: a command's built-in steps that
// mention commits are not a request for git work.
func (a *Agent) guideTurnStart(ctxHook func() string, text, typed string, earlierTurns int) string {
	if typed == "" {
		typed = text
	}
	g := &a.guide
	g.mu.Lock()
	g.request = strings.TrimSpace(text)
	g.calls, g.pending, g.given = nil, nil, 0
	g.turnFired = map[string]bool{}
	if g.sessFired == nil {
		g.sessFired = map[string]bool{}
	}
	g.edited, g.editMisses = map[string]bool{}, map[string]int{}
	g.sinceTodo, g.testFailed, g.emptyRun, g.verifyFails = 0, false, 0, 0
	g.nextRestate = restateFirst
	g.mu.Unlock()

	var notes []string
	if a.sub == "" && earlierTurns > 0 && correction.MatchString(typed) && a.guidesOn("correction") {
		a.fire(guideNote{id: "correction", label: "the user says it did not work",
			text: "If the user is saying an earlier change did not work, reproduce the problem and find out why before changing more code."})
	}
	if a.sub == "" && gitWork.MatchString(typed) && !a.gitSkillLoaded() && a.hasSkill("git") {
		a.fire(guideNote{id: "git-skill", label: "git work: the git skill",
			text: "This asks for git work. Load the git skill (skill tool, name git) before you commit, push or open a pull request, and follow it."})
	}
	for _, ug := range a.userGuides() {
		if ug.When == "prompt" && ug.Matches(typed) {
			a.fireUser(ug, "")
		}
	}
	for _, n := range a.takeNotes(maxNotesPerTurn) {
		notes = append(notes, n.text)
	}
	if ctxHook != nil {
		if s := strings.TrimSpace(ctxHook()); s != "" {
			notes = append(notes, "Context from the user's user_prompt hook:\n"+s)
		}
	}
	if len(notes) == 0 {
		return ""
	}
	return noteBlock(notes)
}

// correction matches a user saying an earlier attempt did not work.
var correction = regexp.MustCompile(`(?i)\b(still (not|doesn['’]?t|isn['’]?t|broken|fails?|failing|happens?|the same|wrong)|(doesn['’]?t|does not|didn['’]?t|did not|isn['’]?t|is not|not) (work|working|fixed|fix it|solved?)|same (error|problem|issue|bug)|you (broke|missed|forgot)|not what i asked|that['’]?s (wrong|not right)|it['’]?s (wrong|broken))\b`)

// guideAfterTool looks at one finished tool call; started is a workflow
// that call started.
func (a *Agent) guideAfterTool(name string, args map[string]any, res tools.Result, started bool) {
	g := &a.guide
	key := name + ":" + canonical(args)
	h := fnv.New64a()
	h.Write([]byte(res.Content))
	rec := callRec{key: key, failed: res.IsError, result: h.Sum64()}

	g.mu.Lock()
	same := 0
	for _, c := range g.calls {
		if c.key == rec.key && c.failed == rec.failed && c.result == rec.result {
			same++
		}
	}
	g.calls = append(g.calls, rec)
	g.mu.Unlock()
	short := shortKey(name, args)

	// The same call again, with the same result.
	switch {
	case res.IsError && same == 1 && name != "verify" && name != "jobs":
		what := "call"
		if name == "run_shell_command" {
			what = "command"
		}
		text := fmt.Sprintf("This exact %s (%s) has now failed twice with the same result. Running it again unchanged will fail the same way: read the error, check what it assumes (paths, names, versions, the working folder) and change the approach.", what, short)
		if name == "run_shell_command" {
			text += " If you are waiting for something to start, check its log or status instead of re-running."
		}
		a.fire(guideNote{id: "repeat-failure:" + key, label: "the same " + what + " failed twice", text: text})
	case !res.IsError && same == 2 && repeatable[name]:
		a.fire(guideNote{id: "same-call:" + key, label: "the same call 3 times",
			text: fmt.Sprintf("You have made this same call (%s) 3 times in this task and got the same result each time. Use what it returned; if you need something different, change the call.", short)})
	}
	if a.sub != "" {
		if name == "grep_search" || name == "glob" {
			a.emptySearch(res)
		}
		return
	}

	path := ""
	if p, ok := args["file_path"].(string); ok && p != "" {
		path = tools.Resolve(a.cfg.Root, p)
	}
	rel := relPath(a.cfg.Root, path)
	switch name {
	case "skill":
		if fmt.Sprint(args["name"]) == "git" {
			g.mu.Lock()
			g.sessFired["git:loaded"] = true
			g.mu.Unlock()
		}
	case "grep_search", "glob":
		a.emptySearch(res)
	case "todo_write":
		g.mu.Lock()
		g.sinceTodo = 0
		g.mu.Unlock()
	case "edit":
		if res.IsError && strings.Contains(res.Content, "old_string was not found") {
			g.mu.Lock()
			g.editMisses[path]++
			n := g.editMisses[path]
			g.mu.Unlock()
			if n >= 2 && same == 0 { // an identical miss is repeat-failure's
				a.fire(guideNote{id: "edit-misses:" + path, label: "two edits missed their text",
					text: fmt.Sprintf("Two edits of %s could not find their text. Read the part of the file you are changing again and copy old_string exactly from it.", rel)})
			}
		}
	case "verify":
		if res.IsError {
			g.mu.Lock()
			g.verifyFails++
			g.testFailed = true
			n := g.verifyFails
			g.mu.Unlock()
			if n == 3 {
				a.fire(guideNote{id: "verify-fails", label: "verify failed 3 times",
					text: "verify has failed 3 times in this task. Look at the failures as a whole before the next change: is it the same failure each time? Fix its cause rather than the symptom. If a check cannot pass for a reason outside this task, say so in your reply instead of forcing it."})
			}
		} else {
			g.mu.Lock()
			g.testFailed = false
			g.mu.Unlock()
		}
	case "run_shell_command":
		cmd, _ := args["command"].(string)
		if testCommand.MatchString(cmd) {
			g.mu.Lock()
			g.testFailed = res.IsError
			g.mu.Unlock()
		}
		if gitCommand.MatchString(cmd) && !a.gitSkillLoaded() && a.hasSkill("git") {
			a.fire(guideNote{id: "git-skill", label: "git work: the git skill",
				text: "You are committing or pushing without the git skill. Load it now (skill tool, name git), check what was done against it, and follow it from here."})
		}
	}
	if a.state.TodosOpen() && name != "todo_write" {
		g.mu.Lock()
		g.sinceTodo++
		g.mu.Unlock()
	}

	// What was written into a file.
	if ch := res.Change; ch != nil && !res.IsError {
		g.mu.Lock()
		editedBefore := g.edited[ch.Path]
		g.edited[ch.Path] = true
		failed := g.testFailed
		g.mu.Unlock()
		crel := relPath(a.cfg.Root, ch.Path)
		if line := newPlaceholder(ch.Old, ch.New); line != "" {
			a.fire(guideNote{id: "placeholder:" + ch.Path, label: "a placeholder was written into " + crel,
				text: fmt.Sprintf("What you wrote to %s contains a placeholder line (%q). Files are saved exactly as written, so that line is now in the file instead of the real code. Replace it with the full code; read the file to check.", crel, line)})
		}
		if name == "write_file" && ch.Old != nil {
			oldLines := len(strings.Split(strings.TrimSuffix(string(ch.Old), "\n"), "\n"))
			if _, del := tools.DiffCounts(ch.Old, ch.New); del >= 30 && del*10 >= oldLines*4 {
				a.fire(guideNote{id: "large-removal:" + ch.Path, label: "a write removed much of " + crel,
					text: fmt.Sprintf("This write removed %d of the %d lines of %s. If that was not meant (for example the file was cut short), read it and put back what is missing. For a small change to a large file, the edit tool is safer.", del, oldLines, crel)})
			}
		}
		// A test that was there before the task, changed right after the
		// tests failed; tests the model is writing in this task are its own.
		if failed && ch.Old != nil && !editedBefore && testFile.MatchString(filepath.ToSlash(crel)) {
			a.fire(guideNote{id: "test-change", label: "a test changed after it failed",
				text: fmt.Sprintf("You changed the test file %s right after the tests failed. If the code under test is wrong, fix the code and keep the test as it is; change a test only when the test itself is wrong, and say why in your reply.", crel)})
		}
	}

	// The user's guides.
	for _, ug := range a.userGuides() {
		switch {
		case ug.When == "files" && rel != "" && (name == "read_file" || name == "edit" || name == "write_file") && pathMatches(ug.Paths, rel):
			a.fireUser(ug, rel)
		case ug.When == "command" && name == "run_shell_command" && ug.Matches(fmt.Sprint(args["command"])):
			a.fireUser(ug, "")
		case ug.When == "failure" && res.IsError && ug.Matches(res.Content):
			a.fireUser(ug, "")
		case ug.When == "phase" && name == "workflow" && !res.IsError:
			phase := ""
			switch fmt.Sprint(args["action"]) {
			case "start":
				if started {
					phase = "build" // a workflow starts at build, from its approved plan
				}
			case "advance":
				// The phase reached: advance may leave it out when only
				// one phase can come next.
				if p, ok := args["phase"].(string); ok {
					phase = p
				}
				if _, wf := a.state.Snapshot(); wf != nil {
					phase = wf.Phase
				}
			}
			if phase != "" && ug.Matches(phase) {
				a.fireUser(ug, "")
			}
		}
	}
}

// emptySearch counts searches in a row that found nothing.
func (a *Agent) emptySearch(res tools.Result) {
	g := &a.guide
	empty := !res.IsError && (strings.HasPrefix(res.Content, "No matches for") || strings.HasPrefix(res.Content, "No files match"))
	g.mu.Lock()
	if empty {
		g.emptyRun++
	} else if !res.IsError {
		g.emptyRun = 0
	}
	n := g.emptyRun
	g.mu.Unlock()
	if n == 2 {
		a.fire(guideNote{id: "empty-search", label: "two searches found nothing",
			text: "Your last 2 searches found nothing. Before deciding it is not there: try a shorter or looser pattern, other spellings and cases (parseConfig, parse_config, ParseConfig), a wider folder, or list the folder to see what exists."})
	}
}

// guideAfterStep adds the notes about the task as a whole and returns the
// notes to give now, as one block ("" when none).
func (a *Agent) guideAfterStep(readOnly bool) string {
	g := &a.guide
	if a.sub == "" && !readOnly {
		// No note suggests a task list: measured on the bench, it cost
		// steps on tasks the model was finishing anyway.
		todos, _ := a.state.Snapshot()
		g.mu.Lock()
		calls, since := len(g.calls), g.sinceTodo
		restate := g.request != "" && calls >= g.nextRestate
		if restate {
			g.nextRestate = calls + restateEvery
		}
		request := g.request
		g.mu.Unlock()
		if since >= staleTodoCalls {
			// An item held for proof was ticked already: Kyro said what it
			// needs, and a tick before that proof is refused again. One whose
			// files are not proven yet would be held if ticked now: the
			// list is as it should be until the proof.
			for _, t := range todos {
				if t.Status == "in_progress" && !a.state.WaitsForProof(t) {
					a.fire(guideNote{id: "task-list-update:" + t.Content, label: "the task list is out of date",
						text: fmt.Sprintf("Your task list has not changed in the last %d tool calls and %q is still in progress. Update it as you go: mark an item completed once verify has passed after its change, and start the next.", since, t.Content)})
					break
				}
			}
		}
		if restate {
			a.fireAgain(guideNote{id: "request", label: "the request, repeated",
				text: fmt.Sprintf("This task has taken %d tool calls. The user's request, word for word:\n%s\nBefore you finish, check that every part of it is done.", calls, quoteRequest(request))})
		}
	}
	notes := a.takeNotes(maxNotesPerStep)
	if len(notes) == 0 {
		return ""
	}
	var texts []string
	for _, n := range notes {
		texts = append(texts, n.text)
	}
	return noteBlock(texts)
}

// announced is a last sentence that starts work it then does not do: "Let
// me check the files", "I'll start by exploring the project".
var announced = regexp.MustCompile(`(?i)^(?:ok(?:ay)?[,.]?\s+|now[,]?\s+|first[,]?\s+|next[,]?\s+|so[,]?\s+)?(?:let me|let's|i'll|i will|i'm going to|i am going to)\s+(?:now\s+|first\s+|quickly\s+)?(?:start|begin|check|look|read|explore|examine|inspect|run|open|search|find|see|take a look|investigate|review|test|try|fix|update|edit|write|create|add|implement|make|build|analy[sz]e|verify|go through|dig)\b`)

var sentenceEnd = regexp.MustCompile(`[.!?…:]+\s+|\n+`)

// announcesWork reports a reply whose last sentence announces work it does
// not do: never a question, "let me know", or an offer that waits for the
// user ("say the word and I'll commit", "if you like, I'll …").
func announcesWork(reply string) bool {
	text := strings.TrimSpace(reply)
	if text == "" || strings.HasSuffix(text, "?") {
		return false
	}
	// The last sentence: split where a stop is followed by a space or a
	// line ends, never inside a name such as cli.py.
	parts := sentenceEnd.Split(text, -1)
	last := ""
	for i := len(parts) - 1; i >= 0 && last == ""; i-- {
		last = strings.TrimSpace(parts[i])
	}
	last = strings.TrimSpace(strings.TrimLeft(last, "-*•> "))
	low := strings.ToLower(last)
	for _, cond := range []string{"let me know", " if ", "if you", "when you", "once you", "say the word", "should you", "would you", "unless", "after you"} {
		if strings.Contains(" "+low, cond) {
			return false
		}
	}
	return announced.MatchString(last)
}

// guideFinish is said when the model is about to finish its turn: the task
// list items not done and the user's finish guides ("" when nothing).
func (a *Agent) guideFinish(reply string) string {
	if a.sub != "" {
		return ""
	}
	// Notes about earlier tool calls that did not fit in their step are
	// stale once the model is finishing; they never cost an extra step.
	a.guide.mu.Lock()
	a.guide.pending = nil
	a.guide.mu.Unlock()
	if strings.HasSuffix(strings.TrimSpace(reply), "?") {
		return "" // it stopped to ask the user something
	}
	if announcesWork(reply) && len(a.bg.RunningAgents()) == 0 { // with an agent at work, what comes next waits for its report
		a.fire(guideNote{id: "announced", label: "said what it would do, then stopped",
			text: "Your reply ends by saying what you will do next, but you called no tool, so nothing happened and the turn would end here. Do it now with your tools; if the task is in fact done, end with what was done instead."})
	}
	// Ticked before the proof, which came since: Kyro ticks them itself, so
	// no turn is spent on it and the reply stays the answer.
	ticked := a.tickProven()
	todos, _ := a.state.Snapshot()
	var open, held []string
	for _, t := range todos {
		if t.Status != "completed" {
			open = append(open, fmt.Sprintf("%q", t.Content))
		}
		if t.Held && t.Status != "completed" {
			held = append(held, fmt.Sprintf("%q", t.Content))
		}
	}
	if len(open) > 0 && !(len(held) == len(open) && notVerifiedSaid(reply)) { // held items, said to be unverified: the list is as it stands
		if len(open) > 5 {
			open = append(open[:5], fmt.Sprintf("and %d more", len(open)-5))
		}
		text := "Your task list still has unfinished items: " + strings.Join(open, ", ") + ". Finish them; if one is no longer needed or cannot be done, update the list and say why in your reply."
		if ticked != "" {
			text += " " + ticked
		}
		switch {
		case len(held) > 0:
			// Ticked on unproven work: an item is done once its change is
			// proven, and one that cannot be is said to be unverified.
			text += " Kyro kept " + strings.Join(held, ", ") + " in progress, as nothing proved the files changed for it: it is finished once verify passes after its change, with the screenshots a changed screen needs. If it cannot be proven here, end your reply with \"Not verified:\" and why."
		}
		a.fire(guideNote{id: "task-list-open", label: "unfinished task list items", text: text})
	}
	g := &a.guide
	g.mu.Lock()
	var changed []string
	for p := range g.edited {
		changed = append(changed, relPath(a.cfg.Root, p))
	}
	g.mu.Unlock()
	sort.Strings(changed)
	for _, ug := range a.userGuides() {
		if ug.When != "finish" {
			continue
		}
		hit := ""
		if len(ug.Paths) > 0 {
			for _, c := range changed {
				if pathMatches(ug.Paths, c) {
					hit = c
					break
				}
			}
			if hit == "" {
				continue
			}
		}
		a.fireUser(ug, hit)
	}
	notes := a.takeNotes(maxNotesPerStep)
	if len(notes) == 0 {
		return ""
	}
	var lines []string
	for _, n := range notes {
		lines = append(lines, "[Kyro] "+n.text)
	}
	return strings.Join(lines, "\n\n")
}

// tickProven marks completed the items Kyro held for proof whose work is
// proven now, as the model asked, and says so ("" when none).
func (a *Agent) tickProven() string {
	if a.sub != "" {
		return ""
	}
	done := a.state.TickProven()
	if len(done) == 0 {
		return ""
	}
	for i, d := range done {
		done[i] = fmt.Sprintf("%q", d)
	}
	a.cfg.Log.Event("todos_ticked", map[string]any{"items": len(done)})
	return "The work is proven now, so Kyro marked " + strings.Join(done, ", ") + " completed."
}

// fire queues a note unless it fired before in this turn (or session, for
// the user's guides that say so), is turned off, or the turn had enough.
func (a *Agent) fire(n guideNote) {
	if !a.guidesOn(n.id) {
		return
	}
	g := &a.guide
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.turnFired == nil {
		g.turnFired = map[string]bool{}
	}
	if g.sessFired == nil {
		g.sessFired = map[string]bool{}
	}
	if g.turnFired[n.id] || g.sessFired[n.id] {
		return
	}
	for _, p := range g.pending {
		if p.id == n.id {
			return
		}
	}
	g.pending = append(g.pending, n)
}

// fireAgain queues a note that may come back later in the turn.
func (a *Agent) fireAgain(n guideNote) {
	if !a.guidesOn(n.id) {
		return
	}
	g := &a.guide
	g.mu.Lock()
	g.pending = append(g.pending, n)
	g.mu.Unlock()
}

func (a *Agent) fireUser(ug ext.Guide, about string) {
	if !a.guidesOn("") {
		return
	}
	head := fmt.Sprintf("The user's guide %q", ug.Name)
	if about != "" {
		head += " (for " + about + ")"
	}
	a.fire(guideNote{id: "user:" + ug.Name, label: "guide " + ug.Name, text: head + ":\n" + ug.Text, session: ug.Once == "session"})
}

// takeNotes gives up to max waiting notes, within the turn's limit, marks
// them fired and tells the screen and the log.
func (a *Agent) takeNotes(limit int) []guideNote {
	g := &a.guide
	g.mu.Lock()
	limit = min(limit, maxNotesPerTurn-g.given)
	if limit <= 0 || len(g.pending) == 0 {
		g.pending = nil
		g.mu.Unlock()
		return nil
	}
	take := g.pending[:min(limit, len(g.pending))]
	g.pending = append([]guideNote(nil), g.pending[len(take):]...)
	g.given += len(take)
	for _, n := range take {
		g.turnFired[n.id] = true
		if n.session {
			g.sessFired[n.id] = true
		}
	}
	g.mu.Unlock()
	for _, n := range take {
		id, _, _ := strings.Cut(n.id, ":")
		if strings.HasPrefix(n.id, "user:") {
			id = n.id
		}
		a.ui.Event(Event{Kind: EvGuide, Text: n.label, Summary: id, Output: n.text, Sub: a.sub})
		a.cfg.Log.Event("guide", map[string]any{"id": id, "sub": a.sub})
	}
	return take
}

// GuidesGiven is how many notes the current turn has had.
func (a *Agent) GuidesGiven() int {
	a.guide.mu.Lock()
	defer a.guide.mu.Unlock()
	return a.guide.given
}

// noteBlock wraps notes for the end of a tool result or a user message.
func noteBlock(notes []string) string {
	return "\n\n" + session.NoteOpen + "\n" + strings.Join(notes, "\n\n") + "\n" + session.NoteClose
}

// addNote gives the model a note mid-turn: at the end of the latest tool
// result or user message when it has not been sent yet, else as a message
// of its own. That message is already in the session log: the note is
// recorded there too, so a resumed session sends what was sent.
func (a *Agent) addNote(text string) {
	block := noteBlock([]string{text})
	a.mu.Lock()
	if n := len(a.msgs); n > a.sentLen && n > 0 && (a.msgs[n-1].Role == "tool" || a.msgs[n-1].Role == "user") {
		if appendNote(&a.msgs[n-1], block) {
			a.mu.Unlock()
			if a.sub == "" { // only the main conversation is the session's
				a.cfg.Log.Amend(block)
			}
			return
		}
	}
	a.mu.Unlock()
	a.add(provider.Message{Role: "user", Content: text})
}

// appendNote adds a note block at the end of a message's text.
func appendNote(m *provider.Message, block string) bool { return session.AppendText(m, block) }

// ownOutput keeps a tool's output from passing for Kyro's notes: a note
// marker that starts a paragraph in it is moved in by a space, so only the
// notes Kyro adds after the output start one (see provider.NoteStart).
func ownOutput(s string) string {
	return strings.ReplaceAll(s, "\n\n"+session.NoteOpen, "\n\n "+session.NoteOpen)
}

// repeatable are the tools whose same call with the same result is a loop.
var repeatable = map[string]bool{"read_file": true, "grep_search": true, "repo_map": true, "glob": true, "list_directory": true, "web_fetch": true, "web_search": true, "lsp": true, "run_shell_command": true}

var testCommand = regexp.MustCompile(`(?i)(^|[\s;&|(])(go test|pytest|py\.test|python3? -m (pytest|unittest)|npm (run )?test|yarn( run)? test|pnpm( run)? test|bun test|deno test|jest|vitest|mocha|cargo test|cargo nextest|mvn( -q)? test|gradlew? test|dotnet test|rspec|phpunit|ctest|make (check|test)|tox|nox)\b`)

var testFile = regexp.MustCompile(`(?i)(_test\.go$|(^|/)test_[^/]*\.py$|_test\.py$|\.(test|spec)\.[cm]?[jt]sx?$|(^|/)(tests?|__tests__|spec)/)`)

// placeholderLine matches a comment standing in for code that was left
// out: "// ... existing code ...", "# rest of the file unchanged". A short
// word after an ellipsis is enough; without one the phrase must be plain.
var placeholderLine = regexp.MustCompile(`(?i)^(//+|#+|/\*+|\*|<!--|--|;+|\{/\*)\s*(` +
	`(\.\.\.|…)\s*\(?\s*(the )?(existing|rest|remaining|other|previous|unchanged|same|more|original)\b` +
	`|(\.\.\.|…)?\s*(the )?rest of (the )?(code|file|function|class|method|implementation|component|module|logic)\b` +
	`|(\.\.\.|…)?\s*(the )?(remaining|existing|other) (code|methods|functions|logic|implementation) (is |are |stays |stay |remains |remain )?(unchanged|the same|as (it was|before|is))\b` +
	`|(\.\.\.|…)?\s*(code|everything|the rest) (above|below) (stays|remains|is) (the same|unchanged)\b` +
	`|(\.\.\.|…)?\s*(keep|leave) (the )?(rest|existing code) (as is|unchanged)\b)`)

// newPlaceholder returns the first placeholder line in new that old does not
// have ("" when none).
func newPlaceholder(old, new []byte) string {
	had := map[string]bool{}
	for _, l := range strings.Split(string(old), "\n") {
		had[strings.TrimSpace(l)] = true
	}
	for _, l := range strings.Split(string(new), "\n") {
		t := strings.TrimSpace(l)
		if len(t) < 200 && placeholderLine.MatchString(t) && !had[t] {
			return t
		}
	}
	return ""
}

// quoteRequest is the user's request for a note, cut when very long.
func quoteRequest(s string) string {
	const head, tail = 1200, 300
	if len(s) > head+tail+50 {
		s = strings.TrimSpace(s[:head]) + "\n[…]\n" + strings.TrimSpace(s[len(s)-tail:])
	}
	return "«" + s + "»"
}

// canonical is a call's arguments as JSON with sorted keys.
func canonical(args map[string]any) string {
	b, err := json.Marshal(args)
	if err != nil {
		return fmt.Sprint(args)
	}
	return string(b)
}

// shortKey names a call briefly for a note.
func shortKey(name string, args map[string]any) string {
	s := Summarise(name, args)
	if len(s) > 120 {
		s = s[:117] + "…"
	}
	if s == "" {
		return name
	}
	return name + " " + s
}

func relPath(root, p string) string {
	if p == "" {
		return ""
	}
	if r, err := filepath.Rel(root, p); err == nil && !strings.HasPrefix(r, "..") {
		return filepath.ToSlash(r)
	}
	return filepath.ToSlash(p)
}

// pathMatches reports whether rel matches one of the globs; a glob without
// a slash matches the file's name in any folder.
func pathMatches(globs []string, rel string) bool {
	for _, g := range globs {
		if tools.GlobMatch(g, rel) {
			return true
		}
	}
	return false
}

// gitWork matches a request to commit, push, rebase or open a pull request:
// the verb asked for ("commit this", "fix it and push", "can you rebase",
// "git push"), not a commit only talked about ("review the last commit").
var gitWork = regexp.MustCompile(`(?i)(^|[.!?;:]\s*|\b(please|then|and|now|also|to|can you|could you|would you|just)\s+)(commit|push|rebase)\b|\bgit\s+(commit|push|rebase|tag)\b|\b(make|create|write|do)\s+a\s+commit\b|\bpull request\b|\bopen a PR\b|\b(push|publish) (it |this |them )?(to|on) github\b`)

// gitCommand matches a command that commits, pushes or opens a pull request.
var gitCommand = regexp.MustCompile(`(?i)(^|[\s;&|(])(git\s+(commit|push|tag|merge|rebase)|gh\s+(pr|release)\s+create)\b`)

func (a *Agent) gitSkillLoaded() bool {
	a.guide.mu.Lock()
	defer a.guide.mu.Unlock()
	return a.guide.sessFired["git:loaded"]
}

func (a *Agent) hasSkill(name string) bool {
	if a.cfg.Ext == nil || a.cfg.Ext.Skills == nil {
		return false
	}
	_, ok := a.cfg.Ext.Skills.Find(name)
	return ok
}
