package tools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/checklist"
)

// PlansDir is where plans are written, relative to the project.
const PlansDir = ".kyro/plans"

// IsPlanFile reports whether path (absolute) is a plan in the project.
func IsPlanFile(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	rel = filepath.ToSlash(rel)
	return strings.HasPrefix(rel, PlansDir+"/") && strings.HasSuffix(strings.ToLower(rel), ".md")
}

// Approvals records the plans the user approved, by the content of the file
// when they did: a plan changed since is not approved any more. Kyro keeps
// the record outside the project, so the model cannot approve a plan itself.
type Approvals struct {
	mu   sync.Mutex
	path string // "" keeps them in memory only
	seen map[string]string
}

// NewApprovals opens the record at path ("" for memory only).
func NewApprovals(path string) *Approvals {
	a := &Approvals{path: path, seen: map[string]string{}}
	if path != "" {
		if b, err := os.ReadFile(path); err == nil {
			json.Unmarshal(b, &a.seen)
		}
	}
	return a
}

func fileSum(path string) (string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:]), nil
}

// Approved reports whether the user approved the plan file as it is now.
// Only the user's own approval counts, under the plan's path: an entry an
// earlier version kept under another key (Kyro's own approvals in Bypass)
// never counts, so such a plan is asked about again.
func (a *Approvals) Approved(path string) bool {
	if a == nil {
		return false
	}
	sum, err := fileSum(path)
	if err != nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.seen[path] == sum
}

// legacyKey is where an earlier version kept a plan Kyro approved in the
// user's place, in Bypass. Nothing writes it any more: it is only read, to
// tell such a plan apart, since it is not an approval.
func legacyKey(path string) string { return "bypass:" + path }

// KyroOnly reports whether the plan file as it is now was approved only by
// Kyro, in an earlier version's Bypass, and not by the user: its sum
// matches the legacy entry and not the user's own. It only reads.
func (a *Approvals) KyroOnly(path string) bool {
	if a == nil {
		return false
	}
	sum, err := fileSum(path)
	if err != nil {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.seen[legacyKey(path)] == sum && a.seen[path] != sum
}

// kyroOnlyApproval is the refusal for a workflow whose plan only Kyro
// approved, in an earlier version's Bypass: that is not an approval, in any
// mode, headless included, so the workflow goes on only once the plan is
// approved through approve_plan. "" when it may go on.
func kyroOnlyApproval(env *Env, wf *Workflow) string {
	if wf == nil || wf.Phase == "done" || wf.PlanFile == "" {
		return ""
	}
	if !env.Approvals.KyroOnly(Resolve(env.Root, wf.PlanFile)) {
		return ""
	}
	return fmt.Sprintf("%s was approved only by Kyro in an earlier version, which is not an approval: call approve_plan with plan_file %s and do what its result says.", wf.PlanFile, wf.PlanFile)
}

// Record notes that the user approved the plan file as it is now.
func (a *Approvals) Record(path string) error {
	if a == nil {
		return nil
	}
	sum, err := fileSum(path)
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.seen[path] = sum
	if a.path == "" {
		return nil
	}
	b, _ := json.MarshalIndent(a.seen, "", "  ")
	os.MkdirAll(filepath.Dir(a.path), 0o700)
	return os.WriteFile(a.path, b, 0o600)
}

// nextSteps are what the user can choose once they approve a plan: build it
// with a workflow, build it now without one, or keep it for later. Which
// one is recommended is the question's Recommended mark alone, never words
// in two meanings at once.
var nextSteps = []struct{ then, option, detail, shown string }{
	{"workflow", "Build it with a workflow", "build, critique, review, fix, final checks; for bigger work", "workflow next"},
	{"now", "Build it now", "no workflow; for small work", "build now"},
	{"keep", "Keep it for later", "approved as it is; /build builds it", "kept for later"},
}

// reWorkflowWord is the user asking for a workflow in their own words.
var reWorkflowWord = regexp.MustCompile(`(?i)\bworkflows?\b`)

// defaultNext is the step after an approval where the model named none and
// nobody is asked: a workflow when the user asked for one (/build, /goal,
// an active goal, or the word in their message), else keep the plan for
// later, as a plain /plan does.
func defaultNext(env *Env) string {
	switch {
	case env.Command == "plan":
		return "keep"
	case env.Command == "build" || env.Command == "goal" || env.State.GoalActive():
		return "workflow"
	case env.UserWords != nil && reWorkflowWord.MatchString(strings.Join(env.UserWords(), "\n")):
		return "workflow"
	}
	return "keep"
}

// askApproval shows the plan file and asks the user to approve it and what
// comes next, rec marked as recommended. It returns their choice (workflow,
// now or keep; "approved" for the plan of a running workflow, which goes on
// with it), which is then recorded, or "" and their answer. Where no one
// can answer nothing is asked: the plan is approved and rec comes next, else
// the default. Under an active goal no one keeps the plan for later there:
// it is built with a workflow, and the goal goes on with it.
func askApproval(ctx context.Context, env *Env, path, note, rec string, running bool, show string) (string, string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", "", err
	}
	if show == "" {
		show = string(b)
	}
	if env.Ask == nil {
		env.Approvals.Record(path) // no one can answer
		switch {
		case running:
			return "approved", "", nil
		case rec == "keep" && env.State.GoalActive():
			return "workflow", "", nil
		case rec == "":
			return defaultNext(env), "", nil
		}
		return rec, "", nil
	}
	text := "Approve this plan (" + Rel(env.Root, path) + ")?"
	if note != "" {
		text += "\n" + note
	}
	q := Question{Header: "Plan", Show: show, Recommended: -1, Text: text, Other: "Change it", OtherDetail: "say what to change"}
	if running {
		q.Options, q.Details = []string{"Approve"}, []string{"the workflow goes on with it"}
	} else {
		for i, n := range nextSteps {
			q.Options, q.Details = append(q.Options, n.option), append(q.Details, n.detail)
			if n.then == rec {
				q.Recommended = i
			}
		}
	}
	ans, err := env.Ask(ctx, q)
	if err != nil {
		return "", "", err
	}
	choice := ""
	switch {
	case isApprove(ans) && running:
		choice = "approved"
	case isApprove(ans): // approved in the user's own words
		choice = rec
		if choice == "" {
			choice = defaultNext(env)
		}
	case !running:
		for _, n := range nextSteps {
			if strings.EqualFold(strings.TrimSpace(ans), n.option) {
				choice = n.then
			}
		}
	}
	if choice == "" {
		return "", ans, nil
	}
	if err := env.Approvals.Record(path); err != nil {
		return "", "", err
	}
	return choice, "", nil
}

