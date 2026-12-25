package tools

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// TryChecks runs commands as checks somewhere and reports how each ended,
// without counting as verification: so a reviewer can see a plan's checks
// fail before the change (in the project or a clean copy of the last
// commit) or pass on a changed copy, without writing a script around them.
// With variants it plants bugs, each in a fresh copy of the project, and
// says which ones the checks catch. Each command is written out, so Kyro
// can judge it before it runs.
type TryChecks struct{}

func (TryChecks) Name() string { return "try_checks" }
func (TryChecks) Description() string {
	return "Run commands, each written out in full, as checks and report each exit code; nothing counts as verified. where: project (default); head: a clean copy of the last commit at $KYRO_TMP/head, with the project's .kyro/checks/ scripts copied in; copy: a fresh copy of the project as it is now; or a folder under $KYRO_TMP. variants: planted bugs, each checked once in a fresh copy, to see which the checks catch; the project is never changed. With a slow suite plant few."
}
func (TryChecks) Schema() map[string]any {
	text := map[string]any{"type": "string"}
	return schema([]string{"checks"}, map[string]any{
		"checks": map[string]any{"type": "array", "items": text, "description": "Each the command alone."},
		"where":  text,
		"variants": map[string]any{
			"type":     "array",
			"maxItems": maxVariants,
			"items": map[string]any{"type": "object", "properties": map[string]any{
				"name": text, "file_path": text, "old_string": text, "new_string": text,
			}, "required": []string{"name", "file_path", "old_string", "new_string"}},
		},
		"timeout": prop("integer", "Seconds per check (default 300, at most 600)."),
	})
}

// HeadCopyName is the folder under the scratch folder that holds the clean
// copy of the last commit.
const HeadCopyName = "head"

