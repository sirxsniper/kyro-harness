package tools

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
)

// EditSpec is one replacement of an edit call.
type EditSpec struct {
	Old, New string
	All      bool
}

// EditList reads an edit call: one old_string/new_string, or edits, a list
// of them (given as a list or as JSON text).
func EditList(args map[string]any) []EditSpec {
	pick := func(m map[string]any, keys ...string) string {
		for _, k := range keys {
			if s, ok := m[k].(string); ok {
				return s
			}
		}
		return ""
	}
	one := func(m map[string]any) EditSpec {
		return EditSpec{
			Old: pick(m, "old_string", "old_str", "oldString", "old_text"),
			New: pick(m, "new_string", "new_str", "newString", "new_text"),
			All: boolean(m, "replace_all") || boolean(m, "replaceAll"),
		}
	}
	var raw []any
	switch v := args["edits"].(type) {
	case []any:
		raw = v
	case string:
		json.Unmarshal([]byte(v), &raw)
	}
	var out []EditSpec
	for _, r := range raw {
		if m, ok := r.(map[string]any); ok {
			out = append(out, one(m))
		}
	}
	if len(out) == 0 {
		if _, has := args["old_string"]; has || args["new_string"] != nil {
			out = append(out, one(args))
		}
	}
	return out
}

// normRune maps characters a model often writes differently from the file
// (typographic quotes and dashes, unusual spaces) to plain ones, one for one.
func normRune(r rune) rune {
	switch r {
	case '‘', '’', '‚', '‛', '′':
		return '\''
	case '“', '”', '„', '‟', '″':
		return '"'
	case '‐', '‑', '‒', '–', '—', '―', '−':
		return '-'
	case ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', ' ', '　':
		return ' '
	}
	return r
}

// span is a match: s[start:end] is replaced.
type span struct{ start, end int }

// findLoose finds old in s comparing quotes, dashes and spaces loosely, and
// returns every match as byte offsets in s.
func findLoose(s, old string) []span {
	rs, ro := []rune(s), []rune(old)
	if len(ro) == 0 || len(ro) > len(rs) {
		return nil
	}
	ns, no := make([]rune, len(rs)), make([]rune, len(ro))
	for i, r := range rs {
		ns[i] = normRune(r)
	}
	for i, r := range ro {
		no[i] = normRune(r)
	}
	// The byte offset of each rune: a byte that is not valid UTF-8 is one
	// rune (U+FFFD in rs) and one byte wide.
	off := make([]int, 0, len(rs)+1)
	for i := range s {
		off = append(off, i)
	}
	off = append(off, len(s))
	var out []span
	for i := 0; i+len(no) <= len(ns); i++ {
		if ns[i] != no[0] {
			continue
		}
		ok := true
		for j := 1; j < len(no); j++ {
			if ns[i+j] != no[j] {
				ok = false
				break
			}
		}
		if ok {
			out = append(out, span{off[i], off[i+len(no)]})
			i += len(no) - 1
		}
	}
	return out
}

// findLines finds old as whole lines of s, ignoring spaces at line ends
// (and loose quotes, dashes and spaces), and returns every match. When old
// ends in a line end, the match takes the line end of its last line too
// (and the blank lines old ends with), as an exact match would.
func findLines(s, old string) []span {
	norm := func(l string) string {
		r := []rune(strings.TrimRight(l, " \t\r"))
		for i := range r {
			r[i] = normRune(r[i])
		}
		return string(r)
	}
	body := strings.TrimRight(old, "\r\n")
	ends := strings.Count(old[len(body):], "\n")
	want := strings.Split(body, "\n")
	for i := range want {
		want[i] = norm(want[i])
	}
	if len(want) == 0 || (len(want) == 1 && want[0] == "") {
		return nil
	}
	lines := strings.SplitAfter(s, "\n")
	starts := make([]int, len(lines)+1)
	for i, l := range lines {
		starts[i+1] = starts[i] + len(l)
	}
	var out []span
	for i := 0; i+len(want) <= len(lines); i++ {
		ok := true
		for j, w := range want {
			if norm(strings.TrimSuffix(lines[i+j], "\n")) != w {
				ok = false
				break
			}
		}
		if ok {
			next := i + len(want) // the line after the match
			last := lines[next-1]
			end := starts[next] - len(last) + len(strings.TrimRight(last, "\r\n"))
			if ends > 0 {
				end = starts[next]
				for e := 1; e < ends && next < len(lines) && strings.TrimRight(lines[next], " \t\r\n") == ""; e++ {
					next++
					end = starts[next]
				}
			}
			out = append(out, span{starts[i], end})
			i = next - 1
		}
	}
	return out
}

