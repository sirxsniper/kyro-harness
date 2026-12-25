package tools

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/picture"
)

// ---- read_file --------------------------------------------------------------

type ReadFile struct{}

func (ReadFile) Name() string { return "read_file" }
func (ReadFile) Description() string {
	return "Read a file: numbered lines, an image, or a PDF as text (needs pdftotext; offset and limit then count pages)."
}
func (ReadFile) Schema() map[string]any {
	return schema([]string{"file_path"}, map[string]any{
		"file_path": map[string]any{"type": "string"},
		"offset":    prop("integer", "0-based first line."),
		"limit":     prop("integer", "Default 2000 lines."),
	})
}

var imageExt = map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp"}

func (ReadFile) Run(ctx context.Context, env *Env, args map[string]any) Result {
	if h := env.host(); h != nil {
		return hostRead(ctx, env, h, args)
	}
	p := Resolve(env.Root, str(args, "file_path"))
	fi, err := os.Stat(p)
	if err != nil {
		return cannotRead(env.Root, p, err)
	}
	if fi.IsDir() {
		return listFolder(env, p)
	}
	if m, ok := imageExt[strings.ToLower(filepath.Ext(p))]; ok {
		b, err := os.ReadFile(p)
		if err != nil {
			return cannotRead(env.Root, p, err)
		}
		if len(b) > 8<<20 {
			return errResult("%s is %d MB; images over 8 MB are not sent", Rel(env.Root, p), len(b)>>20)
		}
		env.State.MarkRead(p)
		env.State.MarkLast(env.Owner, p, "read")
		taken := ownShot(env, p, fi, b)
		b, scaled := picture.Fit(m, b)
		said := fmt.Sprintf("Image %s (%d KB) attached.", Rel(env.Root, p), len(b)>>10)
		if scaled != "" {
			said = fmt.Sprintf("Image %s (%d KB, %s) attached.", Rel(env.Root, p), len(b)>>10, scaled)
		}
		said += taken
		return Result{Content: said, Images: []Image{{MIME: m, Data: b, Note: Rel(env.Root, p)}}, Display: fmt.Sprintf("%s · image", ShowPath(env.Root, p))}
	}
	if strings.ToLower(filepath.Ext(p)) == ".pdf" {
		return readPDF(ctx, env, p, args)
	}
	f, err := os.Open(p)
	if err != nil {
		return cannotRead(env.Root, p, err)
	}
	defer f.Close()
	offset := num(args, "offset", 0)
	limit := num(args, "limit", 2000)
	if limit <= 0 {
		limit = 2000
	}
	// A NUL byte in the first 8 KB means binary, as git judges it. The first
	// line alone is not enough: random or compressed data often has none.
	head := make([]byte, 8000)
	n, _ := io.ReadFull(f, head)
	if bytes.IndexByte(head[:n], 0) >= 0 {
		return errResult("%s looks like a binary file", Rel(env.Root, p))
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return cannotRead(env.Root, p, err)
	}
	var nb *notebookScan
	if strings.ToLower(filepath.Ext(p)) == ".ipynb" {
		nb = &notebookScan{}
	}
	text, shown, total, binary, err := numberLines(f, offset, limit, nb)
	if err != nil {
		return cannotRead(env.Root, p, err)
	}
	if binary {
		return errResult("%s looks like a binary file", Rel(env.Root, p))
	}
	if total > 0 && offset >= total {
		return errResult("%s has %d line%s; offset %d is past the end (offset is 0-based)", Rel(env.Root, p), total, plural(total), offset)
	}
	env.State.MarkRead(p)
	env.State.MarkLast(env.Owner, p, "read")
	if env.Warm != nil {
		env.Warm(p) // likely to be edited next
	}
	return linesResult(ShowPath(env.Root, p), text, shown, total, offset, nb)
}

// numberLines reads r as read_file shows a text file: from line offset
// (from 0), at most limit lines and about readMaxChars, each with its
// number. binary is set when the first line holds a NUL byte.
func numberLines(r io.Reader, offset, limit int, nb *notebookScan) (text string, shown, total int, binary bool, err error) {
	var out strings.Builder
	line := 0
	lr := newLineReader(r, 64<<10, nb)
	for lr.Scan() {
		total++
		if line == 0 && lr.nul {
			return "", 0, total, true, nil
		}
		if line >= offset && shown < limit && out.Len() < readMaxChars {
			t := string(lr.line)
			if len(t) > lineShow {
				t = cutBytes(t, lineShow) + " [line cut]"
			}
			fmt.Fprintf(&out, "%d\t%s\n", line+1, t)
			shown++
		}
		line++
	}
	return out.String(), shown, total, false, lr.Err()
}

// linesResult is read_file's answer for the lines numberLines gave of the
// file shown as show.
func linesResult(show, text string, shown, total, offset int, nb *notebookScan) Result {
	if total == 0 {
		return Result{Content: "(empty file)", Display: show + " · empty"}
	}
	if offset+shown < total {
		text += fmt.Sprintf("\n[showing lines %d-%d of %d; use offset to read more]\n", offset+1, offset+shown, total)
	}
	content := text
	if nb != nil && nb.omitted > 0 {
		content = notebookNote + "\n\n" + content
	}
	display := fmt.Sprintf("%s · %d line%s", show, shown, plural(shown))
	if offset > 0 || offset+shown < total {
		display = fmt.Sprintf("%s · lines %d-%d of %d", show, offset+1, offset+shown, total)
	}
	return Result{Content: content, Display: display}
}

// readMaxChars is about where read_file stops; the note at the end says
// which lines were shown and how to read on.
const readMaxChars = 28000

// ---- write_file -------------------------------------------------------------

type WriteFile struct{}

