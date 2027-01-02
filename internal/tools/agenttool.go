package tools

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// workflowBrief is what Kyro adds to a workflow step agent's task, whatever
// the model wrote: the goal, the approved plan, the checks and where to see
// the change. A brief that leaves one out is then never a reason to stop the
// agent and start it again.
func workflowBrief(ctx context.Context, env *Env) string {
	_, wf := env.State.Snapshot()
	if wf == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\n[Kyro] The workflow this step belongs to:\n- Goal: " + oneLine(wf.Goal) + "\n")
	if wf.PlanFile != "" {
		b.WriteString("- The approved plan: " + wf.PlanFile + " (read it)\n")
	}
	if len(wf.Checks) > 0 {
		b.WriteString("- The checks every verify runs:\n")
		for _, c := range wf.Checks {
			b.WriteString("  - `" + c + "`\n")
		}
		if missing := missingCheckScripts(env.Root, wf.Checks); len(missing) > 0 && wf.Phase == "build" {
			b.WriteString("- " + writeScripts(missing) + "\n")
		}
	}
	if v := env.State.Checklist(); v != nil && v.Active && !v.Done {
		var other []string
		for _, it := range v.Next(30) {
			if !it.Held {
				other = append(other, it.ID+" "+clCut(it.Text, 60))
			}
		}
		if len(other) > 0 {
			b.WriteString("- The locked checklist's other must items (the commands above prove the rest): " + strings.Join(other, "; ") + "\n")
		}
	}
	change := changeLine(ctx, env, wf)
	if change != "" {
		b.WriteString(change + "\n")
	}
	if len(wf.Dirty) > 0 {
		names := wf.Dirty
		if len(names) > 8 {
			names = names[:8]
		}
		fmt.Fprintf(&b, "- When the workflow began, these files already had uncommitted changes that are not part of it: %s (%d in all). git diff shows them too: judge only this workflow's change and leave them alone.\n", strings.Join(names, ", "), len(wf.Dirty))
	}
	if change == "" && len(wf.Dirty) == 0 {
		b.WriteString("- The change so far: git status and git diff in the project.\n")
	}
	return b.String()
}

// missingCheckScripts lists the scripts the checks run that are not
// written yet: the builder writes them first in build.
func missingCheckScripts(root string, checks []string) []string {
	var missing []string
	for _, p := range checkFilesIn(checks) {
		if _, err := os.Stat(filepath.Join(root, p)); err != nil {
			missing = append(missing, p)
		}
	}
	return missing
}

// scriptsFirst asks for the check scripts the plan names that are missing,
// and says how each is written.
func scriptsFirst(missing []string) string {
	return "Write these check scripts first, as the plan's Checks say: " + strings.Join(missing, ", ") + ". Each exits 0 only when what it checks holds, makes its temporary files with d=$(TMPDIR=\"${KYRO_TMP:-/tmp}\" mktemp -d) and removes them with trap 'rm -rf \"$d\"' EXIT, so a failing run leaves nothing behind."
}

// writeScripts asks a workflow for the check scripts the plan names that
// are missing.
func writeScripts(missing []string) string {
	return scriptsFirst(missing) + " Once the build ends they are locked."
}

// changeLine says where a step agent finds exactly what the workflow has
// changed: a patch from the files as they were when it began to the files
// now, written to a file to read ("" where there is no snapshot of them).
func changeLine(ctx context.Context, env *Env, wf *Workflow) string {
	if wf.Base == "" || env.Diff == nil || env.TmpDir == "" {
		return ""
	}
	patch, err := env.Diff(ctx, wf.Base)
	if err != nil {
		return ""
	}
	patch = stepPatch(patch)
	if strings.TrimSpace(patch) == "" {
		return "- This workflow has changed nothing yet."
	}
	patch = env.Secrets.Scrub(patch)
	if !strings.HasSuffix(patch, "\n") {
		patch += "\n"
	}
	os.MkdirAll(env.TmpDir, 0o700)
	path := filepath.Join(env.TmpDir, fmt.Sprintf("workflow-change-%d.patch", time.Now().UnixNano()))
	if os.WriteFile(path, []byte(patch), 0o600) != nil {
		return ""
	}
	files, add, del := patchCounts(patch)
	return fmt.Sprintf("- Exactly what this workflow has changed so far (files as they were when it began, against now): %s, %s, +%d −%d. Read it with read_file.", path, countText(files, "file", "files"), add, del)
}

// localRulesFile is where Kyro saves the rules the user always allows on
// this machine. Kyro lists it in the project's .gitignore when it saves one.
const localRulesFile = ".kyro/settings.local.json"