// applyEdit replaces old with nw in s: exactly when it can; else with the
// file's own line endings; else comparing quotes, dashes and spaces loosely;
// else as whole lines ignoring spaces at their ends. A loose match must be
// the only one. how says which, for the model, when it was not exact. orig
// is the file as read, which s differs from once earlier edits of the call
// have changed it; a miss numbers its lines as the file has them. An error
// does not name the file: the caller starts it with the path, so a screen
// that names the path already can leave it out.
func applyEdit(s, old, nw string, all bool, orig string) (out string, n int, how string, err error) {
	if n = strings.Count(s, old); n > 0 {
		if n > 1 && !all {
			return "", 0, "", fmt.Errorf("old_string matches %d places; add surrounding lines to make it unique, or set replace_all", n)
		}
		if all {
			return strings.ReplaceAll(s, old, nw), n, "", nil
		}
		return strings.Replace(s, old, nw, 1), 1, "", nil
	}
	crlf := strings.Contains(s, "\r\n")
	if crlf && !strings.Contains(old, "\r") {
		o, w := strings.ReplaceAll(old, "\n", "\r\n"), strings.ReplaceAll(strings.ReplaceAll(nw, "\r\n", "\n"), "\n", "\r\n")
		if n = strings.Count(s, o); n > 0 {
			if n > 1 && !all {
				return "", 0, "", fmt.Errorf("old_string matches %d places; add surrounding lines to make it unique, or set replace_all", n)
			}
			if all {
				return strings.ReplaceAll(s, o, w), n, "", nil
			}
			return strings.Replace(s, o, w, 1), 1, "", nil
		}
	}
	if crlf {
		nw = strings.ReplaceAll(strings.ReplaceAll(nw, "\r\n", "\n"), "\n", "\r\n")
	}
	for _, try := range []struct {
		find func(string, string) []span
		how  string
	}{
		{findLoose, "matched with plain quotes, dashes or spaces where the file has typographic ones"},
		{findLines, "matched as whole lines, ignoring spaces at line ends"},
	} {
		m := try.find(s, old)
		if len(m) == 1 {
			return s[:m[0].start] + nw + s[m[0].end:], 1, try.how, nil
		}
		if len(m) > 1 {
			return "", 0, "", fmt.Errorf("old_string does not match exactly, and loosely it matches %d places; copy it exactly from read_file output (without the line numbers), with more surrounding lines", len(m))
		}
	}
	hint := ""
	if strings.Contains(s, strings.TrimSpace(old)) {
		hint = " The text exists with different spacing or indentation; copy it exactly from read_file output (without the line numbers)."
	}
	return "", 0, "", fmt.Errorf("old_string was not found.%s%s", hint, missHint(s, old, orig))
}

// missWindow is the most lines a miss shows of the file.
const missWindow = 12