// choose holds the user's answer in the plan box of rel until their next
// message: to keep it for later or build it now holds, so no workflow
// starts for it; a workflow lets it go.
func (s *State) choose(rel, next string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if next != "keep" && next != "now" {
		delete(s.chosen, rel)
		return
	}
	if s.chosen == nil {
		s.chosen = map[string]string{}
	}
	s.chosen[rel] = next
}

// choice is what the user chose for the plan rel since their last message:
// keep, now or "".
func (s *State) choice(rel string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.chosen[rel]
}

// UserWrote lets the answers given in plan boxes go: the user's new message
// can ask for something else.
func (s *State) UserWrote() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.chosen = nil
}

// nextStep says the step next for the approved plan rel and tells the
// model how to take it.
func nextStep(rel, next string) string {
	switch next {
	case "workflow":
		return "build it with a workflow. Start it now: workflow action start with plan_file " + rel + "."
	case "now":
		return "build it now, without a workflow. Make the changes it lists and nothing more, with its tests; then run verify with its checks and fix what fails until it passes."
	}
	return "keep it for later. Build nothing now, and end your reply with its path and that /build builds it."
}

// shownStep is how the screen names the step next: "workflow next",
// "build now" or "kept for later".
func shownStep(next string) string {
	for _, n := range nextSteps {
		if n.then == next {
			return n.shown
		}
	}
	return ""
}

// nowScripts is what the step to build the plan now adds for the check
// scripts the plan names that are not written yet: which they are and how
// each is written ("" when there are none, or the step is another).
func nowScripts(root, next, plan string) string {
	if next != "now" {
		return ""
	}
	if missing := missingCheckScripts(root, planChecks(plan)); len(missing) > 0 {
		return " " + scriptsFirst(missing)
	}
	return ""
}

// ---- approve_plan -------------------------------------------------------------

type ApprovePlan struct{}

func (ApprovePlan) Name() string { return "approve_plan" }
func (ApprovePlan) Description() string {
	return "Ask the user to approve a plan file under .kyro/plans/ and choose what comes next; do what the result says. Ask every question (ask_user) before you call it: none stays open in the plan."
}
func (ApprovePlan) Schema() map[string]any {
	return schema([]string{"plan_file"}, map[string]any{
		"plan_file": map[string]any{"type": "string"},
		"then":      map[string]any{"type": "string", "enum": []string{"workflow", "now", "keep"}, "description": "The step you recommend: keep when the user asked only for a plan, even for big work, whatever else fits; otherwise workflow for bigger work, now for small."},
	})
}

