package tools

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// notebookKeep is the longest output string a notebook read shows whole;
// a longer one (a picture in base64, a long log) is named, not shown.
const notebookKeep = 2000

// notebookNote heads the read of a notebook that had outputs left out.
const notebookNote = "Notebook JSON with long outputs omitted; cell sources are as in the file; change cells with edit, since write_file cannot put the omitted outputs back."

// omittedMarker is what a notebook read shows in place of a long output.
var omittedMarker = regexp.MustCompile(`<omitted: \d+ characters of output>`)

// notebookScan reads a notebook's JSON and leaves out every string value
// under an "outputs" array longer than notebookKeep. It is given each line
// in pieces of any size, and keeps every line a line, so line numbers and
// the sources the model edits are as in the file.
type notebookScan struct {
	depth   int  // arrays and objects open
	outputs int  // the depth of the outputs array the scan is in; 0: none
	key     bool // whether the key just read, before its value, is "outputs"
	last    bool // whether the string just read is "outputs"
	str     bool // whether the last thing read was a string
	omitted int  // strings left out so far

	// The string being read.
	in    bool   // in a string
	esc   bool   // after a backslash in it
	hide  bool   // it is in an output, so it is shown only when short
	runes int    // its characters so far
	text  []byte // its first notebookKeep characters
}

// feed reads the next piece b of a line, and appends to line what is shown
// of it, as far as keepStart keeps.
func (n *notebookScan) feed(line, b []byte) []byte {
	for _, c := range b {
		if n.in {
			if !n.esc && c == '"' {
				line = keepStart(n.close(line), '"')
				continue
			}
			n.esc = !n.esc && c == '\\'
			if utf8.RuneStart(c) {
				n.runes++
			}
			if n.runes <= notebookKeep {
				n.text = append(n.text, c)
			}
			if !n.hide {
				line = keepStart(line, c)
			}
			continue
		}
		line = keepStart(line, c)
		switch c {
		case '"':
			n.in = true
			n.hide = n.outputs > 0 && n.depth >= n.outputs
			continue
		case ' ', '\t', '\r':
			continue
		case ':':
			if n.str {
				n.key = n.last
			}
		case '[', '{':
			n.depth++
			if c == '[' && n.key && n.outputs == 0 {
				n.outputs = n.depth
			}
			n.key = false
		case ']', '}':
			if n.depth == n.outputs {
				n.outputs = 0
			}
			n.depth--
			n.key = false
		case ',':
			n.key = false
		}
		n.str = false
	}
	return line
}

// end ends a line: a string still open ends with it.
func (n *notebookScan) end(line []byte) []byte {
	if n.in {
		line = n.close(line)
	}
	return line
}

// close ends the string being read, and appends an output's to line: the
// string when it is short, its length when not.
func (n *notebookScan) close(line []byte) []byte {
	if n.hide {
		if n.runes > notebookKeep {
			line = keepStart(line, fmt.Appendf(nil, "<omitted: %d characters of output>", n.runes)...)
			n.omitted++
		} else {
			line = keepStart(line, n.text...)
		}
	}
	n.last, n.str = string(n.text) == "outputs", true
	n.in, n.esc, n.hide, n.runes, n.text = false, false, false, 0, n.text[:0]
	return line
}

// writesOmitted reports whether content holds a marker of a left-out output
// that the notebook old does not hold itself: written, it would take the
// place of the output.
func writesOmitted(old []byte, content string) bool {
	for _, m := range omittedMarker.FindAllString(content, -1) {
		if !bytes.Contains(old, []byte(m)) {
			return true
		}
	}
	return false
}

// pdfPages is how many pages a PDF read gives unless limit says otherwise.
const pdfPages = 20

// readPDF reads pages of a PDF as text with pdftotext, where it is
// installed: offset is the first page counted from 0, limit the number of
// pages. Nothing counts as read, since a PDF cannot be edited.
func readPDF(ctx context.Context, env *Env, p string, args map[string]any) Result {
	rel := Rel(env.Root, p)
	bin, err := exec.LookPath("pdftotext")
	if err != nil {
		return errResult("reading a PDF needs pdftotext (poppler-utils), which is not installed here; do not install it: ask the user for the text")
	}
	first := max(num(args, "offset", 0), 0) + 1
	count := num(args, "limit", pdfPages)
	if count <= 0 {
		count = pdfPages
	}
	last := first + count - 1
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, bin, "-layout", "-f", strconv.Itoa(first), "-l", strconv.Itoa(last), p, "-")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &capped{w: &stdout, max: 8 << 20}
	cmd.Stderr = &capped{w: &stderr, max: 64 << 10}
	if err := cmd.Run(); err != nil {
		if errors.Is(cctx.Err(), context.DeadlineExceeded) {
			return errResult("%s: pdftotext took more than 30 seconds; read fewer pages with offset and limit", rel)
		}
		why := strings.TrimSpace(stderr.String())
		if why == "" {
			why = err.Error()
		}
		return errResult("%s: pdftotext could not read it: %s", rel, firstLine(why, 300))
	}
	pages := strings.Split(strings.ReplaceAll(stdout.String(), "\r\n", "\n"), "\f")
	if len(pages) > 1 && strings.TrimSpace(pages[len(pages)-1]) == "" {
		pages = pages[:len(pages)-1] // pdftotext ends every page with a form feed
	}
	var b strings.Builder
	shown, empty := 0, true
	for i, pg := range pages {
		pg = strings.TrimRight(pg, " \n")
		if strings.TrimSpace(pg) != "" {
			empty = false
		}
		block := fmt.Sprintf("[page %d]\n%s\n\n", first+i, pg)
		if b.Len()+len(block) > readMaxChars {
			page := first + i
			if room := readMaxChars - b.Len(); room > 200 {
				b.WriteString(cutBytes(block, room))
				shown++
			}
			fmt.Fprintf(&b, "\n[cut at about %d characters, in page %d; read on with offset %d]\n", readMaxChars, page, page-1)
			break
		}
		b.WriteString(block)
		shown++
	}
	if empty {
		return Result{Content: fmt.Sprintf("%s has no text on pages %d-%d: they may be scanned pictures, or past its last page.", rel, first, first+len(pages)-1), Display: ShowPath(env.Root, p) + " · PDF, no text"}
	}
	return Result{Content: strings.TrimRight(b.String(), "\n"), Display: fmt.Sprintf("%s · PDF pages %d-%d", ShowPath(env.Root, p), first, first+shown-1)}
}