// missHint says where old_string's text is after a miss: one of its lines
// (with at least 8 characters besides spaces) found in exactly one line of
// s, with the lines of s where old_string would be, to copy it from. It
// tries old's first such line, then its last. When none of old's lines is
// in s at all, it says so. s is the text the edit was tried on and orig the
// file as read: when earlier edits of the call made them differ, lines
// those edits left alone are numbered as in the file, as read_file numbers
// them, and lines they changed are named as what those edits left.
func missHint(s, old, orig string) string {
	norm := func(l string) string {
		r := []rune(strings.TrimSpace(strings.TrimSuffix(l, "\r")))
		for i := range r {
			r[i] = normRune(r[i])
		}
		return string(r)
	}
	lines := splitLines([]byte(s))
	normed := make([]string, len(lines))
	for i, l := range lines {
		normed[i] = norm(l)
	}
	holding := func(c string) []int {
		var at []int
		for i, l := range normed {
			if strings.Contains(l, c) {
				at = append(at, i)
			}
		}
		return at
	}
	oldLines := strings.Split(strings.TrimRight(old, "\r\n"), "\n")
	var cands []int // the lines of old long enough to say where it is
	for k, l := range oldLines {
		if solid(l) >= 8 {
			cands = append(cands, k)
		}
	}
	if len(cands) > 0 {
		for _, k := range []int{cands[0], cands[len(cands)-1]} {
			at := holding(norm(oldLines[k]))
			if len(at) != 1 {
				continue
			}
			n := at[0]
			lo := max(0, n-k, n-(missWindow-1))
			hi := min(len(lines)-1, n-k+len(oldLines)-1, lo+missWindow-1)
			shift, inFile := 0, true
			if orig != s {
				shift, inFile = fileShift(orig, s, lo, hi)
			}
			line := strings.TrimSpace(strings.TrimSuffix(oldLines[k], "\r"))
			var b strings.Builder
			if inFile {
				fmt.Fprintf(&b, " Its line %q is at line %d; the file there reads:\n", line, n+shift+1)
			} else {
				fmt.Fprintf(&b, " After the earlier edits of this call, its line %q is at line %d; the text there reads:\n", line, n+1)
			}
			for i := lo; i <= hi; i++ {
				t := strings.TrimSuffix(lines[i], "\r")
				if len(t) > 2000 {
					t = cutBytes(t, 2000) + " [line cut]"
				}
				fmt.Fprintf(&b, "%d\t%s\n", i+shift+1, t)
			}
			b.WriteString("\nCopy old_string from these lines.")
			return b.String()
		}
	}
	// No line of old says where it is: say whether any of them is there at
	// all (the long ones, or every line that is not blank when none is long).
	look := cands
	if len(look) == 0 {
		for k, l := range oldLines {
			if solid(l) > 0 {
				look = append(look, k)
			}
		}
	}
	if len(look) == 0 {
		return ""
	}
	for _, k := range look {
		if len(holding(norm(oldLines[k]))) > 0 {
			return ""
		}
	}
	if orig != s {
		return " None of its lines is in the text the earlier edits of this call left: read the part you are changing again."
	}
	return " None of its lines is in the file as written: read the part you are changing again."
}

// fileShift says where lines lo to hi of s (from 0), the text as earlier
// edits of a call left it, are in orig, the file as read: shift is what to
// add to their numbers. ok is false when those edits changed or moved
// apart any of them.
func fileShift(orig, s string, lo, hi int) (shift int, ok bool) {
	kept := map[int]int{} // a line of s that is in orig unchanged: its index there
	for _, o := range diffOps(splitLines([]byte(orig)), splitLines([]byte(s))) {
		if o.kind == ' ' && o.b >= lo && o.b <= hi {
			kept[o.b] = o.a
		}
	}
	for i := lo; i <= hi; i++ {
		a, in := kept[i]
		if !in || i > lo && a-i != shift {
			return 0, false
		}
		shift = a - i
	}
	return shift, true
}

// solid counts the characters of s that are not spaces.
func solid(s string) int {
	n := 0
	for _, r := range s {
		if !unicode.IsSpace(r) {
			n++
		}
	}
	return n
}
