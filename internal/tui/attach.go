package tui

import (
	"bytes"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/picture"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// ---- project files for @ mentions ----------------------------------------------

type fileEntry struct {
	rel, lower, base string
	mod, size        int64
}

// maxIndexFiles is the most files the @ list looks through.
const maxIndexFiles = 50000

// listProjectFiles lists the project's files, newest first, skipping the
// folders search tools skip.
func listProjectFiles(root string, limit int) []fileEntry {
	var out []fileEntry
	stop := fmt.Errorf("enough")
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if p != root && tools.SkipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		var mod, size int64
		if fi, err := d.Info(); err == nil {
			mod, size = fi.ModTime().UnixNano(), fi.Size()
		}
		out = append(out, fileEntry{rel: rel, lower: strings.ToLower(rel), base: strings.ToLower(filepath.Base(rel)), mod: mod, size: size})
		if len(out) >= limit {
			return stop
		}
		return nil
	})
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].mod != out[j].mod {
			return out[i].mod > out[j].mod
		}
		return out[i].rel < out[j].rel
	})
	return out
}

// matchFiles finds files for what was typed after @: names containing it
// first, then paths containing it, then paths holding its letters in order;
// newest first within each group.
func matchFiles(files []fileEntry, q string, limit int) []string {
	var out []string
	for _, f := range matchEntries(files, q, limit) {
		out = append(out, f.rel)
	}
	return out
}

// matchEntries is matchFiles with each file's entry (its size too).
func matchEntries(files []fileEntry, q string, limit int) []fileEntry {
	q = strings.ToLower(strings.TrimSpace(q))
	var tiers [3][]fileEntry
	for _, f := range files {
		switch {
		case q == "" || strings.Contains(f.base, q):
			tiers[0] = append(tiers[0], f)
		case strings.Contains(f.lower, q):
			tiers[1] = append(tiers[1], f)
		case subsequence(f.lower, q):
			tiers[2] = append(tiers[2], f)
		default:
			continue
		}
		if q == "" && len(tiers[0]) >= limit {
			break
		}
	}
	var out []fileEntry
	for _, t := range tiers {
		for _, f := range t {
			if len(out) == limit {
				return out
			}
			out = append(out, f)
		}
	}
	return out
}

func subsequence(s, q string) bool {
	qr := []rune(q)
	i := 0
	for _, r := range s {
		if i < len(qr) && r == qr[i] {
			i++
		}
	}
	return i == len(qr)
}

// mentionAt finds the @ mention the cursor is in: start and end are rune
// offsets of the whole token, query is what is typed between @ and the cursor.
func mentionAt(rs []rune, cur int) (start, end int, query string, ok bool) {
	if cur > len(rs) {
		cur = len(rs)
	}
	// a quoted mention, @"some path, may hold spaces
	for j := cur - 2; j >= 0; j-- {
		if rs[j] == '\n' {
			break
		}
		if rs[j] == '@' && rs[j+1] == '"' && (j == 0 || unicode.IsSpace(rs[j-1])) {
			q := rs[j+2 : cur]
			if !strings.ContainsRune(string(q), '"') {
				end = cur
				for end < len(rs) && rs[end] != '"' && rs[end] != '\n' {
					end++
				}
				if end < len(rs) && rs[end] == '"' {
					end++
				}
				return j, end, string(q), true
			}
			break
		}
	}
	i := cur
	for i > 0 && !unicode.IsSpace(rs[i-1]) {
		i--
	}
	if i == cur || rs[i] != '@' {
		return 0, 0, "", false
	}
	end = cur
	for end < len(rs) && !unicode.IsSpace(rs[end]) {
		end++
	}
	return i, end, string(rs[i+1 : cur]), true
}

// mentionToken writes a path as a mention, quoted when it holds spaces.
func mentionToken(p string) string {
	if strings.ContainsAny(p, " \t\"") {
		return `@"` + strings.ReplaceAll(p, `"`, "") + `"`
	}
	return "@" + p
}

