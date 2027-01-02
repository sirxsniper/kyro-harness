package agent

import (
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// mcp_search's order: BM25 over three fields of each MCP tool, its name
// (the server's name is part of it), its description and the names of its
// parameters, with a word in the name counting three times and one in a
// parameter's name one and a half. Any word of the query finds a tool; the
// tools with more of the words, with rarer words and with the words in
// their names come first. Words are compared stemmed (issues and issue,
// creating and create), a word of four letters or more also meets the
// longer words it begins and the shorter ones that begin it (repo and
// repository, screen and screenshot) at half weight, and a few words stand
// for each other at a lower weight (pr and pull request, delete and
// remove), counted as the query's word. Those find more tools and order
// the ones that say as many of the query's own words, but never put a tool
// before one that says more of them (a shorter word that only begins one
// of the query's, screen for screenshot, finds a tool but does not say it,
// and in parameters' names does not count at all). A query that is a
// tool's name puts that tool first. Equal scores keep the names' order, so
// a search gives the same list whatever order the servers connected in.
// The index is made at each search and dropped after it: 300 tools with
// short descriptions take about half a millisecond, 300 with 400-word ones
// and a 32-word query some 35 ms.

const (
	mcpSearchShown = 20  // tools shown by one search
	rankK1         = 1.2 // BM25's term saturation
	rankPrefix     = 0.5 // a word met as the start of a longer one
	rankSynonym    = 0.6 // a word found through one that stands for it
	rankMaxWords   = 32  // the query's words looked for, the first ones
)

// rankFields are a tool's fields: their weights, how much their length
// counts (BM25's b) and whether a shorter word that begins the query's
// counts (screen for screenshot). Parameters' names are short words (repo,
// head, state, time) that begin many a longer one (report, heading,
// statement, timeline), so theirs do not.
var rankFields = [3]struct {
	weight, b float64
	shorter   bool
}{
	{3, 0.5, true},    // name
	{1, 0.75, true},   // description
	{1.5, 0.5, false}, // parameters' names
}

// rankDoc is a tool's stemmed words by field.
type rankDoc struct {
	tool   tools.Tool
	name   string // lower case
	short  string // the name after the server's, lower case
	fields [3][]string
}

// queryWord is a word of the query and the ways a tool may say it: the
// word itself first, then each word or phrase that stands for it, all
// stemmed.
type queryWord [][]string

// rankMCP orders ts for query: the tools it finds, the best first. An
// empty query (or one of no words) lists every tool, in the names' order.
func rankMCP(ts []tools.Tool, query string) []tools.Tool {
	ts = slices.Clone(ts)
	slices.SortStableFunc(ts, func(a, b tools.Tool) int { return strings.Compare(a.Name(), b.Name()) })
	words := queryWords(query)
	if len(words) == 0 {
		return ts
	}
	docs := make([]rankDoc, len(ts))
	var avg [3]float64
	for i, t := range ts {
		docs[i] = newRankDoc(t)
		for f := range avg {
			avg[f] += float64(len(docs[i].fields[f]))
		}
	}
	for f := range avg {
		avg[f] = max(avg[f]/float64(len(docs)), 1)
	}
	// How much each tool says each word (x): the field-weighted counts of
	// the word itself, and at rankSynonym those of the words that stand for
	// it (a phrase by the mean of its words), so that a rare synonym never
	// outweighs the word; and the number of tools that say it at all.
	type term struct {
		word int
		own  bool    // the word itself, not one that stands for it
		part float64 // its share of the word's x
		text string
	}
	var terms []term
	for w, word := range words {
		for f, form := range word {
			part := 1 / float64(len(form))
			if f > 0 {
				part *= rankSynonym
			}
			for _, t := range form {
				terms = append(terms, term{w, f == 0, part, t})
			}
		}
	}
	xs := make([]float64, len(docs)*len(words))
	owns := make([]bool, len(docs)*len(words)) // the tool says the word itself
	df := make([]int, len(words))
	for i, d := range docs {
		x, own := xs[i*len(words):(i+1)*len(words)], owns[i*len(words):(i+1)*len(words)]
		for _, t := range terms {
			for f, rf := range rankFields {
				if c, says := termCount(d.fields[f], t.text, rf.shorter); c > 0 {
					x[t.word] += t.part * rf.weight * c / (1 - rf.b + rf.b*float64(len(d.fields[f]))/avg[f])
					own[t.word] = own[t.word] || t.own && says
				}
			}
		}
		for w := range words {
			if x[w] > 0 {
				df[w]++
			}
		}
	}
	n := float64(len(docs))
	idf := make([]float64, len(words))
	for w := range words {
		nd := float64(df[w])
		idf[w] = math.Log(1 + (n-nd+0.5)/(nd+0.5))
	}
	q := strings.ToLower(strings.TrimSpace(query))
	type hit struct {
		i     int
		exact int // 2: the query is the tool's name, 1: its name after the server's
		own   int // the query's words the tool says itself (not as the start of a longer word of the query's)
		score float64
	}
	var hits []hit
	for i, d := range docs {
		score, matched, own := 0.0, 0, 0
		for w, x := range xs[i*len(words) : (i+1)*len(words)] {
			if x > 0 {
				matched++
				score += idf[w] * x * (rankK1 + 1) / (x + rankK1)
				if owns[i*len(words)+w] {
					own++
				}
			}
		}
		exact := 0
		switch q {
		case d.name:
			exact = 2
		case d.short:
			exact = 1
		}
		if matched == 0 && exact == 0 {
			continue
		}
		score *= float64(matched) / float64(len(words)) // all the words before some of them
		hits = append(hits, hit{i, exact, own, score})
	}
	// docs are in the names' order, which a stable sort keeps for equal
	// scores.
	slices.SortStableFunc(hits, func(a, b hit) int {
		switch {
		case a.exact != b.exact:
			return b.exact - a.exact
		case a.own != b.own:
			return b.own - a.own
		case a.score > b.score:
			return -1
		case a.score < b.score:
			return 1
		}
		return 0
	})
	out := make([]tools.Tool, len(hits))
	for k, h := range hits {
		out[k] = docs[h.i].tool
	}
	return out
}

func newRankDoc(t tools.Tool) rankDoc {
	name := strings.ToLower(t.Name())
	short := name
	if _, after, ok := strings.Cut(name, "__"); ok {
		short = after
	}
	d := rankDoc{tool: t, name: name, short: short}
	d.fields[0] = stems(nil, t.Name())
	d.fields[1] = stems(nil, t.Description())
	d.fields[2] = paramWords(nil, t.Schema(), 0)
	return d
}

// paramWords adds to out the words of the names of a schema's properties,
// and of those of the objects and lists inside it, a few levels down.
func paramWords(out []string, schema map[string]any, depth int) []string {
	if schema == nil || depth > 3 {
		return out
	}
	if props, ok := schema["properties"].(map[string]any); ok {
		for k, v := range props {
			out = stems(out, k)
			if sub, ok := v.(map[string]any); ok {
				out = paramWords(out, sub, depth+1)
			}
		}
	}
	if items, ok := schema["items"].(map[string]any); ok {
		out = paramWords(out, items, depth+1)
	}
	return out
}

// termCount is how often term is in words: a word that is the term counts
// once, a word that begins with it or (with shorter) begins it, both of
// four letters or more, half. says is whether the words say the term: the
// term itself, or a longer word it begins (repo in repository, config in
// configuration); a shorter word that only begins the term (screen for
// screenshot) finds the tool and adds to its score, but does not say it.
func termCount(words []string, term string, shorter bool) (n float64, says bool) {
	for _, w := range words {
		switch {
		case w == term:
			n++
			says = true
		case len(term) >= 4 && len(w) >= 4 && strings.HasPrefix(w, term):
			n += rankPrefix
			says = true
		case shorter && len(term) >= 4 && len(w) >= 4 && strings.HasPrefix(term, w):
			n += rankPrefix
		}
	}
	return n, says
}

// queryWords are the query's words as the search looks for them: stemmed,
// once each, without the words that say nothing (unless there is nothing
// else), each with the words that stand for it; the first rankMaxWords.
func queryWords(query string) []queryWord {
	all := splitWords(nil, query)
	var kept []string
	for _, w := range all {
		if !rankStop[w] {
			kept = append(kept, w)
		}
	}
	if len(kept) == 0 {
		kept = all
	}
	var out []queryWord
	seen := map[string]bool{}
	for _, w := range kept {
		s := stem(w)
		if seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, append(queryWord{{s}}, rankSynonyms[s]...))
		if len(out) == rankMaxWords {
			break
		}
	}
	return out
}

