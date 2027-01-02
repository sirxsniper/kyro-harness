package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeConsole answers POST /v1/kyro/web/search as a Kyro console does, or
// the status set; records each body and Authorization header.
type fakeConsole struct {
	mu       sync.Mutex
	status   int
	retry    string
	bodies   []map[string]any
	auth     []string
	results  int
	provider string // "" is "searxng"
	fallback string // the reason it used Exa; "" sends null
	cached   bool
	old      bool // a console from before "fallback" and "cached"
}

func (f *fakeConsole) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Path != "/v1/kyro/web/search" || r.Method != http.MethodPost {
		http.NotFound(w, r)
		return
	}
	var b map[string]any
	_ = json.NewDecoder(r.Body).Decode(&b)
	f.bodies = append(f.bodies, b)
	f.auth = append(f.auth, r.Header.Get("Authorization"))
	if f.status != 0 {
		if f.retry != "" {
			w.Header().Set("Retry-After", f.retry)
		}
		w.WriteHeader(f.status)
		fmt.Fprint(w, `{"error":{"message":"nope"}}`)
		return
	}
	var rs []map[string]any
	for i := 0; i < f.results; i++ {
		rs = append(rs, map[string]any{"title": fmt.Sprintf("Console result %d", i), "url": fmt.Sprintf("https://c.example/%d", i),
			"published": "2026-12-30", "snippet": "from the console"})
	}
	a := map[string]any{"object": "web.search", "provider": cmpOr(f.provider, "searxng"), "results": rs}
	if !f.old {
		a["cached"], a["fallback"] = f.cached, nil
		if f.fallback != "" {
			a["fallback"] = f.fallback
		}
	}
	_ = json.NewEncoder(w).Encode(a)
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (f *fakeConsole) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.bodies)
}

// fakeSearxng answers /search?format=json per pinned engine; down engines
// are listed as unresponsive, broken ones give URLs without a host.
type fakeSearxng struct {
	mu      sync.Mutex
	queries []map[string]string
	down    map[string]string
	broken  map[string]bool
	junk    bool
}

func (f *fakeSearxng) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	q := map[string]string{}
	for k, v := range r.URL.Query() {
		q[k] = v[0]
	}
	f.queries = append(f.queries, q)
	engines := strings.Split(q["engines"], ",")
	if q["engines"] == "" {
		engines = []string{"bing"}
	}
	var res []map[string]any
	var unresp [][]string
	for _, e := range engines {
		if why, ok := f.down[e]; ok {
			unresp = append(unresp, []string{e, why})
			continue
		}
		for i := 0; i < 3; i++ {
			u := fmt.Sprintf("https://%s.example/%d", strings.NewReplacer(" ", "-", ".", "-").Replace(e), i)
			if f.broken[e] {
				u = "http:///url?opi=1&q=x"
			}
			title := q["q"] + fmt.Sprintf(" answer %d", i)
			if f.junk {
				title = "unrelated page"
			}
			res = append(res, map[string]any{"url": u, "title": title, "content": "about it", "engines": []string{e}})
		}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"results": res, "unresponsive_engines": unresp})
}

func (f *fakeSearxng) last() map[string]string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.queries) == 0 {
		return nil
	}
	return f.queries[len(f.queries)-1]
}

func (f *fakeSearxng) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.queries)
}

func serve(t *testing.T, h http.Handler) string {
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return s.URL
}

func TestSearchPrefersTheConsole(t *testing.T) {
	fc := &fakeConsole{results: 3}
	fs := &fakeSearxng{}
	fe := &fakeExa{searchText: exaSearchText}
	exa := serve(t, fe)
	c := New(Options{ExaURL: exa, ConsoleURL: serve(t, fc) + "/v1/", ConsoleKey: "sk-test", SearxngURL: serve(t, fs)})
	out, src, err := c.SearchSource(tctx(t), "proxmox lxc nfs", 3)
	if err != nil || src != "console:searxng" {
		t.Fatalf("console: %s %v", src, err)
	}
	if !strings.HasPrefix(out, "1. Console result 0\n   https://c.example/0 (2026-12-30)\n   from the console") || strings.Contains(out, "4. ") {
		t.Fatalf("output:\n%s", out)
	}
	// The most it gives, so the cache answers any count; the kind as the
	// console takes it.
	if fc.bodies[0]["query"] != "proxmox lxc nfs" || fc.bodies[0]["num"] != float64(10) || fc.bodies[0]["kind"] != "general" || fc.auth[0] != "Bearer sk-test" {
		t.Fatalf("sent %v %v", fc.bodies, fc.auth)
	}
	if fs.count() != 0 || fe.postCount() != 0 {
		t.Fatal("SearXNG or Exa asked although the console answered")
	}
	// The same search again, for more results: the cache, keyed without
	// the count (the console gave 3 of the 10 asked: all it had).
	fc.results = 0
	if out, src, err := c.SearchSource(tctx(t), "proxmox  lxc nfs", 8); err != nil || src != "cache: console:searxng" || fc.calls() != 1 || !strings.Contains(out, "3. Console result 2") {
		t.Fatalf("cache: %s %v %d\n%s", src, err, fc.calls(), out)
	}
	if got := c.Sources(); strings.Join(got, ",") != "Kyro console,SearXNG,Exa" {
		t.Fatalf("sources %v", got)
	}
}