// stepPatch makes the workflow's patch fit for its step agents to read. A
// secrets file keeps only its name and whether it was added, removed or
// changed: its contents would otherwise reach them with no question to the
// user, which reading the file itself asks. The line Kyro adds to
// .gitignore when it saves a rule for this machine is Kyro's, not the
// workflow's, and is left out.
func stepPatch(patch string) string {
	var b strings.Builder
	for _, sec := range patchSections(patch) {
		if name, ok := patchName(sec); ok {
			switch {
			case permission.SecretFileName(path.Base(name)):
				sec = secretSection(sec)
			case name == ".gitignore":
				sec = dropAddedLine(sec, localRulesFile)
			}
		}
		b.WriteString(sec)
	}
	return b.String()
}

// patchSections splits a patch into one part per file, each starting with
// its "diff --git " line, every line kept whole.
func patchSections(patch string) []string {
	var secs []string
	var cur strings.Builder
	for _, l := range strings.SplitAfter(patch, "\n") {
		if strings.HasPrefix(l, "diff --git ") && cur.Len() > 0 {
			secs = append(secs, cur.String())
			cur.Reset()
		}
		cur.WriteString(l)
	}
	if cur.Len() > 0 {
		secs = append(secs, cur.String())
	}
	return secs
}

// patchName is the path a file's part of a patch made without renames
// changes, from its "diff --git a/X b/X" line, quoted or not.
func patchName(sec string) (string, bool) {
	line, _, _ := strings.Cut(sec, "\n")
	s, ok := strings.CutPrefix(line, "diff --git ")
	if !ok {
		return "", false
	}
	if strings.HasPrefix(s, `"`) {
		q, err := strconv.QuotedPrefix(s)
		if err != nil {
			return "", false
		}
		a, err := strconv.Unquote(q)
		if err != nil || !strings.HasPrefix(a, "a/") {
			return "", false
		}
		return a[2:], true
	}
	// "a/" + X + " b/" + X: both halves are the same path, so X is found
	// even when it holds spaces.
	if len(s) < 7 || (len(s)-5)%2 != 0 {
		return "", false
	}
	n := (len(s) - 5) / 2
	x := s[2 : 2+n]
	if s[:2] != "a/" || s[2+n:] != " b/"+x {
		return "", false
	}
	return x, true
}

// secretSection is a secrets file's part of a patch with its contents left
// out.
func secretSection(sec string) string {
	line, head, _ := strings.Cut(sec, "\n")
	if i := strings.Index(head, "\n@@"); i >= 0 {
		head = head[:i]
	}
	how := "changed"
	switch {
	case strings.HasPrefix(head, "new file mode") || strings.Contains(head, "\nnew file mode"):
		how = "added"
	case strings.HasPrefix(head, "deleted file mode") || strings.Contains(head, "\ndeleted file mode"):
		how = "removed"
	}
	return line + "\n(a secrets file: " + how + ", contents left out)\n"
}

var reHunk = regexp.MustCompile(`^@@ (-\d+(?:,\d+)?) \+(\d+)(?:,(\d+))? @@(.*)$`)

// dropAddedLine takes the added line text out of a file's part of a patch,
// with the hunk counts made to fit. When the line was added at the end of a
// file whose last line had no newline, the newline added to that line goes
// too. A hunk left with no change goes, and so does the file's part when no
// hunk is left. A part that does not add the line is returned as it is.
func dropAddedLine(sec, text string) string {
	if !strings.Contains(sec, "\n+"+text+"\n") {
		return sec
	}
	lines := strings.SplitAfter(sec, "\n")
	var out strings.Builder
	i := 0
	for ; i < len(lines) && !strings.HasPrefix(lines[i], "@@"); i++ {
		out.WriteString(lines[i])
	}
	hunks, shift := 0, 0
	for i < len(lines) {
		m := reHunk.FindStringSubmatch(strings.TrimSuffix(lines[i], "\n"))
		if m == nil {
			return sec
		}
		i++
		var body []string
		dropped, marker := 0, false
		for ; i < len(lines) && !strings.HasPrefix(lines[i], "@@"); i++ {
			l := lines[i]
			if strings.TrimSuffix(l, "\n") == "+"+text {
				dropped++
				marker = true
				if i+1 == len(lines) || lines[i+1] == "" || strings.HasPrefix(lines[i+1], "@@") {
					body = keepLastLine(body)
				}
				continue
			}
			if marker && strings.HasPrefix(l, "\\") {
				continue // the end-of-file note of the line taken out
			}
			marker = false
			body = append(body, l)
		}
		changes := 0
		for _, l := range body {
			if strings.HasPrefix(l, "+") || strings.HasPrefix(l, "-") {
				changes++
			}
		}
		start, _ := strconv.Atoi(m[2])
		count := 1
		if m[3] != "" {
			count, _ = strconv.Atoi(m[3])
		}
		start += shift
		shift -= dropped
		if changes == 0 {
			continue
		}
		if dropped > 0 && count > 0 && count-dropped == 0 {
			start-- // an empty range names the line before it
		}
		count -= dropped
		rng := strconv.Itoa(start)
		if count != 1 {
			rng += "," + strconv.Itoa(count)
		}
		out.WriteString("@@ " + m[1] + " +" + rng + " @@" + m[4] + "\n")
		out.WriteString(strings.Join(body, ""))
		hunks++
	}
	if hunks == 0 {
		return ""
	}
	return out.String()
}