func (WriteFile) Name() string { return "write_file" }
func (WriteFile) Description() string {
	return "Create a file or replace it whole. An existing file must be read with read_file first (cat does not count); prefer edit for changes."
}
func (WriteFile) Schema() map[string]any {
	return schema([]string{"file_path", "content"}, map[string]any{
		"file_path": map[string]any{"type": "string"},
		"content":   map[string]any{"type": "string"},
	})
}

func (WriteFile) Run(ctx context.Context, env *Env, args map[string]any) Result {
	if h := env.host(); h != nil {
		return hostWrite(ctx, env, h, args)
	}
	p := Resolve(env.Root, str(args, "file_path"))
	real, scratch, linked := scratchPath(env, p)
	if r, refused := scratchOnly(env, scratch); refused {
		return r
	}
	if r, held := heldByPhase(env, p, real, scratch, linked); held {
		return r
	}
	content := str(args, "content")
	old, err := os.ReadFile(p)
	exists := err == nil
	if exists {
		read, unchanged := env.State.ReadUnchanged(p)
		if !read {
			return errResult("%s already exists; read it with read_file before replacing it (cat in the shell does not count); to change part of it, use edit", Rel(env.Root, p))
		}
		if !unchanged {
			return errResult("%s changed since you read it; read it again before writing", Rel(env.Root, p))
		}
		if strings.ToLower(filepath.Ext(p)) == ".ipynb" && writesOmitted(old, content) {
			return errResult("%s: the content holds the markers read_file shows in place of long outputs, so writing it would delete those outputs; change cells with edit instead", Rel(env.Root, p))
		}
		content = keepLineEnds(old, content)
	}
	if msg := checkScriptPorts(env, p, content); msg != "" {
		return errResult("%s", msg)
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return errResult("%s cannot be written: its folder cannot be made: %s", Rel(env.Root, p), sysReason(err))
	}
	mode := os.FileMode(0o644)
	if fi, err := os.Stat(p); err == nil {
		mode = fi.Mode().Perm()
	}
	if err := os.WriteFile(p, []byte(content), mode); err != nil {
		return cannotWrite(env.Root, p, err)
	}
	env.State.MarkRead(p)
	env.State.MarkLast(env.Owner, p, "changed")
	// A file replaced whole shows as the change it made to what was there,
	// as an edit does: the lines it added and removed, and their diff.
	ch := newLineChange(old, []byte(content))
	if !scratch && !readOnlyRole(env) && !IsPlanFile(env.Root, p) && !IsCheckFile(env.Root, p) { // a throwaway file, a plan or a check script is not code to check
		d := changeOf(env.Root, p, ch, []byte(content), !exists)
		d.By = "write_file"
		env.State.MarkChange(p, d)
	}
	lines := countLines(content)
	if !exists {
		return finishChange(ctx, env, p, Result{Content: fmt.Sprintf("Created %s (%d line%s).", Rel(env.Root, p), lines, plural(lines)),
			Change: &FileChange{Path: p, New: []byte(content)}}, nil, false)
	}
	add, del := ch.counts()
	return finishChange(ctx, env, p, Result{Content: fmt.Sprintf("Replaced %s (%d line%s, +%d -%d).", Rel(env.Root, p), lines, plural(lines), add, del),
		Change: &FileChange{Path: p, Old: old, New: []byte(content)}}, ch, false)
}

// countLines is how many lines content has; a last line without its
// newline counts.
func countLines(content string) int {
	lines := strings.Count(content, "\n")
	if content != "" && !strings.HasSuffix(content, "\n") {
		lines++
	}
	return lines
}

// newFileDisplay is the screen's line for a file made: its path, then
// "new, +12 lines", every line of it added.
func newFileDisplay(shown string, lines int) string {
	return fmt.Sprintf("%s · new, +%d line%s", shown, lines, plural(lines))
}

// changeDisplay is the screen's line for a file changed, by an edit or a
// write over it: its path, then the lines added and removed.
func changeDisplay(shown string, add, del int) string {
	return fmt.Sprintf("%s  +%d -%d", shown, add, del)
}

// keepLineEnds is the content write_file writes over old. read_file shows
// no Windows line ends (git's autocrlf, an editor on Windows), so the
// content comes without them: a file that has them keeps them, and only
// the lines that changed differ.
func keepLineEnds(old []byte, content string) string {
	if !strings.Contains(content, "\r") && bytes.Count(old, []byte("\r\n"))*2 > bytes.Count(old, []byte("\n")) {
		return strings.ReplaceAll(content, "\n", "\r\n")
	}
	return content
}

// finishChange completes r, the result of a change to path whose Change
// is set (Old nil for a new file): the formatter has its turn where it is
// on, then one diff of the change as the file now is gives everything the
// result says of it: the counts on its line and where it happened
// ("server.go · in handleLogin · +7 -3"), the diff, for an edit (edited)
// the changed lines the model sees, and the formatter's note; last, what
// the file's language server reports. ch is that diff when the caller has
// it already (nil otherwise); a formatter that changed the file makes a
// new one.
func finishChange(ctx context.Context, env *Env, path string, r Result, ch *lineChange, edited bool) Result {
	f, formatted := formatAfterChange(ctx, env, path, &r)
	if ch == nil || formatted {
		ch = newLineChange(r.Change.Old, r.Change.New)
	}
	shown := ShowPath(env.Root, path)
	if r.Change.Old == nil {
		r.Display = newFileDisplay(shown, countLines(string(r.Change.New)))
	} else {
		add, del := ch.counts()
		r.Display = changeDisplay(shown, add, del)
	}
	if f.name != "" {
		r.Display += " · " + f.name
	}
	r.Diff = ch.diff(diffContext)
	// The lines shown are the file as it is now, after the formatter, so
	// its note asks for a read only of changed lines that are not shown.
	var lines string
	var runs [][2]int
	if edited {
		lines, runs = ch.edited()
	}
	r.Content += lines + f.note(runs)
	if r.Change.Old != nil {
		r.Display = atPlace(r.Display, shown, ch.place(path))
	}
	return withDiagnostics(ctx, env, path, r)
}

