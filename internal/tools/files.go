package tools

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// ---- read_file --------------------------------------------------------------

type ReadFile struct{}

func (ReadFile) Name() string { return "read_file" }
func (ReadFile) Description() string {
	return "Read a file: text with line numbers, or an image. Use offset and limit for large files."
}
func (ReadFile) Schema() map[string]any {
	return schema([]string{"file_path"}, map[string]any{
		"file_path": prop("string", "Absolute, or relative to the project."),
		"offset":    prop("integer", "0-based first line."),
		"limit":     prop("integer", "Lines to read (default 2000)."),
	})
}

var imageExt = map[string]string{".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp"}

func (ReadFile) Run(ctx context.Context, env *Env, args map[string]any) Result {
	p := Resolve(env.Root, str(args, "file_path"))
	fi, err := os.Stat(p)
	if err != nil {
		return errResult("cannot read %s: %v", Rel(env.Root, p), err)
	}
	if fi.IsDir() {
		return errResult("%s is a folder; use glob to list files", Rel(env.Root, p))
	}
	if m, ok := imageExt[strings.ToLower(filepath.Ext(p))]; ok {
		b, err := os.ReadFile(p)
		if err != nil {
			return errResult("cannot read %s: %v", Rel(env.Root, p), err)
		}
		if len(b) > 8<<20 {
			return errResult("%s is %d MB; images over 8 MB are not sent", Rel(env.Root, p), len(b)>>20)
		}
		env.State.MarkRead(p)
		return Result{Content: fmt.Sprintf("Image %s (%d KB) attached.", Rel(env.Root, p), len(b)>>10), Images: []Image{{MIME: m, Data: b, Note: Rel(env.Root, p)}}, Display: fmt.Sprintf("%s · image", Rel(env.Root, p))}
	}
	if strings.ToLower(filepath.Ext(p)) == ".pdf" {
		return errResult("reading PDF files is not supported yet")
	}
	f, err := os.Open(p)
	if err != nil {
		return errResult("cannot read %s: %v", Rel(env.Root, p), err)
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
		return errResult("cannot read %s: %v", Rel(env.Root, p), err)
	}
	var out strings.Builder
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64<<10), 8<<20)
	line, shown, total := 0, 0, 0
	binary := false
	for sc.Scan() {
		total++
		t := sc.Text()
		if line == 0 && bytes.IndexByte([]byte(t), 0) >= 0 {
			binary = true
			break
		}
		if line >= offset && shown < limit && out.Len() < readMaxChars {
			if len(t) > 2000 {
				t = cutBytes(t, 2000) + " [line cut]"
			}
			fmt.Fprintf(&out, "%6d\t%s\n", line+1, t)
			shown++
		}
		line++
	}
	if binary {
		return errResult("%s looks like a binary file", Rel(env.Root, p))
	}
	env.State.MarkRead(p)
	if env.Warm != nil {
		env.Warm(p) // likely to be edited next
	}
	if total == 0 {
		return Result{Content: "(empty file)", Display: Rel(env.Root, p) + " · empty"}
	}
	if offset+shown < total {
		fmt.Fprintf(&out, "\n[showing lines %d-%d of %d; use offset to read more]\n", offset+1, offset+shown, total)
	}
	return Result{Content: out.String(), Display: fmt.Sprintf("%s · %d line%s", Rel(env.Root, p), shown, plural(shown))}
}

// readMaxChars is about where read_file stops; the note at the end says
// which lines were shown and how to read on.
const readMaxChars = 28000

// ---- write_file -------------------------------------------------------------

type WriteFile struct{}

func (WriteFile) Name() string { return "write_file" }
func (WriteFile) Description() string {
	return "Create a file or replace all of it. Read an existing file first; prefer edit for changes."
}
func (WriteFile) Schema() map[string]any {
	return schema([]string{"file_path", "content"}, map[string]any{
		"file_path": prop("string", "Absolute, or relative to the project."),
		"content":   prop("string", "The whole content."),
	})
}