// stems adds text's words to out, stemmed.
func stems(out []string, text string) []string {
	n := len(out)
	out = splitWords(out, text)
	for i := n; i < len(out); i++ {
		out[i] = stem(out[i])
	}
	return out
}

// splitWords adds text's words to out, in lower case: text is cut at
// anything that is not a letter or a digit, and where camelCase turns
// (getPullRequest: get, pull, request; HTTPServer: http, server).
func splitWords(out []string, text string) []string {
	start := -1
	var prev rune
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		word := unicode.IsLetter(r) || unicode.IsDigit(r)
		if start >= 0 && (!word || unicode.IsUpper(r) && camelTurn(prev, text[i+size:])) {
			out = append(out, strings.ToLower(text[start:i]))
			start = -1
		}
		if word && start < 0 {
			start = i
		}
		prev = r
		i += size
	}
	if start >= 0 {
		out = append(out, strings.ToLower(text[start:]))
	}
	return out
}

// camelTurn reports whether a word ends before a capital that follows prev
// and comes before rest: after a small letter or a digit (getPull, v2Api),
// or as the last of a row of capitals before a small letter (HTTPServer),
// unless that letter is a lone s ending the word (userIDs).
func camelTurn(prev rune, rest string) bool {
	if unicode.IsLower(prev) || unicode.IsDigit(prev) {
		return true
	}
	if !unicode.IsUpper(prev) {
		return false
	}
	next, size := utf8.DecodeRuneInString(rest)
	if !unicode.IsLower(next) {
		return false
	}
	if next == 's' {
		after, _ := utf8.DecodeRuneInString(rest[size:])
		if size == len(rest) || !unicode.IsLetter(after) && !unicode.IsDigit(after) {
			return false
		}
	}
	return true
}

