package web

// Free web search: the Kyro console's own search first, then a SearXNG the
// user set up, then Exa (the user's key, or its free keyless access) only as
// the fallback. The console runs the same SearXNG-first chain for every
// app (its POST /v1/kyro/web/search), so Kyro Code and Kyro Desktop search
// for free off the local network too and share its cache and engine health.
//
// The SearXNG path follows what the owner's SearXNG showed on 1 Jan 2027: a
// search without `engines` fans out to every engine of a category from one
// IP, which the engines rate-limit or CAPTCHA, so a few good engines are
// pinned per request (never with `categories`, which adds the category back;
// the news pair for a news search), an engine SearXNG reports unresponsive
// (or whose URLs have no host) is left out for a doubling backoff, the
// ladder climbs only while nothing relevant came back, results are gated for
// relevance (whole-word stem overlap; site: and -term enforced here) and
// ranked deterministically, and answers are cached by query and kind, not by
// the count asked (up to 20 kept; 30 minutes for a news-like query, 24 hours
// otherwise).
//
// Where an answer came from is never silent: the source says it (with the
// console's own provider and fallback), and when an earlier source failed
// the answer starts with a Note line naming why; a cached answer keeps it.
//
// SearXNG reads its own syntax anywhere in a query (a bang "!mwmbl" or
// "!general" overrides the pinned engines: 2 Jan 2027, "!mwmbl proxmox
// backup" with engines=yahoo gave 28 of 28 from Mwmbl), so each word's
// leading !, ?, :, < and backslashes are taken off before it goes
// (plainQuery). Words are read with accents folded ("rețetă" is "reteta"),
// and a filler word ("set", "up", "today") counts a third of a hit.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	consoleSearchTimeout = 25 * time.Second
	sxCallTimeout        = 15 * time.Second
	sxPin                = 2 // engines per SearXNG call
	sxWant               = 3 // relevant results that end the ladder
	backoffMax           = 6 * time.Hour
	cacheNews            = 30 * time.Minute
	cacheLong            = 24 * time.Hour
	cacheMax             = 500
	cacheKeep            = 20 // results kept per search: a later call may ask for more
	maxAnswerBytes       = 4 << 20
	routeEvery           = time.Minute // how long the console and SearXNG chosen are kept
)

// sxGeneral is the order general engines are pinned in (measured: Yahoo and
// Mwmbl answer well; the ones after them are tried while those are out).
var sxGeneral = []string{"yahoo", "mwmbl", "fynd", "google", "duckduckgo", "brave", "mojeek", "qwant", "seznam", "startpage"}

// sxNews is the order news engines are pinned in for a news search, as the
// console pins them; the ladder's next rung is a general pair.
var sxNews = []string{"bing news", "google news", "duckduckgo news", "brave.news", "wikinews", "reuters"}

var engineWeight = map[string]float64{
	"yahoo": 1.0, "google": 1.0, "brave": 0.9, "duckduckgo": 0.9, "startpage": 0.9, "qwant": 0.8,
	"mojeek": 0.6, "fynd": 0.6, "seznam": 0.5, "mwmbl": 0.4, "bing": 0.2,
	"bing news": 0.9, "google news": 1.0, "duckduckgo news": 0.8, "brave.news": 0.8, "wikinews": 0.6, "reuters": 0.9,
}

// -- the query --------------------------------------------------------------

var stopWords = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(`a an and are as at be been but by can could did do does for from had has have how i if in
into is it its me my near of on or our please show so than that the their them then there these they this to tell us
was we what whats when where which who whom why will with would you your about any some vs versus`) {
		m[w] = true
	}
	return m
}()

var (
	reSite   = regexp.MustCompile(`(?i)(?:^|\s)site:([^\s/]+)`)
	reNeg    = regexp.MustCompile(`(?:^|\s)-([A-Za-z0-9][\w.+#-]*)`)
	rePhrase = regexp.MustCompile(`"([^"]{2,200})"`)
	reOps    = regexp.MustCompile(`(?:^|\s)(?:(?i:site:)\S+|-[A-Za-z0-9][\w.+#-]*)`)
	reWord   = regexp.MustCompile(`[\p{L}\p{N}]+(?:[+#]+)?`)
	reSyntax = regexp.MustCompile(`(^|\s)[!?:<\\]+`)
	reNewsy  = regexp.MustCompile(`(?i)\b(latest|news|headlines?|today|tonight|yesterday|this week|breaking|current|recent|right now|score|scores|results?|live|price|prices|20[2-3]\d)\b`)
	reAsk    = regexp.MustCompile(`(?i)^(?:(?:hey|ok|okay) )?(?:(?:can|could|would|will) you (?:please )?(?:try to )?)?(?:please )?(?:search(?: the web| online)? for|look up|look for|find me|find|google|search)\s+`)
	// A news search, as the console reads one: "(the) latest news on X"
	// searches X in the news, and so does a query that asks for news or
	// headlines.
	reNewsOn   = regexp.MustCompile(`(?i)^(?:what(?:'s| is| are) )?(?:the )?(?:latest |recent |breaking )?news (?:on|about|for|regarding|of)\s+(.+)$`)
	reNewsWord = regexp.MustCompile(`(?i)\b(news|headlines?)\b`)
)