// formatChange is what the formatter did to a file after a change.
type formatChange struct {
	name string   // the formatter, when it changed the file's layout
	runs [][2]int // the lines it changed, first and last from 1, as the file is now
	err  error    // why it could not run
}

// formatAfterChange runs the formatter on path after the change r made,
// where formatting after edits is on, and brings r's change up to the file
// as the formatter left it; formatted says it changed the file.
func formatAfterChange(ctx context.Context, env *Env, path string, r *Result) (f formatChange, formatted bool) {
	if !env.Format || r.IsError || IsPlanFile(env.Root, path) || IsCheckFile(env.Root, path) {
		return formatChange{}, false
	}
	// The formatted file counts as read only if the file did before:
	// an edit of a file never read with read_file leaves it unread.
	_, fresh := env.State.ReadUnchanged(path)
	name, changed, err := formatFile(ctx, env, path)
	if err != nil {
		return formatChange{err: err}, false
	}
	if !changed {
		return formatChange{}, false
	}
	now, _ := os.ReadFile(path)
	if fresh {
		env.State.MarkRead(path)
	}
	f = formatChange{name: name}
	if r.Change != nil {
		f.runs = changedLines(r.Change.New, now)
		r.Change.New = now
	}
	return f, true
}

// note tells the model what the formatter did. The lines it changed are to
// be read again before the next edit, unless the result shows them all as
// the formatter left them: shown is the lines it shows, each range [lo, hi)
// counted from 0.
func (f formatChange) note(shown [][2]int) string {
	switch {
	case f.err != nil:
		return "\n\n" + f.err.Error()
	case f.name == "":
		return ""
	case len(f.runs) > 0 && allShown(f.runs, shown):
		return "\n\nFormatted with " + f.name + ", which changed its layout; the lines above are as it left them."
	}
	where := "the lines again before editing them"
	if len(f.runs) > 0 {
		a, b := f.runs[0][0], f.runs[len(f.runs)-1][1]
		if a == b {
			where = fmt.Sprintf("line %d again before editing it", a)
		} else {
			where = fmt.Sprintf("lines %d-%d again before editing them", a, b)
		}
	}
	return "\n\nFormatted with " + f.name + ", which changed its layout: read " + where + "."
}

// allShown reports whether every line of runs (first and last, from 1) is
// in one of the ranges shown ([lo, hi), from 0).
func allShown(runs, shown [][2]int) bool {
	for _, r := range runs {
		in := false
		for _, s := range shown {
			if s[0] < r[0] && r[1] <= s[1] {
				in = true
				break
			}
		}
		if !in {
			return false
		}
	}
	return true
}

// withDiagnostics adds what the file's language server reports after a
// change: the problem lines for the model, with what to do about them, and
// their number on screen.
func withDiagnostics(ctx context.Context, env *Env, path string, r Result) Result {
	if env.Diagnose == nil || r.IsError {
		return r
	}
	summary, n := env.Diagnose(ctx, path)
	if n < 0 {
		return r
	}
	if summary != "" {
		r.Content += "\n\n" + summary
	}
	if n > 0 {
		r.Content += "\n" + problemsNote
	}
	if n == 0 {
		r.Display += " · no problems"
	} else {
		r.Display += fmt.Sprintf(" · %d problem%s", n, plural(n))
	}
	return r
}

// problemsNote follows the problems the language server lists after a
// change.
const problemsNote = "Fix the ones your change caused before going on."

// ---- edit -------------------------------------------------------------------

type Edit struct{}

func (Edit) Name() string { return "edit" }
func (Edit) Description() string {
	return "Replace exact text in a file read with read_file (cat does not count). old_string must match once unless replace_all, indentation included: copy it from read_file without the line numbers. An empty old_string creates a new file."
}
func (Edit) Schema() map[string]any {
	return schema([]string{"file_path"}, map[string]any{
		"file_path":   map[string]any{"type": "string"},
		"old_string":  map[string]any{"type": "string"},
		"new_string":  map[string]any{"type": "string"},
		"replace_all": map[string]any{"type": "boolean"},
		"edits": map[string]any{
			"type":        "array",
			"description": "Several changes to the one file named by file_path, in order, all or none, instead of old_string and new_string (leave those out).",
			"items": map[string]any{"type": "object", "properties": map[string]any{
				"old_string":  map[string]any{"type": "string"},
				"new_string":  map[string]any{"type": "string"},
				"replace_all": map[string]any{"type": "boolean"},
			}, "required": []string{"old_string", "new_string"}},
		},
	})
}