// TryChecksList reads the checks argument: a list, or one given as JSON text.
func TryChecksList(args map[string]any) []string {
	var raw []any
	switch v := args["checks"].(type) {
	case []any:
		raw = v
	case []string:
		for _, s := range v {
			raw = append(raw, s)
		}
	case string:
		json.Unmarshal([]byte(v), &raw)
	}
	var out []string
	for _, c := range raw {
		if s, ok := c.(string); ok && strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}

// tryTimeout is how long each check may run: the timeout argument in
// seconds, 300 unless given, from 1 to 600.
func tryTimeout(args map[string]any) time.Duration {
	return time.Duration(clamp(num(args, "timeout", 300), 1, 600)) * time.Second
}

func (TryChecks) Run(ctx context.Context, env *Env, args map[string]any) Result {
	checks := TryChecksList(args)
	if len(checks) == 0 {
		return errResult("give checks: the commands to run, each written out in full")
	}
	if msg := ChecksWithWords("try_checks", args); msg != "" {
		return errResult("%s", msg)
	}
	if msg, _ := portRefusal(env, strings.Join(checks, "\n")); msg != "" {
		return errResult("%s", msg)
	}
	where := strings.TrimSpace(str(args, "where"))
	variants, err := TryVariantsList(args)
	if err != nil {
		return errResult("%v", err)
	}
	limit := tryTimeout(args)
	if len(variants) > 0 {
		switch where {
		case "", "project", ".", CopyName:
		default:
			return errResult("variants are planted in fresh copies of the project as it is now: leave where out (or give copy); nothing was run")
		}
		return runVariants(ctx, env, checks, variants, limit)
	}
	var dir string
	if where == CopyName {
		dir, err = projectCopy(ctx, env)
	} else {
		dir, err = tryDir(ctx, env, where)
	}
	if err != nil {
		return errResult("%v", err)
	}
	shell := env.Shell
	if shell == "" {
		shell = DefaultShell()
	}
	var out strings.Builder
	zero := 0
	var nulBefore map[string]bool
	if windowsBash(shell) {
		nulBefore = nulFiles(dir, env.Root)
	}
	failed := map[string]string{} // by check, how it ended
	// The project's data the checks write is put back after them.
	var kept *dataKept
	if dir == env.Root {
		kept = keepData(env.Root)
	}
	for _, c := range checks {
		r := runTryCheck(ctx, env, shell, dir, c, limit)
		writeTryLine(&out, env, c, r, limit)
		switch {
		case r.code == 0:
			zero++
		case r.timedOut:
			failed[c] = "stopped at its time limit"
		case r.stopped:
		case r.code > 0:
			failed[c] = fmt.Sprintf("exit %d", r.code)
		default:
			failed[c] = "it did not exit by itself"
		}
		if _, bad := failed[c]; bad && where == HeadCopyName {
			env.State.NoteHeadFail(c) // a failure there was there before the change
		}
		if ctx.Err() != nil {
			break
		}
	}
	note := fixedPortNote(env, checks)
	if kept != nil {
		note = putBackNote(kept.putBack(env, checks)) + note
	}
	out.WriteString(withGap(note))
	// A failing check found in a workflow's review goes on its confirmed
	// list, kept by the main agent's record.
	if env.ReviewFails != nil {
		env.ReviewFails(where, failed)
	} else {
		NoteReviewFails(env, where, failed)
	}
	if nulBefore != nil {
		out.WriteString(withGap(nulNote(removeNewNulFiles(env.Root, nulBefore, dir, env.Root))))
	}
	place := "the project"
	switch {
	case where == HeadCopyName:
		place = "a clean copy of the last commit"
	case where == CopyName:
		place = "a fresh copy of the project at " + dir
	case where != "" && where != "project" && where != ".":
		place = Rel(env.Root, dir)
	}
	head := fmt.Sprintf("In %s: %d of %s exited 0. This verifies nothing; verify does.\n\n", place, zero, countText(len(checks), "check", "checks"))
	return Result{Content: head + strings.TrimRight(out.String(), "\n"), Display: fmt.Sprintf("%d of %d exited 0", zero, len(checks))} // the line names the place
}

// tryRun is how one check of try_checks ended.
type tryRun struct {
	code     int // -1 when it did not exit by itself
	took     time.Duration
	timedOut bool   // stopped at its time limit
	stopped  bool   // the call itself was stopped (Esc)
	output   string // stdout and stderr together, at most 1 MB
	note     string // what the sandbox stopped, if it did
}

// runTryCheck runs one check in dir, for at most limit.
func runTryCheck(ctx context.Context, env *Env, shell, dir, c string, limit time.Duration) tryRun {
	cctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := shellCmd(cctx, shell, c)
	cmd.Dir = dir
	cmd.Env = commandEnv(ScratchDir(env), nil, c, append(env.portVar(), "CI=1")...)
	setProcGroup(cmd)
	env.Sandbox.Wrap(cmd)
	var buf bytes.Buffer
	cmd.Stdout = &capped{w: &buf, max: 1 << 20}
	cmd.Stderr = cmd.Stdout
	start := time.Now()
	err := runCheck(cmd, &buf)
	r := tryRun{took: time.Since(start), output: buf.String()}
	if err != nil {
		r.code = -1
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() >= 0 {
			r.code = ee.ExitCode()
		}
		r.note = strings.TrimSpace(sandboxNote(env, r.output, dir, false))
		r.stopped = ctx.Err() != nil
		r.timedOut = !r.stopped && errors.Is(cctx.Err(), context.DeadlineExceeded)
	}
	return r
}

// writeTryLine writes how a check ended: "exit N  <check>  (time)", what a
// failing one printed, and for one stopped at its time limit how to give
// it longer.
func writeTryLine(out *strings.Builder, env *Env, c string, r tryRun, limit time.Duration) {
	if r.timedOut {
		fmt.Fprintf(out, "stopped after %s (timeout)  %s\n", Took(limit), c)
		out.WriteString(indent("run it again with a longer timeout, at most 600") + "\n")
	} else {
		fmt.Fprintf(out, "exit %d  %s  (%s)\n", r.code, c, Took(r.took))
		if r.code == 0 {
			return
		}
	}
	output := strings.TrimSpace(r.output)
	tail, cut := Cap(output, 1500)
	if cut {
		tail += "\n[output cut; the whole output is in " + SaveOutput(env, env.Secrets.Scrub(TerminalText(output))) + "]"
	}
	if tail != "" {
		out.WriteString(indent(tail) + "\n")
	}
	if r.note != "" {
		out.WriteString(indent(r.note) + "\n")
	}
}

// tryNow is the clock that bounds a call's planted bugs; a variable so
// tests can move it on.
var tryNow = time.Now

// variantBudget is how long a call may go on starting planted bugs: those
// left when it is over are not run.
var variantBudget = 15 * time.Minute

// maxVariants is the most planted bugs one call takes.
const maxVariants = 8

// tryVariant is one planted bug: an exact change to one file.
type tryVariant struct {
	Name, File, Old, New string
}

// TryVariantsList reads the variants argument: a list of objects, or one
// given as JSON text. Anything else is an error, so a bug is never left
// out without a word.
func TryVariantsList(args map[string]any) ([]tryVariant, error) {
	var raw []any
	switch v := args["variants"].(type) {
	case nil:
		return nil, nil
	case []any:
		raw = v
	case []map[string]any:
		for _, m := range v {
			raw = append(raw, m)
		}
	case string:
		if strings.TrimSpace(v) == "" {
			return nil, nil
		}
		if json.Unmarshal([]byte(v), &raw) != nil {
			return nil, errors.New("variants must be a list of {name, file_path, old_string, new_string}; nothing was run")
		}
	default:
		return nil, errors.New("variants must be a list of {name, file_path, old_string, new_string}; nothing was run")
	}
	if len(raw) > maxVariants {
		return nil, fmt.Errorf("give at most %d variants (%d given); nothing was run", maxVariants, len(raw))
	}
	var out []tryVariant
	for i, x := range raw {
		m, ok := x.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("variant %d is not an object {name, file_path, old_string, new_string}; nothing was run", i+1)
		}
		v := tryVariant{Name: strings.TrimSpace(str(m, "name")), File: strings.TrimSpace(str(m, "file_path")), Old: str(m, "old_string"), New: str(m, "new_string")}
		if v.Name == "" {
			v.Name = fmt.Sprintf("bug %d", i+1)
		}
		out = append(out, v)
	}
	return out, nil
}