type query struct {
	raw, text string
	sites     []string
	neg       []string
	phrases   []string
	ops       bool
	stems     map[string]bool
	real      map[string]bool // the stems that are not filler words
	terms     int
	newsy     bool // news-like: recency counts, cached 30 minutes
	news      bool // a news search: the news engines first
}

// fillerWords narrow little: a third of a hit in the gate, as the console
// counts them.
var fillerWords = func() map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields("set up get make use using way ways step steps guide tutorial today tonight tomorrow yesterday latest current now new no named") {
		m[w], m[stem(w)] = true, true
	}
	return m
}()

// folder takes accents off, as the console's fold: "rețetă" reads "reteta",
// "ş" and "ș" both "s", "Köln" "koln".
var folder = func() *strings.Replacer {
	var pairs []string
	for _, tf := range [][2]string{
		{"a", "àáâãäåāăąǎ"}, {"c", "çćĉċč"}, {"d", "ďđð"}, {"e", "èéêëēĕėęě"}, {"g", "ĝğġģ"}, {"h", "ĥħ"},
		{"i", "ìíîïĩīĭįı"}, {"j", "ĵ"}, {"k", "ķ"}, {"l", "ĺļľŀł"}, {"n", "ñńņňŉ"}, {"o", "òóôõöøōŏőǒ"},
		{"r", "ŕŗř"}, {"s", "śŝşšș"}, {"t", "ţťŧț"}, {"u", "ùúûüũūŭůűųǔ"}, {"w", "ŵ"}, {"y", "ýÿŷ"},
		{"z", "źżž"}, {"ae", "æ"}, {"oe", "œ"}, {"ss", "ß"}, {"th", "þ"},
	} {
		for _, r := range tf[1] {
			pairs = append(pairs, string(r), tf[0])
		}
	}
	return strings.NewReplacer(pairs...)
}()

func fold(s string) string {
	if isASCII(s) {
		return s
	}
	return folder.Replace(s)
}

// plainQuery is the query without SearXNG's own syntax: each word's leading
// !, ?, :, < and backslashes taken off (a word of only those dropped).
func plainQuery(q string) string {
	out := collapseSpace(reSyntax.ReplaceAllString(q, "$1"))
	if out == "" {
		return "search"
	}
	return out
}

// words are the lower-case words of a text, accents folded.
func words(text string) []string {
	return reWord.FindAllString(fold(strings.ToLower(text)), -1)
}

func parseQuery(raw string) query {
	q := query{raw: collapseSpace(raw)}
	for _, m := range reSite.FindAllStringSubmatch(q.raw, -1) {
		s := strings.TrimPrefix(strings.TrimLeft(strings.ToLower(m[1]), "."), "www.")
		q.sites = append(q.sites, s)
	}
	for _, m := range reNeg.FindAllStringSubmatch(q.raw, -1) {
		q.neg = append(q.neg, strings.ToLower(m[1]))
	}
	for _, m := range rePhrase.FindAllStringSubmatch(q.raw, -1) {
		q.phrases = append(q.phrases, strings.ToLower(m[1]))
	}
	q.ops = len(q.sites)+len(q.neg)+len(q.phrases) > 0
	q.text = q.raw
	if !q.ops {
		t := strings.TrimRight(q.text, "?!. ")
		t = reAsk.ReplaceAllString(t, "")
		if m := reNewsOn.FindStringSubmatch(t); m != nil {
			t, q.news = m[1], true
		}
		if t != "" {
			q.text = t
		}
		q.news = q.news || reNewsWord.MatchString(q.text)
	}
	q.stems, q.real = map[string]bool{}, map[string]bool{}
	for _, w := range words(reOps.ReplaceAllString(q.text, " ")) {
		if stopWords[w] || (len([]rune(w)) < 2 && !isDigits(w)) {
			continue
		}
		q.terms++
		q.stems[stem(w)] = true
		if !fillerWords[stem(w)] {
			q.real[stem(w)] = true
		}
	}
	if len(q.real) == 0 {
		for k := range q.stems {
			q.real[k] = true
		}
	}
	q.newsy = q.news || reNewsy.MatchString(q.text)
	return q
}

