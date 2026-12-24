package tools

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
)

// PreviewChange works out what a write_file or edit call would do to its
// file, without writing anything: the changed lines with their numbers and a
// line of context around each change (as an edit's result shows them, but
// every changed line), how many lines are added and removed, and whether the
// file is new. An edit is matched exactly as edit matches it; one that would
// fail gives its error.
func PreviewChange(root, tool string, args map[string]any) (diff string, added, removed int, isNew bool, err error) {
	path, _ := args["file_path"].(string)
	if strings.TrimSpace(path) == "" {
		return "", 0, 0, false, errors.New("no file_path")
	}
	p := Resolve(root, path)
	return previewChange(tool, args, Rel(root, p), func() ([]byte, error) { return os.ReadFile(p) })
}

// previewChange is PreviewChange for the file shown as rel, which read
// gives as it is now (fs.ErrNotExist when it is not there).
func previewChange(tool string, args map[string]any, rel string, read func() ([]byte, error)) (diff string, added, removed int, isNew bool, err error) {
	if p, _ := args["file_path"].(string); strings.TrimSpace(p) == "" {
		return "", 0, 0, false, errors.New("no file_path")
	}
	var old, now []byte
	switch tool {
	case "write_file":
		content, _ := args["content"].(string)
		b, rerr := read()
		switch {
		case errors.Is(rerr, fs.ErrNotExist):
			isNew = true
		case rerr != nil:
			return "", 0, 0, false, rerr
		}
		old, now = b, []byte(keepLineEnds(b, content))
	case "edit":
		list := EditList(args)
		if len(list) == 0 {
			return "", 0, 0, false, errors.New("no old_string and new_string")
		}
		b, rerr := read()
		if len(list) == 1 && list[0].Old == "" {
			if rerr == nil {
				return "", 0, 0, false, fmt.Errorf("%s already exists", rel)
			}
			isNew, now = true, []byte(list[0].New)
			break
		}
		if rerr != nil {
			return "", 0, 0, false, rerr
		}
		s := string(b)
		for _, e := range list {
			if e.Old == "" || e.Old == e.New {
				return "", 0, 0, false, errors.New("an edit with nothing to change")
			}
			out, _, _, aerr := applyEdit(s, e.Old, e.New, e.All, string(b))
			if aerr != nil {
				return "", 0, 0, false, fmt.Errorf("%s: %w", rel, aerr)
			}
			s = out
		}
		old, now = b, []byte(s)
	default:
		return "", 0, 0, false, fmt.Errorf("%s changes no file", tool)
	}
	ch := newLineChange(old, now)
	added, removed = ch.counts()
	return ch.preview(), added, removed, isNew, nil
}

// previewDiff is lineDiff with one line of context and no limit on the
// changed lines shown, and with carriage returns left out, so a file with
// Windows line ends draws cleanly.
func previewDiff(a, b []byte) string {
	return newLineChange(a, b).preview()
}

// preview is previewDiff for this change.
func (c *lineChange) preview() string {
	al, bl, ops := c.al, c.bl, c.ops
	show := make([]bool, len(ops))
	for k, o := range ops {
		if o.kind != ' ' {
			for d := max(0, k-1); d <= min(len(ops)-1, k+1); d++ {
				show[d] = true
			}
		}
	}
	var out strings.Builder
	last := -2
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
			fmt.Fprintf(&out, " %d %s\n", o.b+1, strings.TrimSuffix(bl[o.b], "\r"))
		case '-':
			fmt.Fprintf(&out, "-%d %s\n", o.a+1, strings.TrimSuffix(al[o.a], "\r"))
		case '+':
			fmt.Fprintf(&out, "+%d %s\n", o.b+1, strings.TrimSuffix(bl[o.b], "\r"))
		}
	}
	return strings.TrimRight(out.String(), "\n")
}