// keepLastLine puts back a file's last line as it was, with no newline, in
// the body of a hunk that ends at the end of the file, where a line taken
// out came after it. Git writes that last line as "-L", the note that it
// has no newline, then the added lines ending in "+L"; L becomes a line
// that did not change, still with the note. Any other body is kept as it is.
func keepLastLine(body []string) []string {
	n := len(body)
	if n == 0 || !strings.HasPrefix(body[n-1], "+") {
		return body
	}
	p := n - 1 // the first of the added lines that end the body
	for p > 0 && strings.HasPrefix(body[p-1], "+") {
		p--
	}
	if p < 2 || !strings.HasPrefix(body[p-1], "\\") || body[p-2] != "-"+body[n-1][1:] {
		return body
	}
	kept := append([]string{}, body[:p-2]...)
	kept = append(kept, body[p:n-1]...)
	return append(kept, " "+body[n-1][1:], body[p-1])
}

// patchCounts counts the files a patch changes and the lines it adds and
// removes.
func patchCounts(patch string) (files, add, del int) {
	inHunk := false
	for _, l := range strings.Split(patch, "\n") {
		switch {
		case strings.HasPrefix(l, "diff --git "):
			files++
			inHunk = false
		case strings.HasPrefix(l, "@@"):
			inHunk = true
		case !inHunk:
		case strings.HasPrefix(l, "+"):
			add++
		case strings.HasPrefix(l, "-"):
			del++
		}
	}
	return files, add, del
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

type AgentTool struct{}

func (AgentTool) Name() string { return "agent" }

func (AgentTool) Description() string {
	return "Give a task to a subagent with a clean context; only its report comes back. reviewer: fresh-eyes review of the changes; critic: tries to break them (each takes minutes: for big or risky changes, not small ones); explorer: finds things in a large codebase; builder: a workflow's build or fix step (edits files, writes and runs the tests). Other subagents read and run commands and change no project files (they write throwaway scripts under $KYRO_TMP only)."
}

func (AgentTool) Schema() map[string]any {
	return schema([]string{"role", "task"}, map[string]any{
		"role":       prop("string", "One above, or an agent listed under More agents in your instructions."),
		"task":       prop("string", "The complete task: what to look at and report. The subagent sees nothing else."),
		"background": prop("boolean", "Return at once; the report comes later."),
		"title":      prop("string", "3 to 6 words for the screen."),
	})
}

func (AgentTool) Run(ctx context.Context, env *Env, args map[string]any) Result {
	if env.Spawn == nil {
		return errResult("subagents are not available here")
	}
	role, task, title := str(args, "role"), str(args, "task"), str(args, "title")
	if strings.TrimSpace(task) == "" {
		return errResult("task is required")
	}
	if role == "builder" {
		// A builder changes files: only for a workflow's build or fix step,
		// where files may change, and one at a time.
		_, wf := env.State.Snapshot()
		if wf == nil || (wf.Phase != "build" && wf.Phase != "fix") {
			return errResult("a builder makes a workflow's build or fix step and nothing else; outside them, make the change yourself")
		}
		for _, it := range env.bg().List() {
			if it.Running && it.Kind == KindAgent && it.Role == "builder" {
				return errResult("agent %d (builder) is still working on this step: wait for its report, or stop it (jobs stop) and start one with the change", it.ID)
			}
		}
	}
	if env.Command == "plan" {
		// A plan is not critiqued: the critic comes after the build. With
		// plan_review on, Kyro has the plan reviewed itself.
		switch {
		case role == "critic":
			return Result{Content: "Not started: a plan is not critiqued; the critic comes after the build. Do not start a critic for the plan.", Display: "a plan is not critiqued", IsError: true}
		case role == "reviewer" && env.PlanReview:
			return Result{Content: "Not started: Kyro reviews the plan itself. When the plan is written, call approve_plan: a fresh reviewer goes through it then, and you get its findings to fix. Do not start reviewers for the plan yourself.", Display: "Kyro reviews the plan itself", IsError: true}
		}
	}
	background := boolean(args, "background")
	stepAgent := delegated(env) && env.State.WorkflowActive() && (role == "builder" || role == "reviewer" || role == "critic")
	if stepAgent || role == "builder" {
		if _, wf := env.State.Snapshot(); kyroOnlyApproval(env, wf) != "" {
			return errResult("Not started: %s", kyroOnlyApproval(env, wf))
		}
	}
	if stepAgent {
		background = true // a workflow step's agent works beside the main agent, which stays free for the user
		task += workflowBrief(ctx, env) + stepPart(env, role)
	}
	if background {
		if env.SpawnBackground == nil {
			return errResult("background agents are not available here; leave background out")
		}
		it, err := env.SpawnBackground(role, task, title)
		if err != nil {
			return errResult("the %s subagent could not start: %v", role, err)
		}
		msg := fmt.Sprintf("Started %s as agent %d; its report comes to you when it finishes. Check it with jobs.", role, it.ID)
		if stepAgent {
			msg = fmt.Sprintf("Started %s as agent %d in the background, as a workflow step's agent always is. Kyro added the workflow's goal, the plan, its checks and where to see the change to its task, so a short task is enough: never stop it only to start it again with more. Tell the user in a line, then end your turn: its report wakes you.", role, it.ID)
		}
		return Result{Content: msg, Display: fmt.Sprintf("agent %d · background", it.ID)}
	}
	if env.StartAgent != nil {
		it, err := env.StartAgent(role, task, title)
		if err != nil {
			return errResult("the %s subagent could not start: %v", role, err)
		}
		return waitAgent(ctx, env, it)
	}
	start := time.Now()
	rep, err := env.Spawn(ctx, role, task)
	if err != nil {
		return errResult("the %s subagent failed: %v", role, err)
	}
	return Result{Content: rep + builderVerdict(env, role, start), Display: role + " · " + reportLines(rep)}
}

// reportLines is how long a report is: "1 line", "12 lines".
func reportLines(rep string) string {
	n := strings.Count(rep, "\n") + 1
	return fmt.Sprintf("%d line%s", n, plural(n))
}

// builderVerdict is what Kyro adds to the report of a builder the main
// agent waited for, which started at start: its own word on whether the
// step is verified, so the report is not taken on its word ("" for another
// role, or where Kyro gives none).
func builderVerdict(env *Env, role string, start time.Time) string {
	if role != "builder" || env.BuilderVerdict == nil {
		return ""
	}
	if v := env.BuilderVerdict(start); v != "" {
		return "\n\n[Kyro] The builder has ended. " + v
	}
	return ""
}

// waitAgent waits for a subagent the main agent started. If the user writes
// meanwhile, the wait ends so the main agent can answer them, and the
// subagent goes on in the background. If the turn is stopped, so is the
// subagent it was waiting for.
func waitAgent(ctx context.Context, env *Env, it BackgroundItem) Result {
	b := env.bg()
	var signal <-chan struct{}
	if env.UserSignal != nil {
		signal = env.UserSignal()
	}
	got, why, err := b.WaitFor(ctx, it.ID, 0, signal)
	if err != nil {
		b.Stop(it.ID, "the user")
		b.Wait(context.Background(), it.ID, 5*time.Second)
		b.MarkSeen(it.ID)
		return errResult("agent %d (%s) was stopped with the turn", it.ID, it.Role)
	}
	if why == "signal" {
		b.Detach(it.ID)
		return Result{
			Content: fmt.Sprintf("Agent %d (%s) is still working. It goes on in the background: its report comes to you when it ends, or wait for it with the jobs tool (action wait, id %d). The task is not finished until it has reported. The user wrote while you waited: read their message and answer it, then carry on.", got.ID, got.Role, got.ID) +
				"\n\n" + AgentProgress(env, got),
			Display: fmt.Sprintf("agent %d · still working", got.ID),
		}
	}
	b.MarkSeen(it.ID)
	switch got.State {
	case "failed":
		return errResult("agent %d (%s) failed: %s", got.ID, got.Role, got.Report)
	case "stopped":
		by := got.StoppedBy
		if by == "" {
			by = "Kyro"
		}
		msg := fmt.Sprintf("Agent %d (%s) was stopped by %s before it finished. Do not count on its work; say so if it matters to the task.", got.ID, got.Role, by)
		if strings.TrimSpace(got.Report) != "" {
			msg = got.Report + "\n\n" + msg
		}
		return Result{Content: msg, Display: fmt.Sprintf("agent %d · stopped", got.ID), IsError: true}
	}
	return Result{Content: got.Report + builderVerdict(env, got.Role, got.Started), Display: fmt.Sprintf("%s · agent %d · %s", got.Role, got.ID, reportLines(got.Report))}
}

// progressText says how far an agent has got: time, tool calls, what now.
func progressText(it BackgroundItem) string {
	s := fmt.Sprintf("%s so far, %s", Took(it.Age()), countText(it.Tools, "tool call", "tool calls"))
	if it.Activity != "" {
		s += ", now " + it.Activity
	}
	return s
}
