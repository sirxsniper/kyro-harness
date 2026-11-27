package tools

import (
	"encoding/json"
	"fmt"
	"strings"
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
// the only one. how says which, for the model, when it was not exact.
func applyEdit(s, old, nw string, all bool, rel string) (out string, n int, how string, err error) {
	if n = strings.Count(s, old); n > 0 {
		if n > 1 && !all {
			return "", 0, "", fmt.Errorf("old_string matches %d places in %s; add surrounding lines to make it unique, or set replace_all", n, rel)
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
				return "", 0, "", fmt.Errorf("old_string matches %d places in %s; add surrounding lines to make it unique, or set replace_all", n, rel)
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
			return "", 0, "", fmt.Errorf("old_string does not match exactly, and loosely it matches %d places in %s; copy it exactly from read_file output (without the line numbers), with more surrounding lines", len(m), rel)
		}
	}
	hint := ""
	if strings.Contains(s, strings.TrimSpace(old)) {
		hint = " The text exists with different spacing or indentation; copy it exactly from read_file output (without the line numbers)."
	}
	return "", 0, "", fmt.Errorf("old_string was not found in %s.%s", rel, hint)
}