func (ApprovePlan) Run(ctx context.Context, env *Env, args map[string]any) Result {
	p := Resolve(env.Root, str(args, "plan_file"))
	if !IsPlanFile(env.Root, p) {
		return errResult("a plan file lives under %s/ and ends in .md", PlansDir)
	}
	then := strings.ToLower(strings.TrimSpace(str(args, "then")))
	if then != "" && then != "workflow" && then != "now" && then != "keep" {
		return errResult("then is workflow, now or keep; nothing was asked")
	}
	rel := Rel(env.Root, p)
	_, wf := env.State.Snapshot()
	if wf != nil && wf.Phase == "done" && wf.Stopped == "" && wf.PlanFile == rel && then != "workflow" && then != "now" {
		// What is written into a built plan (its Result, corrections) is its
		// record, not a new plan to approve. A plan to build again, or one
		// whose workflow was stopped, is asked about as any other.
		return Result{Content: "This plan is built: the workflow is done. What you add to it now is its record and needs no approval.", Display: "built; no approval needed"}
	}
	// The plan of the workflow running now: approved, the workflow goes on
	// with it.
	running := wf != nil && wf.Phase != "done" && wf.PlanFile == rel
	// Approved before, in a command whose limits hold (/plan, maybe kept for
	// later in an earlier session) or with no next step named: the user is
	// still asked what comes next, and the limits end once they choose to
	// build.
	already := env.Approvals.Approved(p)
	if c := env.State.choice(rel); c != "" && already && !running {
		// The user answered for this plan since their last message: the
		// answer holds, whatever the model recommends now.
		if c == "now" || c == "workflow" {
			env.State.ActivateChecklist(env, rel)
		}
		msg := "The user already approved this plan as it is and chose: " + nextStep(rel, c)
		if b, err := os.ReadFile(p); err == nil {
			msg += nowScripts(env.Root, c, string(b))
		}
		return Result{Content: msg + " Their choice holds until their next message.", Display: "already chosen · " + shownStep(c)}
	}
	if already && (running || (env.LiftLimits == nil && then != "")) {
		msg := "The user already approved this plan as it is."
		if !running && (then == "now" || then == "workflow") {
			env.State.ActivateChecklist(env, rel)
		}
		if !running {
			msg += " Next: " + nextStep(rel, then)
			if b, err := os.ReadFile(p); err == nil {
				msg += nowScripts(env.Root, then, string(b))
			}
		}
		return Result{Content: msg, Display: "already approved"}
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return errResult("cannot read the plan: %v", err)
	}
	if unreadableChecks(string(b)) {
		return errResult(noCheckLine)
	}
	note := ""
	if already {
		note = "Approved already: choose what comes next."
	} else if env.PlanReview {
		// The review judges the plan without its checklist, so the section
		// the checklist step asks for next starts no second review.
		ready, n, res := reviewPlan(ctx, env, rel, "the plan file "+rel, checklist.StripSection(string(b)), "call approve_plan again")
		if !ready {
			return res
		}
		note = n
	}
	if running { // the workflow runs the checks given at its start too, and its goal's
		note = startChecksNote(note, env.State.heldChecks(), planChecks(string(b)))
	}
	// A big build, setup or fix: the locked checklist is drafted, merged and
	// checked here, and shown with the plan (docs/checklist.md §2.3).
	var cl *checklist.List
	show := ""
	if shapes, want := wantChecklist(env, string(b)); want || env.State.checklistFor(rel) {
		l, stop := checklistStep(ctx, env, rel, string(b), shapes)
		if stop != nil {
			return *stop
		}
		cl = l
		show = withChecklist(string(b), l)
		if l.LockedAt.IsZero() {
			c := l.Counts()
			u1 := fmt.Sprintf("Approving also locks its checklist: %d must items that Kyro will not call done until each is proven. To add, remove or move an item, choose Change it.", c.Must)
			note = strings.TrimSpace(note + "\n" + u1)
		}
	}
	next, raw := "", ""
	approved, ans, err := askShown(env, rel, string(b), func() (bool, string, error) {
		c, ans, err := askApproval(ctx, env, p, note, then, running, show)
		next, raw = c, ans
		return c != "", ans, err
	})
	if err != nil {
		return errResult("could not ask for approval: %v", err)
	}
	if a := strings.TrimSpace(raw); !approved && (a == "" || a == NoAnswer) {
		// Closed without a choice (Esc): no answer, and no change asked.
		return Result{Content: "The user closed the plan box without choosing, so the plan is not approved: build nothing from it. You may ask again later with approve_plan, or end your turn.", Display: "closed without a choice", IsError: true}
	}
	if !approved {
		msg := "The user did not approve the plan. Their answer: " + ans + "\nChange the plan file as they say, then call approve_plan again."
		if cl != nil && cl.LockedAt.IsZero() {
			m := env.State.NoteMarks(rel, raw)
			msg += "\nKyro applies what they said of the checklist's items itself"
			if !m.Empty() {
				msg += " (" + marksLine(m) + ")"
			}
			msg += ", and puts back any item the plan's ## Checklist section leaves out that they did not name. Add an item line there only for something new they asked for (- ID [must|nice, asked|needed, proof] outcome)."
		}
		return Result{Content: msg, Display: "changes asked", IsError: true}
	}
	msg := fmt.Sprintf("The user approved %s (%s).", rel, time.Now().Format("2 Jan 15:04"))
	if !running {
		asked := env.Ask != nil
		if !asked { // approved without asking: no one can answer
			msg += " Next: " + nextStep(rel, next)
		} else {
			msg += " They chose: " + nextStep(rel, next)
			env.State.choose(rel, next)
		}
		msg += nowScripts(env.Root, next, string(b))
		if cl != nil && cl.LockedAt.IsZero() {
			by := "you"
			if env.Ask == nil {
				by = "Kyro (no one to ask)"
			}
			m3 := env.State.LockChecklist(env, cl, by, next != "keep")
			if next == "keep" {
				m3 = "The checklist is locked with the plan; it starts when the plan is built."
			}
			msg += " " + m3
		} else if cl != nil && next != "keep" {
			env.State.ActivateChecklist(env, rel)
		}
		env.State.SetNowChecks(nil) // an earlier plan's, built now, are not this one's
		if next != "keep" && env.LiftLimits != nil {
			env.LiftLimits()
			msg += " The limits of /" + env.Command + " end here: every tool is yours again."
		}
		switch {
		case next == "keep" && asked && env.State.PauseGoal("you kept the plan for later"):
			msg += " The goal is paused with it: /goal resume carries it on."
		case next == "now":
			// Built without a workflow: every verify runs the criteria, and
			// the plan's own checks, after each change as the project's do.
			env.State.UpdateGoal(func(g *Goal) { g.BuildNow = g.Status == "active" })
			env.State.SetNowChecks(planChecks(string(b)))
		}
		return Result{Content: msg, Display: "approved · " + shownStep(next)}
	}
	// A list shown with the plan of the running workflow locks with its
	// approval too, as the box said.
	if cl != nil && cl.LockedAt.IsZero() {
		by := "you"
		if env.Ask == nil {
			by = "Kyro (no one to ask)"
		}
		msg += " " + env.State.LockChecklist(env, cl, by, true)
	}
	// The running workflow now follows the checks the user approved with
	// its plan, beside those given at its start.
	if len(planCheckItems(string(b))) > 0 {
		old := append([]string(nil), wf.Checks...)
		env.State.mu.Lock()
		changed := env.State.adoptPlanChecksLocked(env.Root, string(b))
		if changed && env.Ask == nil { // approved without asking: for the closing summary
			env.State.Workflow.CheckChanges = append(env.State.Workflow.CheckChanges, "plan "+rel+" re-approved: "+strings.Join(old, " | ")+" → "+strings.Join(env.State.Workflow.Checks, " | "))
		}
		n := len(env.State.Workflow.Checks)
		env.State.mu.Unlock()
		if changed {
			env.State.ResetProof()
			msg += fmt.Sprintf(" The workflow's checks now follow the plan: every verify runs its %s. Verify again.", countText(n, "check", "checks"))
		}
	}
	return Result{Content: msg, Display: "approved"}
}

// checklistFor reports a locked list of the plan rel.
func (s *State) checklistFor(rel string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cl.list != nil && s.cl.list.Plan == rel
}

// withChecklist is the plan as its box shows it: its Checklist section
// replaced by the list as Kyro will lock it, or the list after the plan.
func withChecklist(plan string, l *checklist.List) string {
	box := l.Render(checklist.Box)
	if _, ok := checklist.Section(plan); !ok {
		return strings.TrimRight(plan, "\n") + "\n\n" + box + "\n"
	}
	stripped := checklist.StripSection(plan)
	return strings.TrimRight(stripped, "\n") + "\n\n" + box + "\n"
}
