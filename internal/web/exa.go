package web

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The parameter names of Exa's tools are read from their tools/list input
// schemas, so a renamed parameter still maps. Names are compared after
// lower-casing and dropping '_' and '-'.

var (
	queryNames  = []string{"query", "q", "searchquery", "search", "querytext", "text", "prompt", "question", "input", "keywords", "term"}
	countNames  = []string{"numresults", "numberofresults", "maxresults", "resultcount", "resultscount", "count", "limit", "n", "k", "topk", "topn", "size", "results"}
	urlNames    = []string{"urls", "url", "ids", "links", "link", "uris", "uri", "pages", "page", "href", "address", "target"}
	charsNames  = []string{"maxcharacters", "maxchars", "maxlength", "maxlen", "characters", "chars", "charlimit", "maxcharacterscount"}
	intentNames = []string{"objective", "goal", "purpose", "intent", "task", "instructions", "instruction", "context", "reason"}
)

// searchArgs builds web_search_exa arguments from its input schema: the query
// string, the result count when there is one, and a value for every other
// required property (an "objective" gets a sentence built from the query).
func searchArgs(schema map[string]any, query string, num int) map[string]any {
	props, required := schemaProps(schema)
	if len(props) == 0 {
		return map[string]any{"query": query, "numResults": num}
	}
	args := map[string]any{}
	freeText := func(p map[string]any) bool { return isStringish(p) && p["enum"] == nil }
	key := pickByName(props, queryNames, freeText)
	if key == "" {
		for _, k := range sortedKeys(props) {
			nk := normName(k)
			for _, part := range []string{"query", "search", "term", "keyword", "question", "prompt"} {
				if strings.Contains(nk, part) && freeText(props[k]) {
					key = k
					break
				}
			}
			if key != "" {
				break
			}
		}
	}
	if key == "" {
		key = firstRequired(props, required, freeText)
	}
	if key == "" {
		key = "query"
	}
	args[key] = query
	if n := pickCount(props); n != "" {
		args[n] = clampNumber(props[n], num)
	}
	fillRequired(props, required, args, query, fmt.Sprintf("Find the most relevant, reliable and current pages for: %s", query))
	return args
}

// fetchArgs builds web_fetch_exa arguments: the URL (as a one-item array when
// the property is an array), the character limit when there is one, and a
// value for every other required property.
func fetchArgs(schema map[string]any, pageURL string, maxChars int) map[string]any {
	props, required := schemaProps(schema)
	if len(props) == 0 {
		return map[string]any{"urls": []string{pageURL}, "maxCharacters": maxChars}
	}
	args := map[string]any{}
	accepts := func(p map[string]any) bool { t := propType(p); return t == "string" || t == "array" || t == "" }
	key := pickByName(props, urlNames, accepts)
	if key == "" {
		for _, k := range sortedKeys(props) {
			nk := normName(k)
			if (strings.Contains(nk, "url") || strings.Contains(nk, "uri") || strings.Contains(nk, "link")) && accepts(props[k]) {
				key = k
				break
			}
		}
	}
	if key == "" {
		key = firstRequired(props, required, accepts)
	}
	if key == "" {
		key = "urls"
	}
	if propType(props[key]) == "array" {
		args[key] = []string{pageURL}
	} else {
		args[key] = pageURL
	}
	chars := pickByName(props, charsNames, isNumeric)
	if chars == "" {
		for _, k := range sortedKeys(props) {
			if strings.Contains(normName(k), "char") && isNumeric(props[k]) {
				chars = k
				break
			}
		}
	}
	if chars != "" {
		args[chars] = clampNumber(props[chars], maxChars)
	}
	fillRequired(props, required, args, pageURL, "Read the full content of "+pageURL)
	return args
}