// place checks a variant against a copy of the project before anything
// runs: its file is inside the project (no "..", nothing outside), it is
// in the copy with every link on the way leading inside the copy (never
// through a link to the project's dependency folders), and old_string is
// in it exactly once. It returns the file's real path in the copy.
func (v tryVariant) place(root, copyDir string) (string, error) {
	if v.File == "" {
		return "", fmt.Errorf("variant %s: give file_path, the file to change", v.Name)
	}
	if v.Old == "" {
		return "", fmt.Errorf("variant %s: give old_string, the exact text to change", v.Name)
	}
	if v.Old == v.New {
		return "", fmt.Errorf("variant %s: old_string and new_string are the same, so nothing is planted", v.Name)
	}
	for _, part := range pathParts(v.File) {
		if part == ".." {
			return "", fmt.Errorf("variant %s: file_path must lead to a file of the project without \"..\"", v.Name)
		}
	}
	p := Resolve(root, v.File)
	rel, err := filepath.Rel(root, p)
	if err != nil || !within(root, p) || rel == "." {
		return "", fmt.Errorf("variant %s: %s is not a file inside the project", v.Name, v.File)
	}
	real, err := filepath.EvalSymlinks(filepath.Join(copyDir, rel))
	if err != nil {
		return "", fmt.Errorf("variant %s: %s is not in the copy of the project (files git ignores are left out)", v.Name, filepath.ToSlash(rel))
	}
	realCopy, err := filepath.EvalSymlinks(copyDir)
	if err != nil || !within(realCopy, real) {
		return "", fmt.Errorf("variant %s: %s leads out of the copy through a link, so it cannot be changed there", v.Name, filepath.ToSlash(rel))
	}
	b, err := os.ReadFile(real)
	if err != nil {
		return "", fmt.Errorf("variant %s: cannot read %s: %v", v.Name, filepath.ToSlash(rel), err)
	}
	if strings.Count(string(b), v.Old) != 1 {
		return "", fmt.Errorf("variant %s: old_string is not in %s exactly once", v.Name, filepath.ToSlash(rel))
	}
	return real, nil
}