// completeMention replaces the mention token at [start,end) with path and
// returns the new text and where the cursor goes.
func completeMention(rs []rune, start, end int, path string) ([]rune, int) {
	tok := []rune(mentionToken(path) + " ")
	after := rs[end:]
	if len(after) > 0 && after[0] == ' ' {
		tok = tok[:len(tok)-1]
	}
	out := append(append(append([]rune(nil), rs[:start]...), tok...), after...)
	cur := start + len(tok)
	if len(after) > 0 && after[0] == ' ' {
		cur++
	}
	return out, cur
}

// mentionPaths finds the @ mentions in a message, in order.
func mentionPaths(text string) []string {
	rs := []rune(text)
	var out []string
	for i := 0; i < len(rs); i++ {
		if rs[i] != '@' || (i > 0 && !unicode.IsSpace(rs[i-1])) {
			continue
		}
		if i+1 < len(rs) && rs[i+1] == '"' {
			j := i + 2
			for j < len(rs) && rs[j] != '"' && rs[j] != '\n' {
				j++
			}
			if p := string(rs[i+2 : j]); p != "" {
				out = append(out, p)
			}
			i = j
			continue
		}
		j := i + 1
		for j < len(rs) && !unicode.IsSpace(rs[j]) {
			j++
		}
		if p := string(rs[i+1 : j]); p != "" {
			out = append(out, p)
		}
		i = j
	}
	return out
}

// resolveMention finds the file a mention names; trailing punctuation that
// is not part of a file name is dropped ("look at @main.go."). Windows
// drops the dots and spaces a name ends in when it opens it, so there
// "main.go." finds main.go under a name it does not have: such a name is
// never the file's own.
func resolveMention(root, p string) (string, bool) {
	for {
		full := tools.Resolve(root, p)
		if fi, err := os.Stat(full); err == nil && fi.Mode().IsRegular() && (runtime.GOOS != "windows" || strings.TrimRight(full, ". ") == full) {
			return full, true
		}
		t := strings.TrimRight(p, ".,;:!?)]}'\"")
		if t == p || t == "" {
			t = strings.TrimSuffix(p, "'s")
			if t == p || t == "" {
				return "", false
			}
		}
		p = t
	}
}

// ---- attachments -----------------------------------------------------------

// maxTextAttach is the most of a text file attached to a message.
const maxTextAttach = 200 << 10

// maxImageAttach is the largest picture attached to a message.
const maxImageAttach = 20 << 20

type attachment struct {
	name  string // shown: relative to the project, or the file name
	size  int64
	image bool
	cut   bool // only the first maxTextAttach bytes went
}

func imageMIME(p string) string {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	}
	return ""
}

func shownPath(root, full string) string {
	if r, err := filepath.Rel(root, full); err == nil && !strings.HasPrefix(r, "..") {
		return filepath.ToSlash(r)
	}
	return filepath.Base(full)
}

// buildInput reads the files a message mentions: text files go in front of
// the message, pictures go with it as images.
func buildInput(root, text string) (agent.Input, []attachment, []string) {
	return buildInputWith(root, text, nil, nil)
}