func schemaProps(schema map[string]any) (map[string]map[string]any, []string) {
	props := map[string]map[string]any{}
	if raw, ok := schema["properties"].(map[string]any); ok {
		for k, v := range raw {
			if p, ok := v.(map[string]any); ok {
				props[k] = p
			} else {
				props[k] = map[string]any{}
			}
		}
	}
	var required []string
	if raw, ok := schema["required"].([]any); ok {
		for _, r := range raw {
			if s, ok := r.(string); ok {
				required = append(required, s)
			}
		}
	}
	sort.Strings(required)
	return props, required
}

// propType returns the JSON-schema type of a property, the first non-null
// one when "type" is a list, or a type implied by other keywords.
func propType(p map[string]any) string {
	switch t := p["type"].(type) {
	case string:
		return t
	case []any:
		for _, x := range t {
			if s, ok := x.(string); ok && s != "null" {
				return s
			}
		}
	}
	switch {
	case p["items"] != nil:
		return "array"
	case p["properties"] != nil:
		return "object"
	}
	return ""
}

func isStringish(p map[string]any) bool { t := propType(p); return t == "string" || t == "" }
func isNumeric(p map[string]any) bool   { t := propType(p); return t == "number" || t == "integer" }

func normName(s string) string {
	s = strings.ToLower(s)
	return strings.NewReplacer("_", "", "-", "", " ", "").Replace(s)
}

func sortedKeys(props map[string]map[string]any) []string {
	keys := make([]string, 0, len(props))
	for k := range props {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// pickByName returns the property whose normalised name comes first in
// names and whose schema passes ok.
func pickByName(props map[string]map[string]any, names []string, ok func(map[string]any) bool) string {
	keys := sortedKeys(props)
	for _, want := range names {
		for _, k := range keys {
			if normName(k) == want && ok(props[k]) {
				return k
			}
		}
	}
	return ""
}

func firstRequired(props map[string]map[string]any, required []string, ok func(map[string]any) bool) string {
	for _, k := range required {
		if p, has := props[k]; has && ok(p) {
			return k
		}
	}
	return ""
}

func pickCount(props map[string]map[string]any) string {
	if k := pickByName(props, countNames, isNumeric); k != "" {
		return k
	}
	for _, k := range sortedKeys(props) {
		nk := normName(k)
		if isNumeric(props[k]) && strings.Contains(nk, "result") && !strings.Contains(nk, "char") {
			return k
		}
	}
	return ""
}

// clampNumber keeps v inside the property's minimum and maximum.
func clampNumber(p map[string]any, v int) int {
	if hi, ok := p["maximum"].(float64); ok && float64(v) > hi {
		v = int(hi)
	}
	if lo, ok := p["minimum"].(float64); ok && float64(v) < lo {
		v = int(lo)
	}
	return v
}

// fillRequired gives every required property still missing from args a
// value: its default, its first enum value, or one that fits its type.
func fillRequired(props map[string]map[string]any, required []string, args map[string]any, text, intent string) {
	for _, k := range required {
		if _, done := args[k]; done {
			continue
		}
		p := props[k]
		if p == nil {
			p = map[string]any{}
		}
		if d, ok := p["default"]; ok && d != nil {
			args[k] = d
			continue
		}
		if e, ok := p["enum"].([]any); ok && len(e) > 0 {
			args[k] = e[0]
			continue
		}
		switch propType(p) {
		case "number", "integer":
			v := 1
			if lo, ok := p["minimum"].(float64); ok {
				v = int(lo)
			}
			args[k] = v
		case "boolean":
			args[k] = false
		case "array":
			if items, ok := p["items"].(map[string]any); ok && propType(items) == "string" {
				args[k] = []string{text}
			} else {
				args[k] = []any{}
			}
		case "object":
			args[k] = map[string]any{}
		default:
			s := text
			nk := normName(k)
			for _, n := range intentNames {
				if nk == n {
					s = intent
					break
				}
			}
			if hi, ok := p["maxLength"].(float64); ok && hi > 0 {
				s = cutRunes(s, int(hi))
			}
			if lo, ok := p["minLength"].(float64); ok && runeLen(s) < int(lo) {
				s += strings.Repeat(".", int(lo)-runeLen(s))
			}
			args[k] = s
		}
	}
}

// searchResult is one result parsed out of web_search_exa's text.
type searchResult struct {
	Title, URL, Published, Snippet string
}

// parseSearch reads Exa's search text. Each result is a block of
// "Title: …", "URL: …", optional "Published: …" / "Author: …" lines and a
// "Highlights:" (or "Text:"/"Summary:") body. A JSON answer with a results
// array is understood too.
func parseSearch(text string) []searchResult {
	if r := parseSearchJSON(text); len(r) > 0 {
		return r
	}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var out []searchResult
	var cur *searchResult
	var body []string
	inBody := false
	flush := func() {
		if cur != nil && cur.URL != "" {
			cur.Snippet = cleanSnippet(body)
			out = append(out, *cur)
		}
		cur, body, inBody = nil, nil, false
	}
	for i, line := range lines {
		t := strings.TrimSpace(line)
		if v, ok := cutField(t, "Title:"); ok && i+1 < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i+1]), "URL:") {
			flush()
			cur = &searchResult{Title: v}
			continue
		}
		if cur == nil {
			continue
		}
		if !inBody {
			if v, ok := cutField(t, "URL:"); ok {
				cur.URL = v
				continue
			}
			if v, ok := cutField(t, "Published Date:", "Published:"); ok {
				cur.Published = v
				continue
			}
			if _, ok := cutField(t, "Author:", "Score:", "ID:", "Image:", "Favicon:"); ok {
				continue
			}
			if v, ok := cutField(t, "Highlights:", "Text:", "Summary:", "Content:", "Snippet:"); ok {
				inBody = true
				if v != "" {
					body = append(body, v)
				}
				continue
			}
			if t == "" {
				continue
			}
			inBody = true
		}
		body = append(body, t)
	}
	flush()
	return out
}