// plant makes the variant's change in the copy at copyDir.
func (v tryVariant) plant(root, copyDir string) error {
	real, err := v.place(root, copyDir)
	if err != nil {
		return err
	}
	fi, err := os.Stat(real)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(real)
	if err != nil {
		return err
	}
	return os.WriteFile(real, []byte(strings.Replace(string(b), v.Old, v.New, 1)), fi.Mode().Perm())
}

// variantOutcome is how one planted bug fared.
type variantOutcome struct {
	name, kind, detail string // kind: caught, SURVIVED or not run
}

// runVariants plants each bug in its own fresh copy of the project and
// runs the checks there, one copy at a time. The checks must pass first
// on an unchanged copy, or no outcome would mean anything. Every copy is
// made from a template no check ever runs in, so nothing a run wrote
// (compiled bytecode, a build folder, a cache) is in the next copy: stale
// bytecode would run in place of a planted change and hide it.
func runVariants(ctx context.Context, env *Env, checks []string, variants []tryVariant, limit time.Duration) Result {
	started := tryNow()
	shell := env.Shell
	if shell == "" {
		shell = DefaultShell()
	}
	template, err := projectCopy(ctx, env)
	if err != nil {
		return errResult("%v", err)
	}
	defer os.RemoveAll(template)
	for _, v := range variants {
		if _, err := v.place(env.Root, template); err != nil {
			return errResult("%v; nothing was run", err)
		}
	}
	base, err := newCopyDir(filepath.Dir(template))
	if err != nil {
		return errResult("could not make a copy of the project: %v; nothing was run", err)
	}
	if err := copyTree(ctx, template, base); err != nil {
		os.RemoveAll(base)
		if ctx.Err() != nil {
			return errResult("try_checks was stopped before any check ran.")
		}
		return errResult("could not make a copy of the project: %v; nothing was run", err)
	}
	var baseOut strings.Builder
	baseOK := true
	var nulBefore map[string]bool
	if windowsBash(shell) {
		nulBefore = nulFiles(base, env.Root)
	}
	for _, c := range checks {
		r := runTryCheck(ctx, env, shell, base, c, limit)
		if r.code != 0 {
			baseOK = false
			writeTryLine(&baseOut, env, c, r, limit)
		}
		if ctx.Err() != nil {
			break
		}
	}
	var nulGone string
	if nulBefore != nil {
		nulGone = nulNote(removeNewNulFiles(base, nulBefore, base, env.Root))
	}
	if ctx.Err() != nil {
		return errResult("try_checks was stopped before any bug was planted. The unchanged copy is at %s.", base)
	}
	if !baseOK {
		return Result{Content: fmt.Sprintf("the checks fail with no planted change: fix that first (output below). No bug was planted. The unchanged copy is at %s.\n\n%s", base, strings.TrimRight(baseOut.String()+withGap(nulGone), "\n")),
			Display: "the checks fail with no planted change", IsError: true}
	}
	var outcomes []variantOutcome
	for _, v := range variants {
		switch {
		case ctx.Err() != nil:
			outcomes = append(outcomes, variantOutcome{v.Name, "not run", "the call was stopped"})
			continue
		case tryNow().Sub(started) >= variantBudget:
			outcomes = append(outcomes, variantOutcome{v.Name, "not run", fmt.Sprintf("the call had run for %s, its limit; plant it again in a call of its own", Took(variantBudget))})
			continue
		}
		outcomes = append(outcomes, tryVariantIn(ctx, env, shell, template, v, checks, limit))
	}
	r := variantResult(base, len(checks), outcomes)
	if nulGone != "" {
		r.Content += "\n\n" + strings.TrimRight(nulGone, "\n")
	}
	return r
}

// withGap puts note after a blank line in text whose last line is ended;
// "" when there is no note.
func withGap(note string) string {
	if note == "" {
		return ""
	}
	return "\n" + note
}