func TestSearchFallsToSearxngThenExa(t *testing.T) {
	fc := &fakeConsole{status: http.StatusTooManyRequests, retry: "30"}
	fs := &fakeSearxng{}
	fe := &fakeExa{searchText: exaSearchText}
	c := New(Options{ExaURL: serve(t, fe), ConsoleURL: serve(t, fc) + "/v1", SearxngURL: serve(t, fs)})
	out, src, err := c.SearchSource(tctx(t), "golang context timeout", 5)
	if err != nil || src != "searxng" || !strings.Contains(out, "golang context timeout answer 0") {
		t.Fatalf("searxng: %s %v\n%s", src, err, out)
	}
	q := fs.last()
	if q["engines"] != "yahoo,mwmbl" || q["categories"] != "" || q["format"] != "json" || q["language"] != "en" {
		t.Fatalf("searxng query %v", q)
	}
	// The console is left out while its Retry-After runs.
	if _, _, err := c.SearchSource(tctx(t), "another query", 5); err != nil || fc.calls() != 1 {
		t.Fatalf("console asked again inside its back-off: %d %v", fc.calls(), err)
	}
	// An older console without the endpoint is never asked again.
	old := &fakeConsole{status: http.StatusNotFound}
	c = New(Options{ExaURL: serve(t, fe), ConsoleURL: serve(t, old) + "/v1", SearxngURL: serve(t, fs)})
	c.console.skipTil = time.Time{}
	_, _, _ = c.SearchSource(tctx(t), "first", 5)
	_, _, _ = c.SearchSource(tctx(t), "second", 5)
	if old.calls() != 1 {
		t.Fatalf("a console with no endpoint was asked %d times", old.calls())
	}

	// SearXNG with nothing relevant: Exa, the fallback.
	junk := &fakeSearxng{junk: true}
	c = New(Options{ExaURL: serve(t, fe), SearxngURL: serve(t, junk)})
	out, src, err = c.SearchSource(tctx(t), "go release notes", 3)
	if err != nil || src != "exa" || !strings.HasPrefix(out, "Note: SearXNG found nothing relevant; answered by Exa.\n\n1. Go 1.27 Release Notes") {
		t.Fatalf("exa fallback: %s %v\n%s", src, err, out)
	}
	// pinned pair, next pair, without the language
	if junk.count() != 3 {
		t.Fatalf("ladder calls %d", junk.count())
	}

	// Everything failing says each reason.
	down := &fakeConsole{status: http.StatusServiceUnavailable}
	fe2 := &fakeExa{status: http.StatusTooManyRequests}
	c = New(Options{ExaURL: serve(t, fe2), ConsoleURL: serve(t, down) + "/v1"})
	_, _, err = c.SearchSource(tctx(t), "anything", 3)
	if err == nil || !strings.Contains(err.Error(), "the Kyro console's search failed (503: nope)") || !strings.Contains(err.Error(), "Exa") {
		t.Fatalf("all failing: %v", err)
	}
}