// kind is "news" for a news search, else "general": what the console's
// endpoint takes.
func (q query) kind() string {
	if q.news {
		return "news"
	}
	return "general"
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// keepS are words whose final s is no plural: "news" is not "new".
var keepS = map[string]bool{"news": true, "series": true, "species": true, "status": true, "analysis": true, "bus": true,
	"gas": true, "lens": true, "bias": true, "atlas": true, "canvas": true, "chaos": true, "alias": true, "axis": true}

// stem is a small English stemmer, enough for whole-word overlap:
// "replacing", "replaced", "replaces" and "replace" all read "replac";
// "news" stays "news", "speed" "speed", and a 4-letter word keeps its e.
func stem(w string) string {
	if len(w) <= 3 || keepS[w] {
		return w
	}
	for _, r := range w {
		if !unicode.IsLetter(r) {
			return w
		}
	}
	done := false
	for _, s := range [][2]string{{"ies", "y"}, {"sses", "ss"}, {"ings", ""}, {"ing", ""}, {"edly", ""}, {"ed", ""}, {"ly", ""}} {
		if strings.HasSuffix(w, s[0]) && len(w)-len(s[0]) >= 3 {
			if s[0] == "ed" && strings.HasSuffix(w, "eed") && len(w) <= 5 {
				done = true // speed, need, feed: no "ed" to take off
				break
			}
			w, done = w[:len(w)-len(s[0])]+s[1], true
			break
		}
	}
	if !done {
		switch {
		case strings.HasSuffix(w, "es") && len(w) >= 5 && (strings.ContainsRune("sxz", rune(w[len(w)-3])) || strings.HasSuffix(w[:len(w)-2], "ch") || strings.HasSuffix(w[:len(w)-2], "sh")):
			w = w[:len(w)-2]
		case strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") && !strings.HasSuffix(w, "us") && !strings.HasSuffix(w, "is") && len(w) >= 4:
			w = w[:len(w)-1]
		}
	}
	if strings.HasSuffix(w, "e") && len(w) > 4 {
		w = w[:len(w)-1]
	}
	return w
}

func stems(text string) map[string]bool {
	m := map[string]bool{}
	for _, w := range words(text) {
		m[stem(w)] = true
	}
	return m
}

// key is the cache's: the query as searched and its kind, not the count
// asked, as the console keys its cache (each read takes what it needs).
func (q query) key() string {
	h := sha256.Sum256([]byte(strings.ToLower(q.text) + "|" + q.kind()))
	return hex.EncodeToString(h[:])
}

// -- relevance and rank -----------------------------------------------------

type hit struct {
	searchResult
	Engines []string
}

func hostOf(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(p.Hostname()), "www.")
}

func under(host, dom string) bool { return host == dom || strings.HasSuffix(host, "."+dom) }

func (q query) allowed(r hit) bool {
	h := hostOf(r.URL)
	if len(q.sites) > 0 {
		ok := false
		for _, d := range q.sites {
			ok = ok || under(h, d)
		}
		if !ok {
			return false
		}
	}
	if len(q.neg) > 0 {
		hay := r.Title + " " + r.Snippet + " " + r.URL
		st := stems(hay)
		low := fold(strings.ToLower(hay))
		for _, w := range q.neg {
			ws := words(w)
			switch {
			case len(ws) == 1 && st[stem(ws[0])]: // -car leaves out "Cars" too
				return false
			case len(ws) > 1 && strings.Contains(low, fold(w)): // -example.com: its address
				return false
			}
		}
	}
	return true
}

func (q query) fields(r hit) (title, body map[string]bool) {
	title = stems(r.Title)
	body = stems(r.Snippet + " " + strings.ReplaceAll(hostOf(r.URL), ".", " "))
	if p, err := url.Parse(r.URL); err == nil {
		for k := range stems(p.Path) {
			body[k] = true
		}
	}
	return title, body
}

func overlap(a, b map[string]bool) int {
	n := 0
	for k := range a {
		if b[k] {
			n++
		}
	}
	return n
}

// relevant: 2 of the query's terms in the result for a query of 4 or more,
// else 1 (soft: 1).
func (q query) relevant(r hit, soft bool) bool {
	if !q.allowed(r) {
		return false
	}
	if len(q.stems) == 0 {
		return true
	}
	title, body := q.fields(r)
	for k := range title {
		body[k] = true
	}
	need := 1
	if !soft && len(q.stems) >= 4 && len(q.real) >= 2 {
		need = 2
	}
	// a filler word ("set", "up", "today") is a third of a hit
	hits3 := 0
	for k := range q.stems {
		if body[k] {
			if q.real[k] {
				hits3 += 3
			} else {
				hits3++
			}
		}
	}
	return hits3 >= 3*need
}