func (Edit) Run(ctx context.Context, env *Env, args map[string]any) Result {
	if h := env.host(); h != nil {
		return hostEdit(ctx, env, h, args)
	}
	p := Resolve(env.Root, str(args, "file_path"))
	list := EditList(args)
	if len(list) == 0 {
		return errResult("give old_string and new_string, or edits: a list of them")
	}
	create := len(list) == 1 && list[0].Old == ""
	if !create {
		// A file that is not there is a wrong path, whatever the phase.
		if _, err := os.Stat(p); errors.Is(err, fs.ErrNotExist) {
			return errResult("%s does not exist: give the path of the file to change%s.", Rel(env.Root, p), lastFileHint(env, p))
		}
	}
	real, scratch, linked := scratchPath(env, p)
	if r, refused := scratchOnly(env, scratch); refused {
		return r
	}
	if r, held := heldByPhase(env, p, real, scratch, linked); held {
		return r
	}
	if create {
		if _, err := os.Stat(p); err == nil {
			return errResult("%s already exists; give old_string to change it", Rel(env.Root, p))
		}
		return WriteFile{}.Run(ctx, env, map[string]any{"file_path": p, "content": list[0].New})
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return cannotRead(env.Root, p, err)
	}
	rel := Rel(env.Root, p)
	// A file not read with read_file, or changed since, may still be edited
	// where each old_string is in it exactly, once: such an edit changes only
	// the text the model quoted. Anything looser needs the file read first.
	read, unchanged := env.State.ReadUnchanged(p)
	stale := staleNote(rel, read, unchanged)
	out, total, hows, fail := applyEdits(list, b, rel, stale)
	if fail != nil {
		return *fail
	}
	if msg := checkScriptPorts(env, p, out); msg != "" {
		return errResult("%s", msg)
	}
	fi, _ := os.Stat(p)
	if err := os.WriteFile(p, []byte(out), fi.Mode().Perm()); err != nil {
		return cannotWrite(env.Root, p, err)
	}
	if stale == "" {
		env.State.MarkRead(p)
	}
	env.State.MarkLast(env.Owner, p, "changed")
	if !scratch && !readOnlyRole(env) && !IsPlanFile(env.Root, p) && !IsCheckFile(env.Root, p) {
		markFile(env, p, b, []byte(out), false)
	}
	content := fmt.Sprintf("Edited %s (%d replacement%s).", rel, total, plural(total))
	if len(hows) > 0 {
		content += " Note: " + strings.Join(hows, "; ") + "."
	}
	return finishChange(ctx, env, p, Result{Content: content, Change: &FileChange{Path: p, Old: b, New: []byte(out)}}, nil, true)
}

// staleNote is why an edit of the file shown as rel must match exactly:
// it was not read with read_file, or changed since; "" when neither.
func staleNote(rel string, read, unchanged bool) string {
	switch {
	case !read:
		return fmt.Sprintf("%s was not read with read_file, and old_string does not match it exactly: read it with read_file before editing it. Kyro tracks reads only through read_file (what cat, sed or grep printed in the shell does not count)", rel)
	case !unchanged:
		return fmt.Sprintf("%s changed since you read it; read it again before editing", rel)
	}
	return ""
}

// applyEdits makes the edits of list to b, the file shown as rel, in
// order, all or none; stale says why an edit must match exactly once ("" when
// the file was read and has not changed since). fail is the answer when one
// cannot be made.
func applyEdits(list []EditSpec, b []byte, rel, stale string) (out string, total int, hows []string, fail *Result) {
	failed := func(format string, a ...any) *Result {
		r := errResult(format, a...)
		return &r
	}
	s := string(b)
	// earlier says whether edit i missed because an earlier edit of this
	// call changed its text: it is in the file, but no longer in s.
	earlier := func(i int, old string) bool {
		return i > 0 && !strings.Contains(s, old) && strings.Contains(string(b), old)
	}
	earlierErr := func(i int) *Result {
		return failed("edit %d of %d: its text was changed by an earlier edit of this call. Nothing was changed.", i+1, len(list))
	}
	for i, e := range list {
		which := ""
		if len(list) > 1 {
			which = fmt.Sprintf("edit %d of %d: ", i+1, len(list))
		}
		nothing := ""
		if len(list) > 1 {
			nothing = " Nothing was changed."
		}
		if e.Old == "" {
			return "", 0, nil, failed("%sold_string is empty; only a single edit may create a file.%s", which, nothing)
		}
		if e.Old == e.New {
			return "", 0, nil, failed("%sold_string and new_string are the same; nothing to change.%s", which, nothing)
		}
		if stale != "" && (e.All || strings.Count(s, e.Old) != 1) {
			if earlier(i, e.Old) {
				return "", 0, nil, earlierErr(i)
			}
			return "", 0, nil, failed("%s", stale)
		}
		out, n, how, err := applyEdit(s, e.Old, e.New, e.All, string(b))
		if err != nil {
			if earlier(i, e.Old) {
				return "", 0, nil, earlierErr(i)
			}
			// The file comes first, so a screen that names it already
			// goes on from it.
			return "", 0, nil, failed("%s: %s%v%s", rel, which, err, nothing)
		}
		s = out
		total += n
		if how != "" {
			hows = append(hows, strings.TrimSuffix(which, ": ")+how)
		}
	}
	return s, total, hows, nil
}

// editedShow is the most lines an edit result shows of the file as it is
// now; a larger change gives only its line range.
const editedShow = 15

// editedLines shows the lines an edit changed as they are now, each run
// with a line around it, numbered as read_file numbers them, so the next
// edit needs no read; shown is those lines, each range [lo, hi) counted
// from 0. A large change gives where it is instead, and shows none.
func editedLines(old, now []byte) (text string, shown [][2]int) {
	return newLineChange(old, now).edited()
}

// edited is editedLines for this change.
func (c *lineChange) edited() (text string, shown [][2]int) {
	runs, add, del := c.runs()
	nl := c.bl
	if len(runs) == 0 || len(nl) == 0 {
		return "", nil
	}
	// Each run with its context, runs that touch merged into one.
	for _, r := range runs {
		lo, hi := max(0, r[0]-1), min(len(nl), r[1]+1)
		if k := len(shown) - 1; k >= 0 && lo <= shown[k][1] {
			shown[k][1] = max(shown[k][1], hi)
			continue
		}
		shown = append(shown, [2]int{lo, hi})
	}
	count := 0
	for _, r := range shown {
		count += r[1] - r[0]
	}
	first, last := shown[0][0]+1, shown[len(shown)-1][1]
	var b strings.Builder
	for _, r := range shown {
		if r[1] <= r[0] {
			continue
		}
		if r[1]-r[0] == 1 {
			fmt.Fprintf(&b, "\n\nLine %d now:", r[0]+1)
		} else {
			fmt.Fprintf(&b, "\n\nLines %d-%d now:", r[0]+1, r[1])
		}
		for i := r[0]; i < r[1]; i++ {
			t := strings.TrimSuffix(nl[i], "\r")
			if len(t) > 2000 {
				t = cutBytes(t, 2000) + " [line cut]"
			}
			fmt.Fprintf(&b, "\n%d\t%s", i+1, t)
		}
	}
	if count <= editedShow && b.Len() <= 3000 {
		return b.String(), shown
	}
	n := max(add, del)
	return fmt.Sprintf(" (%d line%s changed, lines %d-%d; read_file them to see them)", n, plural(n), first, last), nil
}