func cutField(line string, prefixes ...string) (string, bool) {
	for _, p := range prefixes {
		if strings.HasPrefix(line, p) {
			return strings.TrimSpace(line[len(p):]), true
		}
	}
	return "", false
}

func parseSearchJSON(text string) []searchResult {
	t := strings.TrimSpace(text)
	if t == "" || (t[0] != '{' && t[0] != '[') {
		return nil
	}
	type item struct {
		Title         string   `json:"title"`
		URL           string   `json:"url"`
		Text          string   `json:"text"`
		Summary       string   `json:"summary"`
		Snippet       string   `json:"snippet"`
		Highlights    []string `json:"highlights"`
		PublishedDate string   `json:"publishedDate"`
	}
	var items []item
	if t[0] == '[' {
		if json.Unmarshal([]byte(t), &items) != nil {
			return nil
		}
	} else {
		var wrap struct {
			Results []item `json:"results"`
		}
		if json.Unmarshal([]byte(t), &wrap) != nil {
			return nil
		}
		items = wrap.Results
	}
	var out []searchResult
	for _, it := range items {
		if it.URL == "" {
			continue
		}
		body := it.Highlights
		if len(body) == 0 {
			for _, s := range []string{it.Snippet, it.Summary, it.Text} {
				if s != "" {
					body = strings.Split(s, "\n")
					break
				}
			}
		}
		out = append(out, searchResult{Title: it.Title, URL: it.URL, Published: it.PublishedDate, Snippet: cleanSnippet(body)})
	}
	return out
}

// cleanSnippet turns highlight lines into one line of plain text.
func cleanSnippet(lines []string) string {
	var parts []string
	for _, l := range lines {
		l = strings.TrimSpace(l)
		l = strings.TrimLeft(l, "#>")
		l = strings.TrimSpace(l)
		if l == "" || strings.Trim(l, ".…-—_*=") == "" {
			continue
		}
		parts = append(parts, l)
	}
	return collapseSpace(strings.Join(parts, " "))
}

