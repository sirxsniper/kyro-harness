package tui

import (
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Links: web addresses, the addresses of running jobs, saved pictures and
// changed files are written as OSC 8 hyperlinks, which terminals that take
// them open on a click (often with cmd or ctrl held). In the full window
// the mouse is Kyro's, so Kyro opens a clicked link itself, with the
// system's opener. A link's marks take no cells: the screen's measure and
// the renderer read them as escape sequences, and a link open at the end
// of a line is closed there and opened again on the next (balanceLinks),
// so the rest of a row (the scrollbar, the sidebar) is never part of it.

// hyperlinks reports whether links are written at all: never when the
// output is not a terminal or the terminal is a dumb one. A variable so
// tests can say.
var hyperlinks = sync.OnceValue(func() bool {
	return linksFor(os.Getenv, stdoutIsTerminal())
})

// linksFor works out from the environment whether links are written.
func linksFor(env func(string) string, tty bool) bool {
	return tty && env("TERM") != "dumb"
}

const (
	linkOpen  = "\x1b]8;;"
	linkEnd   = "\x1b\\"
	linkClose = linkOpen + linkEnd
)

// hyperlink is text as a link to target, or text as it is when links are
// not written or target could end the link's mark early.
func hyperlink(target, text string) string {
	if !hyperlinks() || !linkable(target) || text == "" {
		return text
	}
	return linkOpen + target + linkEnd + text + linkClose
}

// linkable reports whether target can go in a link's mark: not empty, not
// too long for terminals to keep, and nothing in it that ends the mark (a
// control character, ESC, a C1 control such as the string terminator) or
// that terminals would draw.
func linkable(target string) bool {
	if target == "" || len(target) > 2000 {
		return false
	}
	for _, r := range target {
		if r < 0x21 || r == 0x7f || r >= 0x80 && r <= 0x9f {
			return false
		}
	}
	return true
}

// fileURL is the file:// address of a path; a relative path is taken from
// root. Windows paths become file:///C:/...
func fileURL(root, path string) string {
	if path == "" {
		return ""
	}
	if !filepath.IsAbs(path) {
		if root != "" {
			path = filepath.Join(root, path)
		} else if abs, err := filepath.Abs(path); err == nil {
			path = abs
		}
	}
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p // C:/x becomes /C:/x
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

// linkTarget is what a link to s points at: s itself when it is an
// address, else the file:// address of the path.
func linkTarget(s string) string {
	if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "file://") {
		return s
	}
	return fileURL("", s)
}

// fileLink is text as a link to a file: a path of root's, or an absolute
// one.
func fileLink(root, path, text string) string {
	return hyperlink(fileURL(root, path), text)
}

// reWebAddr is a web address in text drawn on the screen.
var reWebAddr = regexp.MustCompile("https?://[^\\s<>\"'`\\x00-\\x1f]+")

// addrEnd is a web address without what ends the sentence it is in: a
// full stop, a comma, a closing bracket that has no opening one in it.
func addrEnd(u string) string {
	for u != "" {
		c := u[len(u)-1]
		switch {
		case strings.IndexByte(".,;:!?*~'\"", c) >= 0:
			u = u[:len(u)-1]
		case c == ')' && strings.Count(u, "(") < strings.Count(u, ")"):
			u = u[:len(u)-1]
		case c == ']' && strings.Count(u, "[") < strings.Count(u, "]"):
			u = u[:len(u)-1]
		default:
			return u
		}
	}
	return u
}

// linkURLs makes each web address in a line drawn on the screen a link,
// keeping its styles. The address is read from the line's text, so one
// drawn in several colours is still one link. A line that holds a link
// already is left as it is.
func linkURLs(s string) string {
	if !hyperlinks() || !strings.Contains(s, "://") || strings.Contains(s, linkOpen) {
		return s
	}
	// The line's text, and where each of its bytes is in the line.
	var plain strings.Builder
	var at []int
	var state byte
	for i := 0; i < len(s); {
		seq, _, n, st := ansi.DecodeSequence(s[i:], state, nil)
		state = st
		if n <= 0 {
			break
		}
		if seq[0] != ansi.ESC {
			for j := 0; j < n; j++ {
				plain.WriteByte(s[i+j])
				at = append(at, i+j)
			}
		}
		i += n
	}
	text := plain.String()
	found := reWebAddr.FindAllStringIndex(text, -1)
	if len(found) == 0 {
		return s
	}
	var b strings.Builder
	last := 0
	for _, f := range found {
		u := addrEnd(text[f[0]:f[1]])
		if !strings.Contains(u[strings.Index(u, "://")+3:], ".") && !localAddr(u) || !linkable(u) {
			continue // "http://" alone, or an address with no host
		}
		from, to := at[f[0]], at[f[0]+len(u)-1]+1
		b.WriteString(s[last:from])
		b.WriteString(linkOpen + u + linkEnd)
		b.WriteString(s[from:to])
		b.WriteString(linkClose)
		last = to
	}
	b.WriteString(s[last:])
	return b.String()
}

// localAddr reports whether a web address is on this machine.
func localAddr(u string) bool {
	p, err := url.Parse(u)
	if err != nil {
		return false
	}
	switch p.Hostname() {
	case "localhost", "127.0.0.1", "0.0.0.0", "::1", "::":
		return true
	}
	return false
}

// linkMark reads an OSC 8 mark: the address it opens ("" when it closes
// the link), and whether seq is one.
func linkMark(seq string) (string, bool) {
	if !strings.HasPrefix(seq, "\x1b]8;") {
		return "", false
	}
	body := strings.TrimPrefix(seq, "\x1b]8;")
	switch {
	case strings.HasSuffix(body, linkEnd):
		body = strings.TrimSuffix(body, linkEnd)
	case strings.HasSuffix(body, "\x07"):
		body = strings.TrimSuffix(body, "\x07")
	case strings.HasSuffix(body, "\u009c"):
		body = strings.TrimSuffix(body, "\u009c")
	}
	_, target, ok := strings.Cut(body, ";") // the parameters, then the address
	if !ok {
		return "", false
	}
	return target, true
}

// balanceLinks closes a link still open at the end of each line of s and
// opens it again at the start of the next, so a link a line wrapped over
// links each of its parts and nothing after them.
func balanceLinks(s string) string {
	if !strings.Contains(s, "\x1b]8;") {
		return s
	}
	lines := strings.Split(s, "\n")
	open := ""
	for i, l := range lines {
		if open != "" {
			l = linkOpen + open + linkEnd + l
		}
		open = openAtEnd(l)
		if open != "" {
			l += linkClose
		}
		lines[i] = l
	}
	return strings.Join(lines, "\n")
}

// openAtEnd is the address of the link still open at the end of a line
// ("" for none).
func openAtEnd(l string) string {
	open := ""
	var state byte
	for l != "" {
		seq, _, n, st := ansi.DecodeSequence(l, state, nil)
		state = st
		if n <= 0 {
			break
		}
		if t, ok := linkMark(seq); ok {
			open = t
		}
		l = l[n:]
	}
	return open
}

// linkAt is the address of the link drawn on cell x (from 0) of a row of
// the screen, "" for none. The row is read by the screen's measure, as the
// renderer lays it out.
func linkAt(row string, x int) string {
	if x < 0 || !strings.Contains(row, "\x1b]8;") {
		return ""
	}
	open, used := "", 0
	var state byte
	for row != "" {
		seq, _, n, st := ansi.DecodeSequence(row, state, nil)
		state = st
		if n <= 0 {
			break
		}
		row = row[n:]
		if t, ok := linkMark(seq); ok {
			open = t
			continue
		}
		if seq[0] == ansi.ESC {
			if col, ok := columnTo(seq); ok {
				used = col
			}
			continue
		}
		c := cells(seq)
		if x >= used && x < used+c {
			return open
		}
		used += c
		if used > x {
			return ""
		}
	}
	return ""
}

// columnTo is the cell (from 0) a move to a column (CHA) puts the cursor
// on.
func columnTo(seq string) (int, bool) {
	if len(seq) < 3 || seq[1] != '[' || seq[len(seq)-1] != 'G' {
		return 0, false
	}
	col := 0
	for _, c := range seq[2 : len(seq)-1] {
		if c < '0' || c > '9' {
			return 0, false
		}
		col = col*10 + int(c-'0')
	}
	return max(col, 1) - 1, true
}

// openLink opens a link Kyro wrote: an address in the browser, a file
// with the program the system opens it with. A file that the opener would
// run (a script or a program the model wrote) is never opened. What it
// says of a link that could not be opened goes in the input box.
func (m *model) openLink(target string) tea.Cmd {
	if target == "" {
		return nil
	}
	p := target
	if u, err := url.Parse(target); err == nil && u.Scheme == "file" {
		p = u.Path
		if runtime.GOOS == "windows" {
			p = filepath.FromSlash(strings.TrimPrefix(p, "/"))
		}
		if wouldRun(runtime.GOOS, p) {
			m.noteInBox("Not opened (it would run): " + p)
			return nil
		}
	} else if err != nil || u.Scheme != "http" && u.Scheme != "https" {
		return nil // only the links Kyro writes
	}
	if ok, why := canOpenHere(); !ok {
		m.noteInBox("Not opened (" + why + "): " + target)
		return nil
	}
	if err := openTarget(p); err != nil {
		m.noteInBox("Not opened: " + err.Error())
		return nil
	}
	m.noteInBox("Opened " + target)
	return nil
}

// runExts are the extensions of files the system's opener runs rather
// than shows: on Windows programs, scripts, shortcuts and installers
// (with the extensions in PATHEXT besides), on macOS apps, commands and
// workflows, and elsewhere launchers. A Java archive runs wherever Java
// is installed.
var runExts = map[string][]string{
	"windows": {".com", ".exe", ".bat", ".cmd", ".vbs", ".vbe", ".js", ".jse", ".wsf", ".wsh", ".msc", ".ps1", ".py", ".pyw", ".pyz", ".pyzw", ".hta", ".chm", ".lnk", ".url", ".website", ".scf", ".msi", ".msp", ".scr", ".reg", ".cpl", ".pif", ".jar", ".application", ".appref-ms", ".settingcontent-ms"},
	"darwin":  {".app", ".command", ".tool", ".terminal", ".workflow", ".action", ".fileloc", ".inetloc", ".pkg", ".mpkg", ".jar"},
	"":        {".desktop", ".jar"},
}

// wouldRun reports whether the system's opener on goos would run the file
// at path rather than show it: by its extension (or that of the file a
// link points at), and on every system but Windows when it may be run
// (its execute bit is set), as macOS runs such a file in Terminal.
func wouldRun(goos, path string) bool {
	exts, ok := runExts[goos]
	if !ok {
		exts = runExts[""]
	}
	if goos == "windows" {
		exts = slices.Clone(exts)
		for _, e := range strings.Split(os.Getenv("PATHEXT"), ";") {
			if e = strings.TrimSpace(e); e != "" {
				exts = append(exts, strings.ToLower(e))
			}
		}
	}
	names := []string{path}
	if real, err := filepath.EvalSymlinks(path); err == nil && real != path {
		names = append(names, real)
	}
	for _, n := range names {
		if goos == "windows" {
			n = strings.TrimRight(n, ". ") // Windows drops dots and spaces at the end of a name
		}
		base := n[strings.LastIndexAny(n, `/\`)+1:]
		if i := strings.LastIndexByte(base, '.'); i >= 0 && slices.Contains(exts, strings.ToLower(base[i:])) {
			return true
		}
	}
	if goos != "windows" {
		if fi, err := os.Stat(path); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
			return true
		}
	}
	return false
}

// ---- the addresses of running jobs ----------------------------------------------

// reLocalAddr is the address a server on this machine says it answers at,
// as dev servers print it: "Local: http://localhost:5173/".
var reLocalAddr = regexp.MustCompile(`https?://(?:localhost|127\.0\.0\.1|0\.0\.0\.0|\[::1?\])(?::\d{1,5})?(?:/[^\s"'<>]*)?`)

// localAddress is the first address on this machine in lines, as a
// browser opens it: 0.0.0.0 and [::] (every address) become localhost.
func localAddress(lines []string) string {
	for _, l := range lines {
		if u := reLocalAddr.FindString(ansi.Strip(l)); u != "" {
			u = addrEnd(u)
			u = strings.Replace(u, "//0.0.0.0", "//localhost", 1)
			u = strings.Replace(u, "//[::]", "//localhost", 1)
			return u
		}
	}
	return ""
}

// jobAddrs keeps the address each running job said it answers at, and
// when the start of its log was last read for one.
type jobAddrs struct {
	found  map[int]string
	readAt map[int]time.Time
}

// jobAddr is the address a running shell job said it answers at ("" for
// none yet): from its last lines, or from the start of its log, read at
// most every two seconds while none is found.
func (m *model) jobAddr(it tools.BackgroundItem) string {
	if it.Kind != tools.KindShell || !it.Running {
		return ""
	}
	ja := &m.jobAddrs
	if ja.found == nil {
		ja.found, ja.readAt = map[int]string{}, map[int]time.Time{}
	}
	if a, ok := ja.found[it.ID]; ok {
		return a
	}
	a := localAddress(it.Tail)
	if a == "" && it.Log != "" && time.Since(ja.readAt[it.ID]) > 2*time.Second {
		ja.readAt[it.ID] = time.Now()
		a = localAddress(logStart(it.Log, 16<<10))
	}
	if a != "" {
		ja.found[it.ID] = a
	}
	return a
}

// logStart is the first lines of a log, n bytes at most.
func logStart(path string, n int) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	b := make([]byte, n)
	k, _ := f.Read(b)
	return strings.Split(tools.TerminalText(string(b[:k])), "\n")
}