// changedRuns lists where now differs from old: each run of changed lines
// as a range [lo, hi) of the lines of now (empty where lines were only
// removed), and how many lines were added and removed in all.
func changedRuns(old, now []byte) (runs [][2]int, add, del int) {
	return newLineChange(old, now).runs()
}

// runs is changedRuns for this change.
func (c *lineChange) runs() (runs [][2]int, add, del int) {
	ops := c.ops
	for k := 0; k < len(ops); {
		if ops[k].kind == ' ' {
			k++
			continue
		}
		lo := ops[k].b
		hi := lo
		for ; k < len(ops) && ops[k].kind != ' '; k++ {
			if ops[k].kind == '+' {
				hi = max(hi, ops[k].b+1)
				add++
			} else {
				del++
			}
		}
		runs = append(runs, [2]int{lo, hi})
	}
	return runs, add, del
}

// changedLines is each run of lines of now that differ from old, as its
// first and last line from 1. Where lines were only removed, the run is the
// line after the gap, or the last line.
func changedLines(old, now []byte) [][2]int {
	c := newLineChange(old, now)
	runs, _, _ := c.runs()
	n := len(c.bl)
	if n == 0 {
		return nil
	}
	out := make([][2]int, 0, len(runs))
	for _, r := range runs {
		out = append(out, [2]int{min(r[0]+1, n), min(max(r[1], r[0]+1), n)})
	}
	return out
}

// readOnlyRole reports whether the tools run for a subagent whose work
// changes nothing in the project: a reviewer, a critic, an explorer or a
// bench's judge.
func readOnlyRole(env *Env) bool {
	switch env.Sub {
	case "reviewer", "critic", "explorer", "judge":
		return true
	}
	return false
}

// scratchOnly refuses a write or an edit by a reviewer, critic or explorer
// anywhere but the scratch folder, judged where the path really leads:
// they write throwaway scripts there, and change nothing in the project.
func scratchOnly(env *Env, scratch bool) (Result, bool) {
	if !readOnlyRole(env) || scratch {
		return Result{}, false
	}
	return errResult("the %s changes nothing in the project; write throwaway files under $KYRO_TMP", env.Sub), true
}

// scratchPath says whether p is a throwaway file in Kyro's scratch folder
// ($KYRO_TMP), judged on real: p with every link on its way followed, as
// far as it exists. A link in the scratch folder can lead into the
// project, so the path as written proves nothing. Nor does a file with
// other names (a hard link, made by ln, cp -l or uv): a write to it
// changes the file under each name, and one of them may be in the
// project. linked says that is why a file in the scratch folder is not
// scratch.
func scratchPath(env *Env, p string) (real string, ok, linked bool) {
	real, known := realFilePath(p)
	if !known {
		return p, false, false
	}
	scratch, err := filepath.EvalSymlinks(ScratchDir(env))
	if err != nil || !within(scratch, real) {
		return real, false, false
	}
	if fi, err := os.Stat(real); err == nil && fi.Mode().IsRegular() && linkCount(real, fi) > 1 {
		return real, false, true
	}
	return real, true, false
}

// lastFileHint names the file this agent read or changed most recently,
// for an edit whose path is in none of the project's folders: more often a
// slip (a word such as "unused" given as the path) than a wrong name in a
// real folder.
func lastFileHint(env *Env, p string) string {
	if dir := filepath.Dir(p); within(env.Root, dir) && !sameDir(env.Root, dir) {
		if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
			return ""
		}
	}
	last, how := env.State.LastFile(env.Owner)
	if last == "" || last == p {
		return ""
	}
	if _, err := os.Stat(last); err != nil {
		return ""
	}
	return fmt.Sprintf(" (the file you %s last is %s)", how, Rel(env.Root, last))
}

// sameDir reports whether a and b are one folder by the system's rules for
// case: filepath.Rel ignores case on Windows, so D:\test and d:/test are
// one folder there.
func sameDir(a, b string) bool {
	rel, err := filepath.Rel(a, b)
	return err == nil && rel == "."
}