// formatSearch turns Exa's text into the compact list Search returns.
func formatSearch(raw string, num int) string {
	results := parseSearch(raw)
	if len(results) == 0 {
		t := strings.TrimSpace(raw)
		if t == "" {
			return "No results."
		}
		return cutText(t, searchBudget-60, false)
	}
	return formatResults(results, num)
}

// formatResults is the compact list Search returns: numbered results, each
// its title, URL (and date) and snippet, under about 6,000 characters.
func formatResults(results []searchResult, num int) string {
	if len(results) == 0 {
		return "No results."
	}
	if len(results) > num {
		results = results[:num]
	}
	heads := make([]string, len(results))
	used := 0
	for i, r := range results {
		title := oneLine(r.Title)
		if title == "" || title == "N/A" {
			title = r.URL
		}
		h := fmt.Sprintf("%d. %s\n   %s", i+1, cutEllipsis(title, 160), r.URL)
		if d := shortDate(r.Published); d != "" {
			h += " (" + d + ")"
		}
		heads[i] = h
		used += runeLen(h) + 6 // newline, indent and the blank line between results
	}
	per := (searchBudget - 200 - used) / len(results)
	if per > 700 {
		per = 700
	}
	var b strings.Builder
	for i, r := range results {
		if i > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(heads[i])
		if per >= 40 && r.Snippet != "" {
			b.WriteString("\n   ")
			b.WriteString(cutEllipsis(r.Snippet, per))
		}
	}
	return cutText(b.String(), searchBudget-60, false)
}

func shortDate(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || strings.EqualFold(s, "N/A") || strings.EqualFold(s, "unknown") {
		return ""
	}
	if len(s) >= 10 && s[4] == '-' && s[7] == '-' {
		return s[:10]
	}
	return cutRunes(s, 30)
}

// Text helpers shared by the package.

func runeLen(s string) int { return utf8.RuneCountInString(s) }

// cutRunes returns at most n runes of s.
func cutRunes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	i := 0
	for pos := range s {
		if i == n {
			return s[:pos]
		}
		i++
	}
	return s
}

// cutEllipsis shortens s to n runes, ending on a word with "…" when cut.
func cutEllipsis(s string, n int) string {
	if runeLen(s) <= n {
		return s
	}
	cut := cutRunes(s, n-1)
	if i := strings.LastIndexByte(cut, ' '); i > len(cut)*2/3 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,;:.-") + "…"
}

// cutText cuts text to maxChars runes, preferring a line or word boundary
// near the end, and adds "[cut: N more characters]". moreBeyond means the
// source was already cut further on, so N is a lower bound.
func cutText(text string, maxChars int, moreBeyond bool) string {
	total := runeLen(text)
	if total <= maxChars {
		return text
	}
	cut := cutRunes(text, maxChars)
	w := 200
	if maxChars/5 < w {
		w = maxChars / 5
	}
	window := len(cut) - len(cutRunes(cut, maxChars-w))
	if i := strings.LastIndexByte(cut, '\n'); i >= 0 && len(cut)-i <= window {
		cut = cut[:i]
	} else if i := strings.LastIndexByte(cut, ' '); i >= 0 && len(cut)-i <= window {
		cut = cut[:i]
	}
	cut = strings.TrimRight(cut, " \t\n")
	rest := total - runeLen(cut)
	if moreBeyond {
		return fmt.Sprintf("%s\n\n[cut: at least %d more characters]", cut, rest)
	}
	return fmt.Sprintf("%s\n\n[cut: %d more characters]", cut, rest)
}

func oneLine(s string) string { return collapseSpace(s) }

// collapseSpace turns every run of white space into one space and trims.
func collapseSpace(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	space := false
	for _, r := range s {
		if unicode.IsSpace(r) {
			space = true
			continue
		}
		if space && b.Len() > 0 {
			b.WriteByte(' ')
		}
		space = false
		b.WriteRune(r)
	}
	return b.String()
}