// stem is a light English stemmer for the words of tool names and
// descriptions: plurals, -ing and -ed, and a last e, so that issues and
// issue, creating, created and create, branches and branch, adding and add
// meet. A word that only looks like a plural stays as it is (news, alias,
// and of three letters has, ios, aws).
func stem(w string) string {
	if len(w) < 3 || !isASCIILower(w) || stemKeep[w] {
		return w
	}
	if len(w) == 3 { // ids: id, prs: pr; not has, ios, aws, yes, bus
		if w[2] == 's' && !strings.ContainsRune("aeiousuwy", rune(w[1])) {
			return w[:2]
		}
		return w
	}
	switch {
	case strings.HasSuffix(w, "ies") && len(w) > 4:
		w = w[:len(w)-3] + "y"
	case strings.HasSuffix(w, "sses"), strings.HasSuffix(w, "ches"), strings.HasSuffix(w, "shes"),
		strings.HasSuffix(w, "xes"), strings.HasSuffix(w, "zes"):
		w = w[:len(w)-2]
	case strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") && !strings.HasSuffix(w, "us") && !strings.HasSuffix(w, "is"):
		w = w[:len(w)-1]
	}
	if r, ok := strings.CutSuffix(w, "ing"); ok && stemRoot(r) {
		w = undouble(r)
	} else if r, ok := strings.CutSuffix(w, "ed"); ok && stemRoot(r) {
		w = undouble(r)
	}
	if len(w) >= 5 && strings.HasSuffix(w, "e") {
		w = w[:len(w)-1]
	}
	return w
}

// stemRoot reports whether r, a word without its -ing or -ed, is a root
// to keep: four letters or more with a vowel, or three that end in a
// doubled consonant or an x (add, fix, mix), which undouble leaves as they
// are; not caring (car), string (str) or using (us).
func stemRoot(r string) bool {
	switch {
	case !hasVowel(r):
		return false
	case len(r) >= 4:
		return true
	case len(r) == 3:
		return r[2] == 'x' || r[1] == r[2] && !strings.ContainsRune("aeiouy", rune(r[2]))
	}
	return false
}

// stemKeep are words that end as a plural does but are not one.
var stemKeep = map[string]bool{
	"news": true, "alias": true, "atlas": true, "canvas": true, "bias": true, "always": true,
	"series": true, "species": true, "lens": true, "perhaps": true, "whereas": true,
}

func isASCIILower(w string) bool {
	for i := 0; i < len(w); i++ {
		if w[i] < 'a' || w[i] > 'z' {
			return false
		}
	}
	return true
}

func hasVowel(w string) bool { return strings.ContainsAny(w, "aeiouy") }

// undouble drops the second of two like consonants at the end (stopp:
// stop), but not ll, ss or zz (pull, pass), nor in a word of three (add).
func undouble(w string) string {
	n := len(w)
	if n >= 4 && w[n-1] == w[n-2] && !strings.ContainsRune("aeiouylsz", rune(w[n-1])) {
		return w[:n-1]
	}
	return w
}

// rankStop are the words a query may hold that find nothing in particular.
var rankStop = map[string]bool{}

// rankSynonyms are, by stem, the words and phrases that stand for a word
// in a search, stemmed: short forms a word of four letters does not meet
// (pr, dir) and the verbs and nouns tools use for the same thing.
var rankSynonyms = map[string][][]string{}

func init() {
	for _, w := range strings.Fields(`a an and any are as at be by can do does for from how i in into is it its
		me my of on or our please some that the their them then there this to tool tools use using via want what
		when where which who will with would you your`) {
		rankStop[w] = true
	}
	for _, g := range [][]string{
		{"pr", "pull request"},
		{"repo", "repository"},
		{"dir", "directory", "folder"},
		{"msg", "message"},
		{"db", "database"},
		{"doc", "document"},
		{"env", "environment"},
		{"k8s", "kubernetes"},
		{"delete", "remove"},
		{"create", "add", "new"},
		{"find", "search", "lookup"},
		{"get", "fetch", "retrieve"},
		{"update", "edit", "modify"},
		{"run", "execute"},
		{"send", "post"},
		{"issue", "ticket"},
	} {
		for _, key := range g {
			if strings.Contains(key, " ") {
				continue // found from the short form, not the short form from it
			}
			k := stem(key)
			for _, alt := range g {
				if alt != key {
					rankSynonyms[k] = append(rankSynonyms[k], stems(nil, alt))
				}
			}
		}
	}
}