// within reports whether p is dir or inside it; both are clean paths.
func within(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// realFilePath is p with every link on its way followed, one part at a
// time as the system follows them when the file is opened: a ".." in a
// link's target goes up from where the link leads, not from where the link
// is, so the target is never tidied as text. A link that leads nowhere is
// followed to where it points, since a write through it lands there, and
// the parts not there yet are joined on as written. known is false when p
// cannot be followed (a loop of links, a folder that cannot be read, a ".."
// past a part that is not there, a Windows target with a "..", or with a
// drive but no folder or a folder but no drive).
func realFilePath(p string) (real string, known bool) {
	p = filepath.Clean(p)
	if !filepath.IsAbs(p) {
		return p, false
	}
	vol := filepath.VolumeName(p)
	dest := vol + string(filepath.Separator) // no links in it, ever
	todo := pathParts(p[len(vol):])
	for links := 0; len(todo) > 0; {
		part := todo[0]
		todo = todo[1:]
		switch part {
		case ".":
			continue
		case "..":
			dest = filepath.Dir(dest) // dest has no links, so this is where ".." leads
			continue
		}
		next := filepath.Join(dest, part)
		fi, err := os.Lstat(next)
		if errors.Is(err, fs.ErrNotExist) {
			// Not there yet: a write makes it as written, and nothing can
			// be opened through a ".." under a folder that is not there.
			for _, r := range todo {
				if r == ".." {
					return p, false
				}
			}
			return filepath.Join(append([]string{longPath(dest), part}, todo...)...), true
		}
		if err != nil {
			return p, false
		}
		if fi.Mode()&fs.ModeSymlink == 0 {
			if !fi.IsDir() && len(todo) > 0 {
				return p, false // a file on the way: nothing is opened under it
			}
			dest = next
			continue
		}
		if links++; links > 255 {
			return p, false
		}
		target, err := os.Readlink(next)
		if err != nil {
			return p, false
		}
		switch {
		case runtime.GOOS == "windows" && slices.Contains(pathParts(target), ".."):
			// Windows may take a ".." in a target as text, from the
			// link's path as opened, rather than from where it leads.
			return p, false
		case filepath.IsAbs(target):
			v := filepath.VolumeName(target)
			dest, target = v+string(filepath.Separator), target[len(v):]
		case filepath.VolumeName(target) != "" || target != "" && os.IsPathSeparator(target[0]):
			// Windows: where `C:x` or `\x` leads depends on the current
			// drive or folder.
			return p, false
		}
		// A relative target goes on from the link's folder, which is dest.
		todo = append(pathParts(target), todo...)
	}
	return longPath(dest), true
}

// pathParts splits p at its separators, leaving out empty parts.
func pathParts(p string) []string {
	return strings.FieldsFunc(p, func(r rune) bool { return r < 0x80 && os.IsPathSeparator(uint8(r)) })
}

// longPath is dest, a path that is there with no links in it, spelt as
// filepath.EvalSymlinks spells it: on Windows, with each name's own case
// and its long form for a short one (RUNNER~1), as the scratch folder is
// compared.
func longPath(dest string) string {
	if r, err := filepath.EvalSymlinks(dest); err == nil {
		return r
	}
	return dest
}

// inRoot is real, a path with its links followed, spelt from the project
// root as Kyro has it when it is inside the project: the plan and check
// file tests compare paths with that spelling.
func inRoot(env *Env, real string) string {
	root, err := filepath.EvalSymlinks(env.Root)
	if err != nil || !within(root, real) {
		return real
	}
	rel, _ := filepath.Rel(root, real)
	return filepath.Join(env.Root, rel)
}

// diffCounts counts the lines really added and removed between two versions.
func diffCounts(a, b []byte) (add, del int) {
	return newLineChange(a, b).counts()
}

// lineChange is the diff of one change to a file, found once and read for
// everything a result says of the change: the lines added and removed
// (counts), the diff the screen shows (diff), the changed lines the model
// sees after an edit (edited) and the declaration the change is in
// (place). An edit or a write used to run the diff three or four times
// over for those.
type lineChange struct {
	al, bl []string // the lines before and after
	ops    []diffOp
	big    bool // too large for the longest common subsequence: all removed, all added
}

// newLineChange is the diff of old to now.
func newLineChange(old, now []byte) *lineChange {
	c := &lineChange{al: splitLines(old), bl: splitLines(now)}
	c.ops, c.big = diffOpsOf(c.al, c.bl)
	return c
}

// counts is how many lines the change added and removed.
func (c *lineChange) counts() (add, del int) {
	for _, o := range c.ops {
		switch o.kind {
		case '+':
			add++
		case '-':
			del++
		}
	}
	return add, del
}

// diffOp is one line of a diff: ' ' kept, '-' removed, '+' added, with its
// index in the old (a) or new (b) version.
type diffOp struct {
	kind byte
	a, b int
}

// diffCells is the most cells the longest common subsequence of a diff may
// take: the lines left in the middle of one version, after the start and
// the end the two share, times those of the other. A bigger change falls
// back to "all removed, all added".
const diffCells = 400000

// diffMiddle is how many lines two versions share at their start and then,
// of what is left, at their end.
func diffMiddle(al, bl []string) (pre, suf int) {
	for pre < len(al) && pre < len(bl) && al[pre] == bl[pre] {
		pre++
	}
	for suf < len(al)-pre && suf < len(bl)-pre && al[len(al)-1-suf] == bl[len(bl)-1-suf] {
		suf++
	}
	return pre, suf
}

// lcsTable is the longest common subsequence table of A and B, in one
// piece: cell i*(len(B)+1)+j is the length for A[i:] and B[j:].
func lcsTable(A, B []string) []int32 {
	n, m := len(A), len(B)
	w := m + 1
	lcs := make([]int32, (n+1)*w)
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if A[i] == B[j] {
				lcs[i*w+j] = lcs[(i+1)*w+j+1] + 1
			} else if lcs[(i+1)*w+j] >= lcs[i*w+j+1] {
				lcs[i*w+j] = lcs[(i+1)*w+j]
			} else {
				lcs[i*w+j] = lcs[i*w+j+1]
			}
		}
	}
	return lcs
}

// diffOps finds the smallest set of added and removed lines (longest common
// subsequence on the part that differs; very large changes fall back to
// "all removed, all added").
func diffOps(al, bl []string) []diffOp {
	ops, _ := diffOpsOf(al, bl)
	return ops
}

// diffOpsOf is diffOps, saying too whether the change was too large for
// the longest common subsequence and fell back to "all removed, all added".
func diffOpsOf(al, bl []string) (ops []diffOp, big bool) {
	pre, suf := diffMiddle(al, bl)
	ops = make([]diffOp, 0, len(al)+len(bl)-pre-suf)
	for i := 0; i < pre; i++ {
		ops = append(ops, diffOp{' ', i, i})
	}
	A, B := al[pre:len(al)-suf], bl[pre:len(bl)-suf]
	if len(A)*len(B) <= diffCells {
		n, m := len(A), len(B)
		lcs, w := lcsTable(A, B), m+1
		i, j := 0, 0
		for i < n || j < m {
			switch {
			case i < n && j < m && A[i] == B[j]:
				ops = append(ops, diffOp{' ', pre + i, pre + j})
				i++
				j++
			case i < n && (j == m || lcs[(i+1)*w+j] >= lcs[i*w+j+1]):
				ops = append(ops, diffOp{'-', pre + i, pre + j})
				i++
			default:
				ops = append(ops, diffOp{'+', pre + i, pre + j})
				j++
			}
		}
	} else {
		big = true
		for i := range A {
			ops = append(ops, diffOp{'-', pre + i, pre})
		}
		for j := range B {
			ops = append(ops, diffOp{'+', pre + len(A), pre + j})
		}
	}
	for k := 0; k < suf; k++ {
		ops = append(ops, diffOp{' ', len(al) - suf + k, len(bl) - suf + k})
	}
	return ops, big
}