var domainTier = map[string]float64{
	"wikipedia.org": 1.0, "britannica.com": 0.9, "github.com": 0.95, "stackoverflow.com": 0.95, "stackexchange.com": 0.9,
	"serverfault.com": 0.9, "superuser.com": 0.9, "askubuntu.com": 0.9, "docs.python.org": 1.0, "python.org": 0.9,
	"pkg.go.dev": 1.0, "go.dev": 1.0, "docs.rs": 1.0, "rust-lang.org": 0.95, "developer.mozilla.org": 1.0,
	"learn.microsoft.com": 0.9, "kernel.org": 0.9, "archlinux.org": 0.9, "debian.org": 0.9, "ubuntu.com": 0.8,
	"readthedocs.io": 0.85, "npmjs.com": 0.8, "pypi.org": 0.85, "crates.io": 0.85, "man7.org": 0.9, "arxiv.org": 0.9,
	"gov.uk": 1.0, "bbc.co.uk": 0.9, "bbc.com": 0.9, "reuters.com": 0.95, "apnews.com": 0.95, "theguardian.com": 0.85,
	"medium.com": 0.5, "dev.to": 0.55, "reddit.com": 0.6, "youtube.com": 0.5, "quora.com": 0.25, "msn.com": 0.3,
	"pinterest.com": 0, "facebook.com": 0.15, "tiktok.com": 0.15, "everything2.com": 0.1, "zhihu.com": 0.15,
	"csdn.net": 0.15, "wiktionary.org": 0.1, "merriam-webster.com": 0.1, "dictionary.cambridge.org": 0.1,
}

func tier(host string) float64 {
	best, t := "", 0.4
	for d, v := range domainTier {
		if under(host, d) && len(d) > len(best) {
			best, t = d, v
		}
	}
	if best == "" && (strings.HasPrefix(host, "docs.") || strings.HasPrefix(host, "developer.") || strings.Contains(host, ".readthedocs.")) {
		t = 0.85
	}
	return t
}

func recency(published string, now time.Time) float64 {
	s := strings.TrimSpace(published)
	if len(s) < 10 {
		return 0
	}
	d, err := time.Parse("2006-01-02", s[:10])
	if err != nil {
		return 0
	}
	age := now.Sub(d).Hours() / 24
	switch {
	case age < -2:
		return 0
	case age <= 2:
		return 1
	case age <= 7:
		return 0.7
	case age <= 30:
		return 0.4
	case age <= 365:
		return 0.1
	}
	return 0
}

// rank orders results: 2.0 x title terms + 1.0 x snippet terms + 1.5 x the
// domain's tier + the engine's weight + 1.0 x recency (news-like queries) +
// the order given + a quoted phrase found; at most 3 from one site first.
func (q query) rank(rs []hit, now time.Time) []hit {
	type sc struct {
		s float64
		i int
	}
	n := float64(len(q.stems))
	if n == 0 {
		n = 1
	}
	scores := make([]sc, len(rs))
	for i, r := range rs {
		title, body := q.fields(r)
		ew, known := 0.5, false
		for _, e := range r.Engines {
			if w, ok := engineWeight[e]; ok && (!known || w > ew) {
				ew, known = w, true
			}
		}
		s := 2.0*float64(overlap(q.stems, title))/n + float64(overlap(q.stems, body))/n + 1.5*tier(hostOf(r.URL)) + 0.6*ew
		s += 0.5 / float64(1+i)
		if len(r.Engines) > 1 {
			s += 0.25
		}
		if q.newsy {
			s += recency(r.Published, now)
		}
		hay := strings.ToLower(r.Title + " " + r.Snippet)
		for _, p := range q.phrases {
			if strings.Contains(hay, p) {
				s += 0.75
				break
			}
		}
		scores[i] = sc{s, i}
	}
	sort.SliceStable(scores, func(a, b int) bool { return scores[a].s > scores[b].s })
	per := map[string]int{}
	var first, late []hit
	for _, x := range scores {
		r := rs[x.i]
		h := hostOf(r.URL)
		per[h]++
		if per[h] > 3 {
			late = append(late, r)
		} else {
			first = append(first, r)
		}
	}
	return append(first, late...)
}

// pick is the relevant results ranked; when none is, the softly relevant.
func (q query) pick(rs []hit, now time.Time) []hit {
	var good []hit
	for _, r := range rs {
		if q.relevant(r, false) {
			good = append(good, r)
		}
	}
	if len(good) == 0 {
		for _, r := range rs {
			if q.relevant(r, true) {
				good = append(good, r)
			}
		}
	}
	return q.rank(good, now)
}

// -- the cache --------------------------------------------------------------

type cacheEntry struct {
	at      time.Time
	until   time.Time
	results []searchResult
	source  string
	asked   int    // results the source was asked for
	note    string // the Note line the answer came with ("" for none)
}

type searchCache struct {
	mu sync.Mutex
	m  map[string]cacheEntry
}

// get is the entry for k when it is fresh and holds num results, or all
// its source had: asked for fewer than num, it is no answer for num.
func (c *searchCache) get(k string, num int, now time.Time) (cacheEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[k]
	if ok && !now.Before(e.until) {
		delete(c.m, k)
		ok = false
	}
	if !ok || (e.asked < num && len(e.results) >= e.asked) {
		return cacheEntry{}, false
	}
	return e, true
}