func (WriteFile) Run(ctx context.Context, env *Env, args map[string]any) Result {
	p := Resolve(env.Root, str(args, "file_path"))
	if r, held := heldByPhase(env, p); held {
		return r
	}
	content := str(args, "content")
	old, err := os.ReadFile(p)
	exists := err == nil
	if exists {
		read, unchanged := env.State.ReadUnchanged(p)
		if !read {
			return errResult("%s already exists; read it with read_file before replacing it", Rel(env.Root, p))
		}
		if !unchanged {
			return errResult("%s changed since you read it; read it again before writing", Rel(env.Root, p))
		}
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return errResult("cannot create folder: %v", err)
	}
	mode := os.FileMode(0o644)
	if fi, err := os.Stat(p); err == nil {
		mode = fi.Mode().Perm()
	}
	if err := os.WriteFile(p, []byte(content), mode); err != nil {
		return errResult("cannot write %s: %v", Rel(env.Root, p), err)
	}
	env.State.MarkRead(p)
	if !IsPlanFile(env.Root, p) && !IsCheckFile(env.Root, p) { // a plan or a check script is not code to check
		env.State.MarkChanged(p)
	}
	lines := strings.Count(content, "\n")
	if content != "" && !strings.HasSuffix(content, "\n") {
		lines++ // a last line without its newline
	}
	if !exists {
		return withProblems(ctx, env, p, Result{Content: fmt.Sprintf("Created %s (%d line%s).", Rel(env.Root, p), lines, plural(lines)), Display: fmt.Sprintf("%s · new, %d line%s", Rel(env.Root, p), lines, plural(lines)), Diff: lineDiff(nil, []byte(content), 1),
			Change: &FileChange{Path: p, New: []byte(content)}})
	}
	return withProblems(ctx, env, p, Result{Content: fmt.Sprintf("Replaced %s (%d line%s).", Rel(env.Root, p), lines, plural(lines)), Display: fmt.Sprintf("%s · %d line%s", Rel(env.Root, p), lines, plural(lines)), Diff: lineDiff(old, []byte(content), 1),
		Change: &FileChange{Path: p, Old: old, New: []byte(content)}})
}

// withProblems adds what the file's language server reports after a change:
// the problem lines for the model and their number on screen.
func withProblems(ctx context.Context, env *Env, path string, r Result) Result {
	if env.Format && !r.IsError && !IsPlanFile(env.Root, path) && !IsCheckFile(env.Root, path) {
		name, changed, err := formatFile(ctx, env, path)
		switch {
		case err != nil:
			r.Content += "\n\n" + err.Error()
		case changed:
			now, _ := os.ReadFile(path)
			env.State.MarkRead(path)
			if r.Change != nil {
				r.Change.New = now
				r.Diff = lineDiff(r.Change.Old, now, 1)
			}
			r.Content += "\n\nFormatted with " + name + ", which changed its layout: read the lines again before editing them."
			r.Display += " · " + name
		}
	}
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
	if n == 0 {
		r.Display += " · no problems"
	} else {
		r.Display += fmt.Sprintf(" · %d problem%s", n, plural(n))
	}
	return r
}

// ---- edit -------------------------------------------------------------------

type Edit struct{}

func (Edit) Name() string { return "edit" }
func (Edit) Description() string {
	return "Replace exact text in a file you have read. old_string must match exactly, indentation included, and only once unless replace_all. For several changes to one file, give edits instead: a list of {old_string, new_string, replace_all}, applied in order, all or none. An empty old_string creates a new file."
}
func (Edit) Schema() map[string]any {
	return schema([]string{"file_path"}, map[string]any{
		"file_path":   prop("string", "Absolute, or relative to the project."),
		"old_string":  prop("string", "The exact text to replace."),
		"new_string":  prop("string", "The replacement text."),
		"replace_all": prop("boolean", "Replace every match."),
		"edits": map[string]any{
			"type":        "array",
			"description": "Several changes to this file, applied in order; all or none. Instead of old_string and new_string.",
			"items": map[string]any{"type": "object", "properties": map[string]any{
				"old_string":  prop("string", "The exact text to replace."),
				"new_string":  prop("string", "The replacement text."),
				"replace_all": prop("boolean", "Replace every match."),
			}, "required": []string{"old_string", "new_string"}},
		},
	})
}

func (Edit) Run(ctx context.Context, env *Env, args map[string]any) Result {
	p := Resolve(env.Root, str(args, "file_path"))
	if r, held := heldByPhase(env, p); held {
		return r
	}
	list := EditList(args)
	if len(list) == 0 {
		return errResult("give old_string and new_string, or edits: a list of them")
	}
	if len(list) == 1 && list[0].Old == "" {
		if _, err := os.Stat(p); err == nil {
			return errResult("%s already exists; give old_string to change it", Rel(env.Root, p))
		}
		return WriteFile{}.Run(ctx, env, map[string]any{"file_path": p, "content": list[0].New})
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return errResult("cannot read %s: %v", Rel(env.Root, p), err)
	}
	read, unchanged := env.State.ReadUnchanged(p)
	if !read {
		return errResult("read %s with read_file before editing it", Rel(env.Root, p))
	}
	if !unchanged {
		return errResult("%s changed since you read it; read it again before editing", Rel(env.Root, p))
	}
	rel := Rel(env.Root, p)
	s := string(b)
	total := 0
	var hows []string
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
			return errResult("%sold_string is empty; only a single edit may create a file.%s", which, nothing)
		}
		if e.Old == e.New {
			return errResult("%sold_string and new_string are the same; nothing to change.%s", which, nothing)
		}
		out, n, how, err := applyEdit(s, e.Old, e.New, e.All, rel)
		if err != nil {
			return errResult("%s%v%s", which, err, nothing)
		}
		s = out
		total += n
		if how != "" {
			hows = append(hows, strings.TrimSuffix(which, ": ")+how)
		}
	}
	out := s
	fi, _ := os.Stat(p)
	if err := os.WriteFile(p, []byte(out), fi.Mode().Perm()); err != nil {
		return errResult("cannot write %s: %v", rel, err)
	}
	env.State.MarkRead(p)
	if !IsPlanFile(env.Root, p) && !IsCheckFile(env.Root, p) {
		env.State.MarkChanged(p)
	}
	add, del := diffCounts(b, []byte(out))
	content := fmt.Sprintf("Edited %s (%d replacement%s).", rel, total, plural(total))
	if len(hows) > 0 {
		content += " Note: " + strings.Join(hows, "; ") + "."
	}
	return withProblems(ctx, env, p, Result{
		Content: content,
		Display: fmt.Sprintf("%s  +%d -%d", rel, add, del),
		Diff:    lineDiff(b, []byte(out), 1),
		Change:  &FileChange{Path: p, Old: b, New: []byte(out)},
	})
}