// SameTokens marks the tokens two versions of a line keep, found by the
// diff that finds a change's lines (diffOps) run on tokens instead: what
// is not marked is what changed. The screen lights those words. It walks
// the same table as diffOps without writing the diff out, as the screen
// compares many lines at a time.
func SameTokens(a, b []string) (inA, inB []bool) {
	inA, inB = make([]bool, len(a)), make([]bool, len(b))
	pre, suf := diffMiddle(a, b)
	for k := 0; k < pre; k++ {
		inA[k], inB[k] = true, true
	}
	for k := 1; k <= suf; k++ {
		inA[len(a)-k], inB[len(b)-k] = true, true
	}
	A, B := a[pre:len(a)-suf], b[pre:len(b)-suf]
	if len(A)*len(B) > diffCells {
		return inA, inB
	}
	lcs, w := lcsTable(A, B), len(B)+1
	for i, j := 0, 0; i < len(A) && j < len(B); {
		switch {
		case A[i] == B[j]:
			inA[pre+i], inB[pre+j] = true, true
			i++
			j++
		case lcs[(i+1)*w+j] >= lcs[i*w+j+1]:
			i++
		default:
			j++
		}
	}
	return inA, inB
}

func nIf(all bool, n int) int {
	if all {
		return n
	}
	return 1
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// diffContext is how many unchanged lines a change's diff shows on each
// side of it on screen, as git and Claude Code show them. Changes closer
// than twice that share their context and are one part of the diff.
const diffContext = 3

// lineDiff shows changed lines with line numbers and ctxLines of context
// around each change; far-apart changes are separated by "…".
func lineDiff(a, b []byte, ctxLines int) string {
	return newLineChange(a, b).diff(ctxLines)
}

// diff is lineDiff for this change.
func (c *lineChange) diff(ctxLines int) string {
	al, bl, ops := c.al, c.bl, c.ops
	show := make([]bool, len(ops))
	for k, o := range ops {
		if o.kind != ' ' {
			for d := max(0, k-ctxLines); d <= min(len(ops)-1, k+ctxLines); d++ {
				show[d] = true
			}
		}
	}
	var out strings.Builder
	const maxChanged = 80
	changed, last := 0, -2
	for k, o := range ops {
		if !show[k] {
			continue
		}
		if last >= 0 && k != last+1 {
			out.WriteString(" … \n")
		}
		last = k
		switch o.kind {
		case ' ':
			fmt.Fprintf(&out, " %d %s\n", o.b+1, bl[o.b])
		case '-':
			changed++
			if changed <= maxChanged {
				fmt.Fprintf(&out, "-%d %s\n", o.a+1, al[o.a])
			}
		case '+':
			changed++
			if changed <= maxChanged {
				fmt.Fprintf(&out, "+%d %s\n", o.b+1, bl[o.b])
			}
		}
	}
	if changed > maxChanged {
		fmt.Fprintf(&out, " … %d more changed lines\n", changed-maxChanged)
	}
	return strings.TrimRight(out.String(), "\n")
}

func splitLines(b []byte) []string {
	if len(b) == 0 {
		return nil
	}
	s := strings.TrimSuffix(string(b), "\n")
	return strings.Split(s, "\n")
}

// ---- glob -------------------------------------------------------------------

type Glob struct{}

func (Glob) Name() string { return "glob" }
func (Glob) Description() string {
	return "Find files by pattern (**/*.go; ** spans folders), newest first, at most 100. Skips .git, node_modules and the like, and git-ignored files unless nothing else matches."
}
func (Glob) Schema() map[string]any {
	return schema([]string{"pattern"}, map[string]any{
		"pattern": map[string]any{"type": "string"},
		"path":    map[string]any{"type": "string"},
	})
}

// SkipDirs are folders search tools never walk into.
var SkipDirs = map[string]bool{".git": true, "node_modules": true, ".venv": true, "venv": true, "__pycache__": true, ".next": true, ".nuxt": true, "dist": false, "target": true, ".cache": true, ".idea": true, ".vscode": false, "vendor": false, ".kyro": false, ".svn": true, ".hg": true,
	".tox": true, ".mypy_cache": true, ".pytest_cache": true, ".ruff_cache": true, ".gradle": true}

func (Glob) Run(ctx context.Context, env *Env, args map[string]any) Result {
	if h := env.host(); h != nil {
		return hostGlob(ctx, env, h, args)
	}
	base := Resolve(env.Root, str(args, "path"))
	pat := str(args, "pattern")
	if pat == "" {
		return errResult("pattern is required")
	}
	if r, bad := missingPath(env, args, base); bad {
		return r
	}
	re, err := globRegexp(pat)
	if err != nil {
		return errResult("bad pattern: %v", err)
	}
	type hit struct {
		path string
		mod  int64
	}
	// walk lists the files that match, leaving out the folders search
	// tools skip and, with an ignorer, what the ignore files leave out.
	// Hidden files and folders are kept: .github/workflows must match.
	walk := func(ig *ignorer) []hit {
		var hits []hit
		filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if d.IsDir() {
				if p == base {
					return nil
				}
				if SkipDirs[d.Name()] || ig.ignored(p, true) {
					return filepath.SkipDir
				}
				ig.enter(p)
				return nil
			}
			if ig.ignored(p, false) {
				return nil
			}
			rel, _ := filepath.Rel(base, p)
			rel = filepath.ToSlash(rel)
			if re.MatchString(rel) || (!strings.Contains(pat, "/") && re.MatchString(filepath.Base(rel))) {
				var mod int64
				if fi, err := d.Info(); err == nil {
					mod = fi.ModTime().UnixNano()
				}
				hits = append(hits, hit{p, mod})
			}
			return nil
		})
		return hits
	}
	hits := walk(newIgnorer(base))
	ignored := false
	if len(hits) == 0 {
		// Build output and caches are git-ignored; when nothing else
		// matches they are what was asked for.
		hits = walk(nil)
		ignored = len(hits) > 0
	}
	sort.Slice(hits, func(i, j int) bool { return hits[i].mod > hits[j].mod })
	total := len(hits)
	if len(hits) > 100 {
		hits = hits[:100]
	}
	if total == 0 {
		return Result{Content: "No files match " + pat, Display: "no matches"}
	}
	var out strings.Builder
	if ignored {
		out.WriteString("No tracked files match; these git-ignored ones do:\n")
	}
	for _, h := range hits {
		out.WriteString(Rel(env.Root, h.path))
		out.WriteByte('\n')
	}
	if total > 100 {
		fmt.Fprintf(&out, "[%d more not shown; narrow the pattern]\n", total-100)
	}
	display := pat + " · " + countText(total, "file", "files")
	if ignored {
		display = pat + " · " + countText(total, "git-ignored file", "git-ignored files")
	}
	return Result{Content: out.String(), Display: display}
}