// put keeps up to cacheKeep results for their own ttl; past cacheMax the
// oldest entries go (never one still fresh before an older one).
func (c *searchCache) put(k string, rs []searchResult, source string, asked int, ttl time.Duration, now time.Time, note ...string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]cacheEntry{}
	}
	if len(rs) > cacheKeep {
		rs = rs[:cacheKeep]
	}
	e := cacheEntry{at: now, until: now.Add(ttl), results: rs, source: source, asked: asked}
	if len(note) > 0 {
		e.note = note[0]
	}
	c.m[k] = e
	for len(c.m) > cacheMax {
		oldK, oldAt := "", now.Add(time.Hour)
		for kk, e := range c.m {
			if e.at.Before(oldAt) {
				oldK, oldAt = kk, e.at
			}
		}
		delete(c.m, oldK)
	}
}

// -- the Kyro console -------------------------------------------------------

type consoleSource struct {
	url string // …/v1/kyro/web/search
	key string // Authorization: Bearer, for a console set up with a key

	mu      sync.Mutex
	http    *http.Client // carries its sign-in; the route may hand a new one
	off     bool         // the console has no such endpoint (an older one)
	skipTil time.Time    // refused or busy: left out until then
}

// consoleAnswer is POST /v1/kyro/web/search's answer. Fallback is the
// console's reason for answering from Exa ("" when it did not, or, from a
// console before the field, when it does not say).
type consoleAnswer struct {
	Object   string          `json:"object"`
	Provider string          `json:"provider"`
	Cached   bool            `json:"cached"`
	Fallback json.RawMessage `json:"fallback"` // null or the reason; read loosely
	Results  []struct {
		Title     string `json:"title"`
		URL       string `json:"url"`
		Published string `json:"published"`
		Snippet   string `json:"snippet"`
	} `json:"results"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// consoleResult is what the console answered and how: its provider
// ("searxng" or "exa"; "" from a console that does not say), whether it
// came from its cache, and the reason it used Exa in place of SearXNG.
type consoleResult struct {
	results  []searchResult
	provider string
	cached   bool
	fallback string
}

// via names the source for SearchSource: "console", then the provider,
// then "fallback" and "cached" when they apply ("console:exa:fallback").
func (r consoleResult) via() string {
	v := "console"
	if p := strings.ToLower(strings.TrimSpace(r.provider)); p == "searxng" || p == "exa" {
		v += ":" + p
		if p == "exa" && r.fallback != "" {
			v += ":fallback"
		}
	}
	if r.cached {
		v += ":cached"
	}
	return v
}

func (s *consoleSource) usable(now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.off && !now.Before(s.skipTil)
}

func (s *consoleSource) skip(d time.Duration) {
	s.mu.Lock()
	s.skipTil = time.Now().Add(d)
	s.mu.Unlock()
}

// search asks the console for num results of the query as the user gave
// it (the console reads its operators and rewrites it itself) and its kind.
func (s *consoleSource) search(ctx context.Context, q string, kind string, num int) (consoleResult, error) {
	ctx, cancel := context.WithTimeout(ctx, consoleSearchTimeout)
	defer cancel()
	body, _ := json.Marshal(map[string]any{"query": q, "num": num, "kind": kind})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.url, bytes.NewReader(body))
	if err != nil {
		return consoleResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if s.key != "" {
		req.Header.Set("Authorization", "Bearer "+s.key)
	}
	s.mu.Lock()
	hc := s.http
	s.mu.Unlock()
	resp, err := hc.Do(req)
	if err != nil {
		s.skip(time.Minute)
		return consoleResult{}, fmt.Errorf("the Kyro console could not be reached (%s)", describeNet(err))
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxAnswerBytes))
	var a consoleAnswer
	bad := json.Unmarshal(raw, &a) != nil
	msg := ""
	if a.Error != nil {
		msg = oneLine(cutRunes(a.Error.Message, 200))
	}
	switch {
	case resp.StatusCode == http.StatusOK && (bad || a.Object != "" && a.Object != "web.search"):
		s.skip(time.Minute)
		return consoleResult{}, errors.New("the Kyro console sent no search answer")
	case resp.StatusCode == http.StatusOK:
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed:
		s.mu.Lock()
		s.off = true // a console from before the endpoint: not asked again
		s.mu.Unlock()
		return consoleResult{}, errors.New("the Kyro console has no web search yet")
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		s.skip(10 * time.Minute)
		return consoleResult{}, fmt.Errorf("the Kyro console refused the search (%d%s)", resp.StatusCode, withMsg(msg))
	case resp.StatusCode == http.StatusTooManyRequests:
		wait := time.Minute
		if n, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && n > 0 {
			wait = min(time.Duration(n)*time.Second, 5*time.Minute)
		}
		s.skip(wait)
		return consoleResult{}, fmt.Errorf("the Kyro console's search is busy (429%s)", withMsg(msg))
	default:
		s.skip(time.Minute)
		return consoleResult{}, fmt.Errorf("the Kyro console's search failed (%d%s)", resp.StatusCode, withMsg(msg))
	}
	out := consoleResult{provider: a.Provider, cached: a.Cached}
	var why string
	if json.Unmarshal(a.Fallback, &why) != nil && len(a.Fallback) > 0 && string(a.Fallback) != "null" {
		why = "SearXNG did not answer" // a reason in a shape this Kyro does not read
	}
	out.fallback = strings.TrimRight(oneLine(cutRunes(why, 200)), ". ")
	for _, r := range a.Results {
		if r.URL == "" {
			continue
		}
		out.results = append(out.results, searchResult{Title: r.Title, URL: r.URL, Published: r.Published, Snippet: collapseSpace(r.Snippet)})
	}
	return out, nil
}

func withMsg(m string) string {
	if m == "" {
		return ""
	}
	return ": " + m
}

func describeNet(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "timed out"
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		return oneLine(ue.Err.Error())
	}
	return oneLine(err.Error())
}

// -- SearXNG ----------------------------------------------------------------

type sxSource struct {
	base string
	http *http.Client
	now  func() time.Time

	mu      sync.Mutex
	until   map[string]time.Time
	strikes map[string]int
}

func newSxSource(base string) *sxSource {
	return &sxSource{base: strings.TrimRight(base, "/"), http: &http.Client{Timeout: sxCallTimeout},
		now: time.Now, until: map[string]time.Time{}, strikes: map[string]int{}}
}

func sxBackoff(reason string) time.Duration {
	r := strings.ToLower(reason)
	switch {
	case strings.Contains(r, "broken urls"):
		return 30 * time.Minute
	case strings.Contains(r, "timeout"):
		return 2 * time.Minute
	case strings.Contains(r, "too many"), strings.Contains(r, "captcha"), strings.Contains(r, "denied"),
		strings.Contains(r, "403"), strings.Contains(r, "429"), strings.Contains(r, "forbidden"):
		return 10 * time.Minute
	case strings.Contains(r, "parsing"), strings.Contains(r, "crash"), strings.Contains(r, "http error"), strings.Contains(r, "ssl"):
		return time.Minute
	}
	return 5 * time.Minute
}

func (s *sxSource) failed(e, reason string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if now.Before(s.until[e]) {
		return
	}
	s.strikes[e]++
	n := s.strikes[e]
	base := sxBackoff(reason)
	if base == time.Minute { // a parser failing on one kind of query's page: out only from the third in a row
		if n <= 2 {
			return
		}
		n -= 2
	}
	d := base << (n - 1)
	if d > backoffMax || d <= 0 {
		d = backoffMax
	}
	s.until[e] = now.Add(d)
}

func (s *sxSource) worked(e string) {
	s.mu.Lock()
	delete(s.strikes, e)
	delete(s.until, e)
	s.mu.Unlock()
}

// choose is the first n engines of list that are in and not in skip.
func (s *sxSource) choose(list []string, n int, skip map[string]bool) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	var out []string
	for _, e := range list {
		if len(out) == n {
			break
		}
		if !skip[e] && !now.Before(s.until[e]) {
			out = append(out, e)
		}
	}
	return out
}

type sxAnswer struct {
	Results []struct {
		URL           string   `json:"url"`
		Title         string   `json:"title"`
		Content       string   `json:"content"`
		PublishedDate string   `json:"publishedDate"`
		Engines       []string `json:"engines"`
		Engine        string   `json:"engine"`
	} `json:"results"`
	Unresponsive [][]any `json:"unresponsive_engines"`
}

func (s *sxSource) call(ctx context.Context, q string, engines []string, lang string) ([]hit, error) {
	v := url.Values{"q": {plainQuery(q)}, "format": {"json"}, "safesearch": {"0"}, "pageno": {"1"}}
	if len(engines) > 0 {
		v.Set("engines", strings.Join(engines, ",")) // never with categories
	}
	if lang != "" {
		v.Set("language", lang)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.base+"/search?"+v.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	resp, err := s.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("SearXNG could not be reached (%s)", describeNet(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("SearXNG answered HTTP %d (is its json format on?)", resp.StatusCode)
	}
	var a sxAnswer
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAnswerBytes)).Decode(&a); err != nil {
		return nil, errors.New("SearXNG sent no JSON (is its json format on?)")
	}
	for _, u := range a.Unresponsive {
		if len(u) > 0 {
			name, _ := u[0].(string)
			reason := ""
			if len(u) > 1 {
				reason, _ = u[1].(string)
			}
			if name != "" {
				s.failed(name, reason)
			}
		}
	}
	good, bad := map[string]int{}, map[string]int{}
	var out []hit
	seen := map[string]bool{}
	for _, r := range a.Results {
		es := r.Engines
		if len(es) == 0 && r.Engine != "" {
			es = []string{r.Engine}
		}
		p, err := url.Parse(r.URL)
		if err != nil || (p.Scheme != "http" && p.Scheme != "https") || p.Hostname() == "" {
			for _, e := range es {
				bad[e]++
			}
			continue
		}
		for _, e := range es {
			good[e]++
		}
		u := tidyURL(r.URL)
		if seen[u] || len(out) >= 100 {
			continue
		}
		seen[u] = true
		out = append(out, hit{searchResult{Title: oneLine(r.Title), URL: u, Published: r.PublishedDate, Snippet: collapseSpace(r.Content)}, es})
	}
	for e, n := range bad {
		if n > 0 && good[e] == 0 {
			s.failed(e, "broken URLs")
		}
	}
	for e, n := range good {
		if n > 0 {
			s.worked(e)
		}
	}
	return out, nil
}

// search climbs the ladder (the pinned pair, the news pair for a news
// search; the next healthy general pair; a general pair without the
// language) while fewer than sxWant relevant results came back, and gives
// up to keep results, ranked.
func (s *sxSource) search(ctx context.Context, q query, keep int) ([]searchResult, error) {
	lang := ""
	if isASCII(q.text) {
		lang = "en"
	}
	tried := map[string]bool{}
	merged := map[string]hit{}
	var order []string
	var lastErr error
	good := func() int {
		n := 0
		for _, r := range merged {
			if q.relevant(r, false) {
				n++
			}
		}
		return n
	}
	rung := func(engines []string, lang string) bool {
		for _, e := range engines {
			tried[e] = true
		}
		hs, err := s.call(ctx, q.text, engines, lang)
		if err != nil {
			lastErr = err
			return false
		}
		for _, h := range hs {
			if old, ok := merged[h.URL]; ok {
				old.Engines = append(old.Engines, h.Engines...)
				merged[h.URL] = old
				continue
			}
			merged[h.URL] = h
			order = append(order, h.URL)
		}
		return true
	}
	firstList := sxGeneral
	if q.news {
		firstList = sxNews // news first; the next rung falls back to general
	}
	if first := s.choose(firstList, sxPin, nil); len(first) > 0 {
		if !rung(first, lang) && len(merged) == 0 {
			return nil, lastErr // SearXNG down: no ladder
		}
	}
	if good() < sxWant {
		if more := s.choose(sxGeneral, sxPin, tried); len(more) > 0 {
			rung(more, lang)
		}
	}
	if good() == 0 && lang != "" {
		more := s.choose(sxGeneral, sxPin, tried)
		if len(more) == 0 {
			more = s.choose(sxGeneral, sxPin, nil)
		}
		if len(more) > 0 {
			rung(more, "")
		}
	}
	if len(merged) == 0 && lastErr != nil {
		return nil, lastErr
	}
	hs := make([]hit, 0, len(order))
	for _, u := range order {
		hs = append(hs, merged[u])
	}
	picked := q.pick(hs, s.now())
	out := make([]searchResult, 0, len(picked))
	for _, h := range picked {
		out = append(out, h.searchResult)
	}
	if len(out) > keep {
		out = out[:keep]
	}
	return out, nil
}

var reArtifact = regexp.MustCompile(`(?i)([?&])search=[^&#]*site(?:%3A|:)[^&#]*(&|$)`)

// tidyURL takes an engine's own additions off an address: Fynd appends
// ?search=<query> site:<domain>.
func tidyURL(u string) string {
	u = reArtifact.ReplaceAllStringFunc(u, func(m string) string {
		if strings.HasSuffix(m, "&") {
			return m[:1]
		}
		return ""
	})
	return strings.TrimRight(u, "?&")
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// -- the chain --------------------------------------------------------------

// SearchSource is Search with where the results came from: "console" (with
// the console's own provider and what else it said: "console:searxng",
// "console:exa:fallback", "console:searxng:cached"), "searxng" or "exa";
// "cache: <source>" from this client's cache. When an earlier source failed
// and a later one answered, the text starts with a line saying so: "Note:
// the Kyro console could not be reached (timed out); answered by SearXNG."
func (c *Client) SearchSource(ctx context.Context, query string, num int) (string, string, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return "", "", errors.New("web search needs a query")
	}
	if num <= 0 {
		num = defaultResults
	}
	if num > maxResults {
		num = maxResults
	}
	q := parseQuery(query)
	k := q.key()
	now := time.Now()
	if e, ok := c.cache.get(k, num, now); ok {
		text := formatResults(e.results, num)
		if e.note != "" { // a cached answer Exa gave says so still
			text = e.note + "\n\n" + text
		}
		return text, "cache: " + e.source, nil
	}
	ttl := cacheLong
	if q.newsy {
		ttl = cacheNews
	}
	console, sx := c.sources()
	var why []string
	note := func(by string) string {
		if len(why) == 0 {
			return ""
		}
		return "Note: " + strings.Join(why, "; ") + "; answered by " + by + "."
	}
	noted := func(text, n string) string {
		if n == "" {
			return text
		}
		return n + "\n\n" + text
	}
	if console != nil && console.usable(now) {
		// The most the console gives, so the cache answers any count.
		a, err := console.search(ctx, query, q.kind(), maxResults)
		if err == nil && len(a.results) > 0 {
			src := a.via()
			n := ""
			if a.fallback != "" && strings.EqualFold(a.provider, "exa") {
				n = "Note: on the Kyro console, " + a.fallback + "; answered by Exa."
			}
			c.cache.put(k, a.results, src, maxResults, ttl, now, n)
			return noted(formatResults(a.results, num), n), src, nil
		}
		if ctx.Err() != nil {
			return "", "", ctx.Err()
		}
		if err != nil {
			why = append(why, err.Error())
		} else {
			// an empty answer: the SearXNG set up here, then the user's own Exa, may still find it
			nothing := "the Kyro console found nothing"
			if a.fallback != "" {
				nothing += " (" + a.fallback + ")"
			}
			why = append(why, nothing)
		}
	}
	if sx != nil {
		rs, err := sx.search(ctx, q, cacheKeep)
		if err == nil && len(rs) > 0 {
			n := note("SearXNG")
			c.cache.put(k, rs, "searxng", cacheKeep, ttl, now) // no note kept: the earlier failure is past
			return noted(formatResults(rs, num), n), "searxng", nil
		}
		if ctx.Err() != nil {
			return "", "", ctx.Err()
		}
		if err != nil {
			why = append(why, err.Error())
		} else {
			why = append(why, "SearXNG found nothing relevant")
		}
	}
	raw, err := c.searchRaw(ctx, query, num)
	if err != nil {
		if len(why) > 0 && (ctx.Err() == nil) {
			return "", "", &plainError{msg: "web search is unavailable: " + strings.Join(why, "; ") + "; Exa: " +
				strings.TrimPrefix(err.Error(), "web search is unavailable: "), err: err}
		}
		return "", "", err
	}
	n := note("Exa")
	if rs := parseSearch(raw); len(rs) > 0 {
		c.cache.put(k, rs, "exa", num, ttl, now, n)
	}
	return noted(formatSearch(raw, num), n), "exa", nil
}

// Sources says where searches go, in order: "Kyro console", "SearXNG",
// "Exa".
func (c *Client) Sources() []string {
	console, sx := c.sources()
	var out []string
	if console != nil {
		out = append(out, "Kyro console")
	}
	if sx != nil {
		out = append(out, "SearXNG")
	}
	return append(out, "Exa")
}

// -- the route --------------------------------------------------------------

// Route is where searches go before Exa: the Kyro console (its /v1
// address, its API key when it uses one, and the HTTP client that carries
// its sign-in) and a SearXNG. An empty address is none.
type Route struct {
	ConsoleURL  string
	ConsoleKey  string
	ConsoleHTTP *http.Client
	SearxngURL  string
}

// sources is the console and the SearXNG searches go to now: the route
// asked again once routeEvery has passed (Options.Route), else those set up.
func (c *Client) sources() (*consoleSource, *sxSource) {
	c.routeMu.Lock()
	defer c.routeMu.Unlock()
	if c.route != nil {
		if now := c.clock(); c.routeAt.IsZero() || now.Sub(c.routeAt) >= routeEvery || now.Before(c.routeAt) {
			c.routeAt = now
			c.use(c.route())
		}
	}
	return c.console, c.sx
}

// use takes a route. A console or a SearXNG used before is the same one
// again, with its back-offs, except that a console coming back after it was
// left out of the route (signed out, then in again) is asked at once.
// Called with routeMu held, or from New.
func (c *Client) use(r Route) {
	var console *consoleSource
	if u := strings.TrimRight(strings.TrimSpace(r.ConsoleURL), "/"); u != "" {
		key := strings.TrimSpace(r.ConsoleKey)
		id := u + "\x00" + key
		console = c.consoles[id]
		if console == nil {
			console = &consoleSource{url: u + "/kyro/web/search", key: key}
			c.consoles[id] = console
		}
		hc := r.ConsoleHTTP
		if hc == nil {
			hc = &http.Client{}
		}
		console.mu.Lock()
		console.http = hc
		if c.console != console {
			console.skipTil = time.Time{}
		}
		console.mu.Unlock()
	}
	var sx *sxSource
	if u := strings.TrimRight(strings.TrimSpace(r.SearxngURL), "/"); u != "" {
		sx = c.sxs[u]
		if sx == nil {
			sx = newSxSource(u)
			c.sxs[u] = sx
		}
	}
	c.console, c.sx = console, sx
}