// tryVariantIn plants one bug in a fresh copy of the template, runs the
// checks in order up to the first that does not exit 0, and removes the
// copy.
func tryVariantIn(ctx context.Context, env *Env, shell, template string, v tryVariant, checks []string, limit time.Duration) variantOutcome {
	dir, err := newCopyDir(filepath.Dir(template))
	if err != nil {
		return variantOutcome{v.Name, "not run", "no copy could be made: " + err.Error()}
	}
	defer os.RemoveAll(dir)
	if err := copyTree(ctx, template, dir); err != nil {
		if ctx.Err() != nil {
			return variantOutcome{v.Name, "not run", "the call was stopped"}
		}
		return variantOutcome{v.Name, "not run", "no copy could be made: " + err.Error()}
	}
	if err := v.plant(env.Root, dir); err != nil {
		return variantOutcome{v.Name, "not run", err.Error()}
	}
	if windowsBash(shell) {
		// Before the copy goes: a nul file in it cannot be removed by the
		// plain path, and one in the project stays for good.
		nulBefore := nulFiles(dir, env.Root)
		defer removeNewNulFiles(dir, nulBefore, dir, env.Root)
	}
	for _, c := range checks {
		r := runTryCheck(ctx, env, shell, dir, c, limit)
		switch {
		case r.stopped:
			return variantOutcome{v.Name, "not run", "the call was stopped while its checks ran"}
		case r.timedOut:
			return variantOutcome{v.Name, "caught", fmt.Sprintf("%s stopped after %s (timeout)", firstLine(c, 120), Took(limit))}
		case r.code != 0:
			detail := fmt.Sprintf("%s exit %d", firstLine(c, 120), r.code)
			if lines := failLines(env.Secrets.Scrub(TerminalText(r.output)), 2, 160); len(lines) > 0 {
				detail += " · " + strings.Join(lines, " · ")
			}
			return variantOutcome{v.Name, "caught", detail}
		}
	}
	if len(checks) == 1 {
		return variantOutcome{v.Name, "SURVIVED", "the check exited 0: no check notices this change"}
	}
	return variantOutcome{v.Name, "SURVIVED", fmt.Sprintf("all %d checks exited 0: no check notices this change", len(checks))}
}

var reFailLine = regexp.MustCompile(`(?i)fail|error|assert`)

// failLines is up to n lines of output that name a failure, an error or an
// assertion, each cut to width characters.
func failLines(output string, n, width int) []string {
	var out []string
	for _, l := range strings.Split(output, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || !reFailLine.MatchString(l) {
			continue
		}
		if r := []rune(l); len(r) > width {
			l = string(r[:width]) + "…"
		}
		out = append(out, l)
		if len(out) == n {
			break
		}
	}
	return out
}

// variantResult writes one line per planted bug under a header that says
// how many the checks caught.
func variantResult(base string, nChecks int, outcomes []variantOutcome) Result {
	caught, survived, notRun := 0, 0, 0
	width := 0
	for _, o := range outcomes {
		width = max(width, utf8.RuneCountInString(o.name))
		switch o.kind {
		case "caught":
			caught++
		case "SURVIVED":
			survived++
		default:
			notRun++
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "In fresh copies of the project: %d of %d planted bugs caught. The project was not touched. This verifies nothing; verify does.\n", caught, len(outcomes))
	all := fmt.Sprintf("all %d checks", nChecks)
	if nChecks == 1 {
		all = "the check"
	}
	fmt.Fprintf(&b, "The unchanged copy, where %s exited 0, is at %s.\n\n", all, base)
	for _, o := range outcomes {
		fmt.Fprintf(&b, "%-10s%s%s   %s\n", o.kind, o.name, strings.Repeat(" ", width-utf8.RuneCountInString(o.name)), o.detail)
	}
	display := fmt.Sprintf("%d planted · %d caught · %d survived", len(outcomes), caught, survived)
	if notRun > 0 {
		display += fmt.Sprintf(" · %d not run", notRun)
	}
	return Result{Content: strings.TrimRight(b.String(), "\n"), Display: display}
}

func indent(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = "    " + l
	}
	return strings.Join(lines, "\n")
}