// buildInputWith is buildInput for a message that may hold pasted-text
// tokens: each goes to the model as the text that was pasted. Mentions are
// looked for in what was typed only, never inside a paste. A token in
// recalled stands for a message brought back from the history: that was
// typed, so its mentions attach.
func buildInputWith(root, text string, pastes map[int]string, recalled map[int]bool) (agent.Input, []attachment, []string) {
	typed := expandWhere(text, pastes, func(n int) bool { return recalled[n] })
	text = expandPastes(text, pastes)
	in := agent.Input{Text: text}
	var atts []attachment
	var warns []string
	var blocks strings.Builder
	seen := map[string]bool{}
	for _, p := range mentionPaths(typed) {
		p, from, to := splitRange(p)
		full, ok := resolveMention(root, p)
		if !ok {
			if fi, err := os.Stat(tools.Resolve(root, p)); err == nil && fi.IsDir() {
				warns = append(warns, "@"+p+" is a folder; only files can be attached.")
			}
			continue
		}
		key := fmt.Sprintf("%s#%d-%d", full, from, to)
		if seen[key] {
			continue
		}
		seen[key] = true
		name := shownPath(root, full)
		fi, err := os.Stat(full)
		if err != nil {
			continue
		}
		if mt := imageMIME(full); mt != "" {
			if fi.Size() > maxImageAttach {
				warns = append(warns, fmt.Sprintf("@%s is %s; pictures up to %s can be attached.", name, sizeText(fi.Size()), sizeText(maxImageAttach)))
				continue
			}
			data, err := os.ReadFile(full)
			if err != nil {
				warns = append(warns, "Cannot read @"+name+": "+err.Error())
				continue
			}
			data, _ = picture.Fit(mt, data) // the copy sent, and kept in the history
			in.Images = append(in.Images, tools.Image{MIME: mt, Data: data, Note: name})
			atts = append(atts, attachment{name: name, size: int64(len(data)), image: true})
			continue
		}
		limit := maxTextAttach
		if from > 0 {
			limit = 50 << 20 // the lines asked for, wherever they are
		}
		body, cut, err := readText(full, limit)
		if err != nil {
			warns = append(warns, "@"+name+" "+err.Error())
			continue
		}
		head := "[Attached file: " + name + "]"
		if from > 0 {
			part, total := pickLines(body, from, to)
			if part == "" {
				warns = append(warns, fmt.Sprintf("@%s has %d lines; there is no line %d.", name, total, from))
				continue
			}
			body, cut = part, false
			last := min(to, total)
			head = fmt.Sprintf("[Attached file: %s, lines %d to %d of %d]", name, from, last, total)
			if from == last {
				head = fmt.Sprintf("[Attached file: %s, line %d of %d]", name, from, total)
			}
			if len(body) > maxTextAttach {
				body, cut = body[:maxTextAttach], true
			}
		}
		if cut && from == 0 {
			head = fmt.Sprintf("[Attached file: %s, the first %s of %s; read_file reads the rest]", name, sizeText(int64(len(body))), sizeText(fi.Size()))
		}
		fence := agent.Fence(body)
		fmt.Fprintf(&blocks, "%s\n%s%s\n%s\n%s\n\n", head, fence, fenceLang(full), strings.TrimRight(body, "\n"), fence)
		atts = append(atts, attachment{name: name, size: fi.Size(), cut: cut})
	}
	if blocks.Len() > 0 {
		in.Prompt = blocks.String() + text
	}
	return in, atts, warns
}

// readText reads up to max bytes of a text file, cut at a line end.
func readText(path string, max int) (string, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", false, fmt.Errorf("cannot be read: %v", err)
	}
	defer f.Close()
	buf := make([]byte, max+1)
	n, _ := io.ReadFull(f, buf)
	b := buf[:n]
	cut := n > max
	if cut {
		b = b[:max]
		if i := bytes.LastIndexByte(b, '\n'); i > 0 {
			b = b[:i+1]
		}
	}
	probe := b
	if len(probe) > 8192 {
		probe = probe[:8192]
	}
	if bytes.IndexByte(probe, 0) >= 0 || !utf8.Valid(trimPartialRune(b)) {
		return "", false, fmt.Errorf("is not a text file or a picture; not attached")
	}
	return string(b), cut, nil
}

// trimPartialRune drops a multi-byte character cut in half at the end.
func trimPartialRune(b []byte) []byte {
	for i := 0; i < 3 && len(b) > 0; i++ {
		r, size := utf8.DecodeLastRune(b)
		if r != utf8.RuneError || size != 1 {
			break
		}
		b = b[:len(b)-1]
	}
	return b
}

func fenceLang(p string) string {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(p)), ".")
	switch ext {
	case "", "txt", "log":
		return ""
	case "yml":
		return "yaml"
	case "md":
		return "markdown"
	}
	return ext
}

func sizeText(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%d KB", (n+1023)/1024)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
}