// diffCounts counts the lines really added and removed between two versions.
func diffCounts(a, b []byte) (add, del int) {
	for _, o := range diffOps(splitLines(a), splitLines(b)) {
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

// diffOps finds the smallest set of added and removed lines (longest common
// subsequence on the part that differs; very large changes fall back to
// "all removed, all added").
func diffOps(al, bl []string) []diffOp {
	pre := 0
	for pre < len(al) && pre < len(bl) && al[pre] == bl[pre] {
		pre++
	}
	suf := 0
	for suf < len(al)-pre && suf < len(bl)-pre && al[len(al)-1-suf] == bl[len(bl)-1-suf] {
		suf++
	}
	var ops []diffOp
	for i := 0; i < pre; i++ {
		ops = append(ops, diffOp{' ', i, i})
	}
	A, B := al[pre:len(al)-suf], bl[pre:len(bl)-suf]
	if len(A)*len(B) <= 400000 {
		n, m := len(A), len(B)
		lcs := make([][]int32, n+1)
		for i := range lcs {
			lcs[i] = make([]int32, m+1)
		}
		for i := n - 1; i >= 0; i-- {
			for j := m - 1; j >= 0; j-- {
				if A[i] == B[j] {
					lcs[i][j] = lcs[i+1][j+1] + 1
				} else if lcs[i+1][j] >= lcs[i][j+1] {
					lcs[i][j] = lcs[i+1][j]
				} else {
					lcs[i][j] = lcs[i][j+1]
				}
			}
		}
		i, j := 0, 0
		for i < n || j < m {
			switch {
			case i < n && j < m && A[i] == B[j]:
				ops = append(ops, diffOp{' ', pre + i, pre + j})
				i++
				j++
			case i < n && (j == m || lcs[i+1][j] >= lcs[i][j+1]):
				ops = append(ops, diffOp{'-', pre + i, pre + j})
				i++
			default:
				ops = append(ops, diffOp{'+', pre + i, pre + j})
				j++
			}
		}
	} else {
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
	return ops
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

// lineDiff shows changed lines with line numbers and a little context around
// each change; far-apart changes are separated by "…".
func lineDiff(a, b []byte, ctxLines int) string {
	al, bl := splitLines(a), splitLines(b)
	ops := diffOps(al, bl)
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
	return "Find files by pattern, e.g. **/*.go. Newest first, at most 100. Skips .git, node_modules and the like."
}
func (Glob) Schema() map[string]any {
	return schema([]string{"pattern"}, map[string]any{
		"pattern": prop("string", "** matches any folders."),
		"path":    prop("string", "Folder (default: the project)."),
	})
}

// SkipDirs are folders search tools never walk into.
var SkipDirs = map[string]bool{".git": true, "node_modules": true, ".venv": true, "venv": true, "__pycache__": true, ".next": true, ".nuxt": true, "dist": false, "target": true, ".cache": true, ".idea": true, ".vscode": false, "vendor": false, ".kyro": false, ".svn": true, ".hg": true}

func (Glob) Run(ctx context.Context, env *Env, args map[string]any) Result {
	base := Resolve(env.Root, str(args, "path"))
	pat := str(args, "pattern")
	if pat == "" {
		return errResult("pattern is required")
	}
	re, err := globRegexp(pat)
	if err != nil {
		return errResult("bad pattern: %v", err)
	}
	type hit struct {
		path string
		mod  int64
	}
	var hits []hit
	filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if d.IsDir() {
			if p != base && SkipDirs[d.Name()] {
				return filepath.SkipDir
			}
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
	sort.Slice(hits, func(i, j int) bool { return hits[i].mod > hits[j].mod })
	total := len(hits)
	if len(hits) > 100 {
		hits = hits[:100]
	}
	if total == 0 {
		return Result{Content: "No files match " + pat, Display: "no matches"}
	}
	var out strings.Builder
	for _, h := range hits {
		out.WriteString(Rel(env.Root, h.path))
		out.WriteByte('\n')
	}
	if total > 100 {
		fmt.Fprintf(&out, "[%d more not shown; narrow the pattern]\n", total-100)
	}
	return Result{Content: out.String(), Display: fmt.Sprintf("%s · %d files", pat, total)}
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