func TestSearxngBackoffAndGate(t *testing.T) {
	fs := &fakeSearxng{down: map[string]string{"yahoo": "Suspended: too many requests"}, broken: map[string]bool{"mwmbl": true}}
	c := New(Options{ExaURL: "http://127.0.0.1:1", SearxngURL: serve(t, fs)})
	now := time.Now()
	c.sx.now = func() time.Time { return now }
	out, src, err := c.SearchSource(tctx(t), "proxmox lxc nfs", 5)
	if err != nil || src != "searxng" || !strings.Contains(out, "https://fynd.example/0") {
		t.Fatalf("%s %v\n%s", src, err, out)
	}
	if strings.Contains(out, "http:///") {
		t.Fatal("a URL with no host was handed on")
	}
	if fs.queries[0]["engines"] != "yahoo,mwmbl" || fs.queries[1]["engines"] != "fynd,google" {
		t.Fatalf("queries %v", fs.queries)
	}
	fs.down, fs.broken = nil, nil
	_, _, _ = c.SearchSource(tctx(t), "second query here", 5)
	if fs.last()["engines"] != "fynd,google" {
		t.Fatalf("yahoo and mwmbl not left out: %v", fs.last())
	}
	now = now.Add(11 * time.Minute) // yahoo's 10 minutes over, mwmbl's 30 not
	_, _, _ = c.SearchSource(tctx(t), "third query here", 5)
	if fs.last()["engines"] != "yahoo,fynd" {
		t.Fatalf("after the backoff: %v", fs.last())
	}

	// site: and -term are enforced here, whatever the engine gave.
	q := parseQuery(`site:www.docs.python.org pathlib "glob pattern" -windows`)
	if !q.ops || strings.Join(q.sites, ",") != "docs.python.org" || q.neg[0] != "windows" || q.phrases[0] != "glob pattern" {
		t.Fatalf("query %+v", q)
	}
	if q.allowed(hit{searchResult: searchResult{URL: "https://calmcode.io/x"}}) ||
		!q.allowed(hit{searchResult: searchResult{URL: "https://docs.python.org/3/library/pathlib.html"}}) ||
		q.allowed(hit{searchResult: searchResult{URL: "https://docs.python.org/w", Title: "pathlib on windows"}}) {
		t.Fatal("operators not enforced")
	}
	g := parseQuery("golang context WithTimeout example")
	if g.relevant(hit{searchResult: searchResult{URL: "https://mybib.com/", Title: "Citation generator", Snippet: "golang"}}, false) ||
		!g.relevant(hit{searchResult: searchResult{URL: "https://golang.cafe/x", Title: "Golang Context WithTimeout Example"}}, false) {
		t.Fatal("gate")
	}
	if a := parseQuery("Can you find the best budget mechanical keyboard?"); a.text != "the best budget mechanical keyboard" {
		t.Fatalf("rewrite %q", a.text)
	}
	for _, w := range []string{"replacing", "replaced", "replaces", "replace"} {
		if stem(w) != "replac" {
			t.Fatalf("stem(%s) = %s", w, stem(w))
		}
	}
	if stem("libraries") != "library" || stem("classes") != "class" || stem("class") != "class" || stem("attributes") != stem("attribute") {
		t.Fatal("stems")
	}
	rs := parseQuery("rust serde rename_all attribute").rank([]hit{
		{searchResult: searchResult{URL: "https://www.merriam-webster.com/dictionary/attribute", Title: "Attribute definition"}},
		{searchResult: searchResult{URL: "https://serde.rs/container-attrs.html", Title: "Container attributes · Serde", Snippet: "rename_all rust serde"}},
	}, time.Now())
	if rs[0].URL != "https://serde.rs/container-attrs.html" {
		t.Fatalf("rank %v", rs)
	}
}

func TestParseErrorGraceAndTidyURL(t *testing.T) {
	s := newSxSource("http://127.0.0.1:1")
	now := time.Now()
	s.now = func() time.Time { return now }
	s.failed("yahoo", "parsing error")
	s.failed("yahoo", "parsing error")
	if got := s.choose(sxGeneral, 1, nil); len(got) != 1 || got[0] != "yahoo" {
		t.Fatalf("two parse errors left yahoo out: %v", got)
	}
	s.failed("yahoo", "parsing error")
	if got := s.choose(sxGeneral, 1, nil); got[0] == "yahoo" {
		t.Fatal("three parse errors in a row kept yahoo in")
	}
	for in, want := range map[string]string{
		"https://docs.rs/serde/?search=rust+serde+site%3Adocs.rs":         "https://docs.rs/serde/",
		"https://g.example/x?a=1&search=q+site%3Ag.example&b=2":           "https://g.example/x?a=1&b=2",
		"https://g.example/x?search=plain":                                "https://g.example/x?search=plain",
		"https://github.com/golang/go/issues/1?search=go+site:github.com": "https://github.com/golang/go/issues/1",
	} {
		if got := tidyURL(in); got != want {
			t.Fatalf("tidyURL(%s) = %s, want %s", in, got, want)
		}
	}
}

func TestChallengePage(t *testing.T) {
	if !challengePage("# Just a moment...\n\nEnable JavaScript and cookies to continue") || challengePage("# Proxmox\n\nA page.") {
		t.Fatal("challenge")
	}
}