// folderShow is the most entries read_file lists of a folder.
const folderShow = 200

// listFolder is read_file's answer for a folder: its folders first, then
// its files with their sizes, leaving out what glob skips. Nothing in it
// counts as read.
func listFolder(env *Env, dir string) Result {
	rel := Rel(env.Root, dir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return errResult("%s cannot be listed: %s", rel, sysReason(err))
	}
	ig := newIgnorer(dir)
	type entry struct {
		name string
		dir  bool
		size int64
		link bool
	}
	var list []entry
	left := 0
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		fi, err := os.Stat(p) // a link is listed as what it leads to
		if err != nil {
			fi, err = os.Lstat(p)
			if err != nil {
				continue
			}
		}
		isDir := fi.IsDir()
		if isDir && SkipDirs[e.Name()] || ig.ignored(p, isDir) {
			left++
			continue
		}
		list = append(list, entry{e.Name(), isDir, fi.Size(), e.Type()&fs.ModeSymlink != 0})
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].dir != list[j].dir {
			return list[i].dir
		}
		return list[i].name < list[j].name
	})
	name := strings.TrimSuffix(filepath.ToSlash(rel), "/") + "/"
	count := countText(len(list), "entry", "entries")
	var b strings.Builder
	fmt.Fprintf(&b, "%s is a folder holding %s:\n", name, count)
	for i, e := range list {
		if i == folderShow {
			fmt.Fprintf(&b, "[%d more not shown; use glob]\n", len(list)-folderShow)
			break
		}
		line := e.name
		if e.dir {
			line += "/"
		}
		if e.link {
			line += " (link)"
		}
		if !e.dir {
			line += "  " + sizeText(e.size)
		}
		b.WriteString(line + "\n")
	}
	if len(list) == 0 {
		b.WriteString("(nothing)\n")
	}
	if left > 0 {
		fmt.Fprintf(&b, "[%d left out: folders search tools skip, and git-ignored files]\n", left)
	}
	return Result{Content: b.String(), Display: ShowPath(env.Root, dir) + " · folder · " + count}
}

// sizeText writes a file size the short way: 812 B, 4.2 KB, 1.3 MB.
func sizeText(n int64) string {
	switch {
	case n < 1000:
		return fmt.Sprintf("%d B", n)
	case n < 1000*1000:
		return fmt.Sprintf("%.1f KB", float64(n)/1000)
	case n < 1000*1000*1000:
		return fmt.Sprintf("%.1f MB", float64(n)/1e6)
	}
	return fmt.Sprintf("%.1f GB", float64(n)/1e9)
}

// GlobMatch reports whether a slash-separated path relative to the project
// matches a pattern of the glob tool (**, *, ?, {a,b}); a pattern without a
// slash also matches the file's name in any folder.
func GlobMatch(pattern, rel string) bool {
	re, err := globRegexp(pattern)
	if err != nil {
		return false
	}
	rel = strings.TrimPrefix(rel, "./")
	return re.MatchString(rel) || (!strings.Contains(pattern, "/") && re.MatchString(path.Base(rel)))
}

func globRegexp(pat string) (*regexp.Regexp, error) {
	var b strings.Builder
	b.WriteString("^")
	inBrace := false
	for i := 0; i < len(pat); i++ {
		c := pat[i]
		switch c {
		case '*':
			if i+1 < len(pat) && pat[i+1] == '*' {
				i++
				if i+1 < len(pat) && pat[i+1] == '/' {
					i++
					b.WriteString("(?:.*/)?")
				} else {
					b.WriteString(".*")
				}
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		case '{':
			inBrace = true
			b.WriteString("(?:")
		case '}':
			if inBrace {
				inBrace = false
				b.WriteString(")")
			} else {
				b.WriteString(`\}`)
			}
		case ',':
			if inBrace {
				b.WriteString("|")
			} else {
				b.WriteString(",")
			}
		case '[':
			j := strings.IndexByte(pat[i:], ']')
			if j < 0 {
				b.WriteString(`\[`)
			} else {
				b.WriteString(pat[i : i+j+1])
				i += j
			}
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	return regexp.Compile(b.String())
}

// mimeOf guesses a MIME type from a file name.
func mimeOf(p string) string {
	if m := mime.TypeByExtension(filepath.Ext(p)); m != "" {
		return m
	}
	return "application/octet-stream"
}