// tryDir is where the checks run: the project, the clean copy of the last
// commit, or a folder inside the scratch folder (nothing else).
func tryDir(ctx context.Context, env *Env, where string) (string, error) {
	switch where {
	case "", "project", ".":
		return env.Root, nil
	case HeadCopyName:
		dir, err := headCopy(ctx, env)
		if err != nil {
			return "", err
		}
		// The plan's check scripts are untracked while it is planned, so the
		// last commit has none of them: they are copied from the project as
		// they are now, every time, so a script deleted there is gone here.
		if err := copyChecks(env.Root, dir); err != nil {
			return "", fmt.Errorf("could not copy the check scripts into the copy of the last commit: %v", err)
		}
		return dir, nil
	}
	scratch := ScratchDir(env)
	p := strings.ReplaceAll(strings.ReplaceAll(where, "${KYRO_TMP}", scratch), "$KYRO_TMP", scratch)
	if !filepath.IsAbs(p) {
		p = filepath.Join(scratch, p)
	}
	p = filepath.Clean(p)
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", fmt.Errorf("no folder %s: make the copy first, under $KYRO_TMP", where)
	}
	realScratch, _ := filepath.EvalSymlinks(scratch)
	if real != realScratch && !strings.HasPrefix(real, realScratch+string(filepath.Separator)) {
		return "", errors.New(permission.TryWhereRefusal(where))
	}
	if st, err := os.Stat(real); err != nil || !st.IsDir() {
		return "", fmt.Errorf("%s is not a folder", where)
	}
	return real, nil
}

// headCopy makes (or reuses) a clean copy of the last commit's files in the
// scratch folder, from git archive: no working changes, no untracked files.
func headCopy(ctx context.Context, env *Env) (string, error) {
	sha, err := exec.CommandContext(ctx, "git", "-C", env.Root, "rev-parse", "HEAD").Output()
	if err != nil {
		return "", errors.New("head needs a git repository with a commit")
	}
	want := strings.TrimSpace(string(sha))
	dir := filepath.Join(ScratchDir(env), HeadCopyName)
	mark := filepath.Join(dir, ".kyro-head")
	// Commands run in the copy, and one may have put a link in its place:
	// only a plain folder is reused. RemoveAll takes a link away, not what
	// it leads to.
	if plainDir(dir) {
		if b, err := os.ReadFile(mark); err == nil && strings.TrimSpace(string(b)) == want {
			return dir, nil
		}
	}
	os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, "git", "-C", env.Root, "archive", "--format=tar", "HEAD")
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", err
	}
	xerr := extractTar(pipe, dir)
	// Git pads the archive past its end mark, and stops for good when no one
	// reads that and the pipe is small, as it is on Windows.
	io.Copy(io.Discard, pipe)
	if err := cmd.Wait(); err != nil || xerr != nil {
		os.RemoveAll(dir)
		return "", fmt.Errorf("could not copy the last commit: %v", errors.Join(err, xerr))
	}
	os.WriteFile(mark, []byte(want+"\n"), 0o644)
	return dir, nil
}

// copyChecks puts the project's check scripts into the copy at dir in place
// of the ones it has: regular files only, with their modes; links are left
// out, so nothing outside the project comes in.
func copyChecks(root, dir string) error {
	// Commands run in the copy, so a folder on the way to its checks may
	// have become a link or a file: that entry is taken away (never what a
	// link leads to) and a plain folder made in its place, so nothing
	// outside the copy is removed or written.
	p := dir
	for _, part := range strings.Split(filepath.Dir(filepath.FromSlash(ChecksDir)), string(filepath.Separator)) {
		p = filepath.Join(p, part)
		if _, err := os.Lstat(p); err == nil && !plainDir(p) {
			if err := os.Remove(p); err != nil {
				return err
			}
		}
		if err := os.Mkdir(p, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
	}
	dst := filepath.Join(dir, filepath.FromSlash(ChecksDir))
	if err := os.RemoveAll(dst); err != nil {
		return err
	}
	src := filepath.Join(root, filepath.FromSlash(ChecksDir))
	if fi, err := os.Lstat(src); err != nil || !fi.IsDir() {
		return nil // no scripts, or a link to a folder somewhere else
	}
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		switch {
		case d.IsDir():
			return os.MkdirAll(target, 0o755)
		case d.Type().IsRegular():
			fi, err := d.Info()
			if err != nil {
				return err
			}
			return copyFileMode(p, target, fi.Mode().Perm())
		}
		return nil
	})
}