// attachSummary is the line shown after the user's message.
func attachSummary(atts []attachment) string {
	var parts []string
	for _, a := range atts {
		a.name = drawableLine(a.name) // a file's name may hold anything
		switch {
		case a.image:
			parts = append(parts, "@"+a.name+" image")
		case a.cut:
			parts = append(parts, fmt.Sprintf("@%s %s of %s", a.name, sizeText(maxTextAttach), sizeText(a.size)))
		default:
			parts = append(parts, "@"+a.name+" "+sizeText(a.size))
		}
	}
	return strings.Join(parts, " · ")
}

// ---- pasted text -------------------------------------------------------------

// A long paste goes into the input box as one token, "[pasted text 2 · 3,000
// lines · 260 KB]", and the text itself is kept aside, exactly as it came:
// tabs and all. The model, the session and the history get the text.

// pasteLines and pasteChars are where a paste stops being typed out in the
// box: more lines or characters than these, or any tab, make a token.
const (
	pasteLines = 12
	pasteChars = 1000
)

var pasteTokenRe = regexp.MustCompile(`\[pasted text (\d+) · [\d,]+ lines? · [\d.]+ (?:B|KB|MB)\]`)

// normalPaste turns a paste's line ends into new lines.
func normalPaste(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}

// pasteLineCount is how many lines a paste holds; a last new line ends the
// last one.
func pasteLineCount(s string) int { return strings.Count(strings.TrimSuffix(s, "\n"), "\n") + 1 }

// longPaste reports whether a paste goes into the box as a token.
func longPaste(s string) bool {
	return strings.ContainsRune(s, '\t') || pasteLineCount(s) > pasteLines || utf8.RuneCountInString(s) > pasteChars
}

// recallChars is how long a message from an earlier session may be and
// still come back from the history as text to change: typing in the box
// stays quick up to about this length.
const recallChars = 5000

// recallFolds reports whether a message from an earlier session comes back
// from the history as a token: the box would turn a tab into spaces, many
// lines would fill it, and a very long text makes typing in it slow.
func recallFolds(s string) bool {
	return strings.ContainsRune(s, '\t') || pasteLineCount(s) > pasteLines || utf8.RuneCountInString(s) > recallChars
}

// commandHead is the start of a message that says what runs it: "!" or "!!"
// before a shell command, "/name " before a command's words, and "" for a
// message to Kyro.
func commandHead(s string) string {
	switch {
	case strings.HasPrefix(s, "!!"):
		return "!!"
	case strings.HasPrefix(s, "!"):
		return "!"
	case strings.HasPrefix(s, "/"):
		i := strings.IndexAny(s, " \t\n")
		switch {
		case i < 0:
			return s
		case s[i] == ' ':
			return s[:i+1]
		}
		return s[:i]
	}
	return ""
}

// pasteToken is the token that stands for paste n in the input box.
func pasteToken(n int, s string) string {
	lines := pasteLineCount(s)
	word := "lines"
	if lines == 1 {
		word = "line"
	}
	return fmt.Sprintf("[pasted text %d · %s %s · %s]", n, commas(lines), word, sizeText(int64(len(s))))
}

// expandPastes writes every token in text back as the text it stands for.
func expandPastes(text string, pastes map[int]string) string {
	return expandWhere(text, pastes, func(int) bool { return true })
}

// expandWhere writes back the tokens in text whose paste number pick
// chooses, in one pass, and leaves the others as tokens.
func expandWhere(text string, pastes map[int]string, pick func(n int) bool) string {
	if len(pastes) == 0 || !strings.Contains(text, "[pasted text ") {
		return text
	}
	return pasteTokenRe.ReplaceAllStringFunc(text, func(tok string) string {
		n, _ := strconv.Atoi(pasteTokenRe.FindStringSubmatch(tok)[1])
		if p, ok := pastes[n]; ok && pick(n) {
			return p
		}
		return tok
	})
}

// saysSomething reports whether text holds more than spaces, tabs and line
// ends once its pastes are written out, without writing them out.
func saysSomething(text string, pastes map[int]string) bool {
	if len(pastes) == 0 || !strings.Contains(text, "[pasted text ") {
		return strings.TrimSpace(text) != ""
	}
	said := false
	rest := pasteTokenRe.ReplaceAllStringFunc(text, func(tok string) string {
		n, _ := strconv.Atoi(pasteTokenRe.FindStringSubmatch(tok)[1])
		p, ok := pastes[n]
		if !ok {
			return tok
		}
		said = said || strings.TrimSpace(p) != ""
		return ""
	})
	return said || strings.TrimSpace(rest) != ""
}

