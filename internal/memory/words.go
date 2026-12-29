package memory

import (
	_ "embed"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// commonText is the embedded list of words too common to name a note or a
// machine by themselves (common.txt: the most frequent English words, then
// programming and operations words).
//
//go:embed common.txt
var commonText string

// common is commonText as a set.
var common = func() map[string]bool {
	out := map[string]bool{}
	for _, line := range strings.Split(commonText, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			continue
		}
		for _, w := range strings.Fields(line) {
			out[strings.ToLower(w)] = true
		}
	}
	return out
}()

// Common reports whether a word is too common to stand for a note or a
// machine by itself ("deploy", "server", "web", "the").
func Common(word string) bool { return common[strings.ToLower(strings.TrimSpace(word))] }

// stop are the words a note's word set leaves out: they say nothing of
// what it is about.
var stop = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`the and for with that this from are was were has have had not but its into onto then than
		there their they them you your our all any can will would should could been being also via per out off use used uses using
		when where what which who whom whose why how here just only some such very more most much many each every other another
		about after before over under again once both either neither nor too yet now did does doing done get got gets make made
		one two may might must shall let lets it's isn't don't doesn't can't won't i'm we're they're`) {
		stop[w] = true
	}
}

// reCT is a container or a VM named in text: "CT 132", "lxc132", "VM #105",
// "container 132". Its id is group 2.
var reCT = regexp.MustCompile(`(?i)\b(ct|lxc|vm|container|guest)\s*#?\s*(\d{2,6})\b`)

// reCTName is a whole name that is a container or a VM.
var reCTName = regexp.MustCompile(`(?i)^(ct|lxc|vm|container|guest)\s*#?\s*(\d{1,6})$`)

// ctForms puts every container named in text as ctN, so "CT 132", "LXC
// 132" and "ct132" are one word.
func ctForms(text string) string {
	return reCT.ReplaceAllStringFunc(text, func(m string) string {
		return " ct" + reCT.FindStringSubmatch(m)[2] + " "
	})
}

// tokens are text's words in lower case, in order: letters and digits,
// with the dots, hyphens, colons and underscores inside a word kept
// (192.0.2.50, deploy.sh, ct132, 2001:db8::1), containers as ctN.
func tokens(text string) []string {
	text = strings.ToLower(ctForms(text))
	var out []string
	start := -1
	flush := func(end int) {
		if start < 0 {
			return
		}
		w := strings.Trim(text[start:end], "._:-")
		if w != "" {
			out = append(out, w)
		}
		start = -1
	}
	for i, r := range text {
		inner := r == '.' || r == '-' || r == '_' || r == ':'
		if unicode.IsLetter(r) || unicode.IsDigit(r) || inner && start >= 0 {
			if start < 0 {
				start = i
			}
			continue
		}
		flush(i)
	}
	flush(len(text))
	return out
}

// wordSet is the set of a text's words that say what it is about: three
// characters or more, stop words out.
func wordSet(text string) map[string]bool {
	out := map[string]bool{}
	for _, w := range tokens(text) {
		if utf8.RuneCountInString(w) >= 3 && !stop[w] {
			out[w] = true
		}
	}
	return out
}

// similarity is how alike two texts are by their word sets (Jaccard): 1
// for the same words, 0 for none shared or a text with no words.
func similarity(a, b string) float64 {
	x, y := wordSet(a), wordSet(b)
	if len(x) == 0 || len(y) == 0 {
		return 0
	}
	both := 0
	for w := range x {
		if y[w] {
			both++
		}
	}
	return float64(both) / float64(len(x)+len(y)-both)
}

// Overlap is the share of the new text's words that the old text has too:
// under 0.3, an update replaced a different fact. 1 for a text with no
// words.
func Overlap(newText, oldText string) float64 {
	x, y := wordSet(newText), wordSet(oldText)
	if len(x) == 0 {
		return 1
	}
	both := 0
	for w := range x {
		if y[w] {
			both++
		}
	}
	return float64(both) / float64(len(x))
}

// normSubject is a subject as two are compared: lower case, spaces
// collapsed.
func normSubject(s string) string { return strings.Join(strings.Fields(strings.ToLower(s)), " ") }

// oneLine is s on one line, its control characters as spaces.
func oneLine(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}

// cut is s in at most n bytes: cut at a character, with "…" at the end,
// when it was longer.
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	i := max(n-len("…"), 0)
	for i > 0 && !utf8.RuneStart(s[i]) {
		i--
	}
	return strings.TrimRight(s[:i], " ") + "…"
}