// plainDir reports whether p is a folder itself: not a link, a junction or
// anything else that leads somewhere.
func plainDir(p string) bool {
	fi, err := os.Lstat(p)
	return err == nil && fi.Mode().Type() == fs.ModeDir
}

// copyFileMode copies a regular file and gives the copy the mode it had.
func copyFileMode(from, to string, mode os.FileMode) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode|0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Chmod(to, mode|0o600)
}

// extractTar writes a tar stream under dir; no entry may land outside it.
// Links are made after the files, never inside a linked folder, and each
// is kept only if it leads inside the copy with every link on its way
// followed: links can chain (a -> ., b -> a/..) where each looks inside by
// itself.
func extractTar(r io.Reader, dir string) error {
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	var links []tarLink
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		name := filepath.Clean(h.Name)
		if filepath.IsAbs(name) || name == ".." || strings.HasPrefix(name, ".."+string(filepath.Separator)) {
			return fmt.Errorf("unsafe path %q", h.Name)
		}
		target := filepath.Join(root, name)
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(h.Mode)&0o777|0o600)
			if err != nil {
				return err
			}
			_, err = io.Copy(f, tr)
			f.Close()
			if err != nil {
				return err
			}
		case tar.TypeSymlink:
			if !rootedPath(h.Linkname) {
				links = append(links, tarLink{target, h.Linkname})
			}
		}
	}
	makeLinksInside(root, links)
	return nil
}

// tarLink is a link to make in a copy: where it goes, and what it leads to.
type tarLink struct{ path, to string }

// makeLinksInside makes the links in the copy at dir, never inside a
// linked folder, and keeps each only if it leads inside the copy with
// every link on its way followed.
func makeLinksInside(dir string, links []tarLink) {
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return
	}
	var made []string
	for _, l := range links {
		p := l.path
		if rel, err := filepath.Rel(dir, p); err == nil {
			p = filepath.Join(root, rel)
		}
		if !plainFolders(root, filepath.Dir(p)) {
			continue
		}
		os.MkdirAll(filepath.Dir(p), 0o755)
		if os.Symlink(l.to, p) == nil {
			made = append(made, p)
		}
	}
	// Taking a link away can change where another leads: again until all
	// that are left lead inside.
	for again := true; again; {
		again = false
		kept := made[:0]
		for _, p := range made {
			if leadsInside(root, p) {
				kept = append(kept, p)
				continue
			}
			os.Remove(p)
			again = true
		}
		made = kept
	}
}

// rootedPath reports whether a link target starts from a root or a drive,
// not from the link's folder.
func rootedPath(p string) bool {
	return filepath.IsAbs(p) || strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\`) || filepath.VolumeName(p) != ""
}

// plainFolders reports whether no folder from root down to dir is a link.
func plainFolders(root, dir string) bool {
	rel, err := filepath.Rel(root, dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	p := root
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if part == "." || part == "" {
			continue
		}
		p = filepath.Join(p, part)
		if fi, err := os.Lstat(p); err == nil && fi.Mode()&os.ModeSymlink != 0 {
			return false
		}
	}
	return true
}

// leadsInside reports whether p, a path in the copy at root, leads to a
// place inside root with every link on the way followed. A part that does
// not exist is taken as written.
func leadsInside(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	if err != nil {
		return false
	}
	todo := strings.Split(filepath.ToSlash(rel), "/")
	var at []string // where the path has led so far, below root
	for hops := 0; len(todo) > 0; {
		part := todo[0]
		todo = todo[1:]
		switch part {
		case "", ".":
			continue
		case "..":
			if len(at) == 0 {
				return false
			}
			at = at[:len(at)-1]
			continue
		}
		next := filepath.Join(append([]string{root}, append(at, part)...)...)
		fi, err := os.Lstat(next)
		if err != nil || fi.Mode()&os.ModeSymlink == 0 {
			at = append(at, part)
			continue
		}
		if hops++; hops > 40 {
			return false // a loop
		}
		to, err := os.Readlink(next)
		if err != nil || rootedPath(to) {
			return false
		}
		todo = append(strings.Split(filepath.ToSlash(to), "/"), todo...)
	}
	return true
}