// pasteNumbers lists the pastes a text's tokens stand for, in order.
func pasteNumbers(text string, pastes map[int]string) []int {
	var out []int
	for _, sm := range pasteTokenRe.FindAllStringSubmatch(text, -1) {
		if n, _ := strconv.Atoi(sm[1]); pastes[n] != "" {
			out = append(out, n)
		}
	}
	return out
}

// tokenBefore finds a paste token that ends right at rune offset cur, and
// returns where it starts.
func tokenBefore(rs []rune, cur int, pastes map[int]string) (int, bool) {
	if cur <= 0 || cur > len(rs) || rs[cur-1] != ']' {
		return 0, false
	}
	head := string(rs[:cur])
	start := strings.LastIndex(head, "[pasted text ")
	if start < 0 {
		return 0, false
	}
	tok := head[start:]
	sm := pasteTokenRe.FindStringSubmatch(tok)
	if sm == nil || sm[0] != tok {
		return 0, false
	}
	if n, _ := strconv.Atoi(sm[1]); pastes[n] == "" {
		return 0, false
	}
	return utf8.RuneCountInString(head[:start]), true
}

// ---- pasted paths ------------------------------------------------------------

// splitPasted splits pasted text into words the way a shell would: quotes
// group, and (outside Windows) a backslash escapes the next character, as
// terminals write dropped files ("My\ Shot.png", '/tmp/a b.png').
func splitPasted(s string, escapes bool) []string {
	var out []string
	var cur strings.Builder
	have := false
	var quote rune
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else if r == '\\' && escapes && quote == '"' && i+1 < len(rs) && (rs[i+1] == '"' || rs[i+1] == '\\') {
				i++
				cur.WriteRune(rs[i])
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote, have = r, true
		case r == '\\' && escapes && i+1 < len(rs):
			i++
			cur.WriteRune(rs[i])
			have = true
		case unicode.IsSpace(r):
			if have {
				out = append(out, cur.String())
				cur.Reset()
				have = false
			}
		default:
			cur.WriteRune(r)
			have = true
		}
	}
	if have {
		out = append(out, cur.String())
	}
	return out
}

// pastedImages returns the image files a paste names, when the paste is
// nothing but paths to existing pictures (a file dropped on the terminal).
func pastedImages(root, s string) []string {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 8192 {
		return nil
	}
	words := splitPasted(s, runtime.GOOS != "windows")
	if len(words) == 0 {
		return nil
	}
	var out []string
	for _, w := range words {
		if strings.HasPrefix(w, "file://") {
			u, err := url.Parse(w)
			if err != nil {
				return nil
			}
			w = u.Path
			// file:///C:/Users/me/a.png is C:/Users/me/a.png on Windows.
			if runtime.GOOS == "windows" && len(w) > 2 && w[0] == '/' && w[2] == ':' {
				w = w[1:]
			}
		}
		if imageMIME(w) == "" {
			return nil
		}
		full := tools.Resolve(root, w)
		fi, err := os.Stat(full)
		if err != nil || !fi.Mode().IsRegular() {
			return nil
		}
		out = append(out, full)
	}
	return out
}

// mentionFor writes a file as a mention: relative inside the project.
func mentionFor(root, full string) string {
	if r, err := filepath.Rel(root, full); err == nil && !strings.HasPrefix(r, "..") {
		return mentionToken(filepath.ToSlash(r))
	}
	return mentionToken(full)
}

// fileAge is a short "how long ago" for the @ list.
func fileAge(mod int64) string {
	if mod == 0 {
		return ""
	}
	d := time.Since(time.Unix(0, mod))
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	case d < 60*24*time.Hour:
		return fmt.Sprintf("%d days ago", int(d.Hours()/24))
	}
	return time.Unix(0, mod).Format("2 Jan 2006")
}
