package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// The console's own provider, its cache and its reason for Exa are kept
// in the source, and a fallback it made is said in a first line.
func TestConsoleSaysItsProviderAndFallback(t *testing.T) {
	fe := &fakeExa{searchText: exaSearchText}
	for _, tc := range []struct {
		fc   *fakeConsole
		via  string
		note string
	}{
		{&fakeConsole{results: 2}, "console:searxng", ""},
		{&fakeConsole{results: 2, cached: true}, "console:searxng:cached", ""},
		{&fakeConsole{results: 2, provider: "exa", fallback: "SearXNG found nothing relevant."}, "console:exa:fallback",
			"Note: on the Kyro console, SearXNG found nothing relevant; answered by Exa.\n\n1. Console result 0"},
		{&fakeConsole{results: 2, provider: "exa"}, "console:exa", ""}, // the console in Exa-only mode
		{&fakeConsole{results: 2, provider: "exa", old: true}, "console:exa", ""},
	} {
		c := New(Options{ExaURL: serve(t, fe), ConsoleURL: serve(t, tc.fc) + "/v1"})
		out, via, err := c.SearchSource(tctx(t), "proxmox backup server", 5)
		if err != nil || via != tc.via {
			t.Fatalf("%+v: %s %v", tc.fc, via, err)
		}
		if tc.note != "" && !strings.HasPrefix(out, tc.note) || tc.note == "" && !strings.HasPrefix(out, "1. Console result 0") {
			t.Fatalf("%s:\n%s", tc.via, out)
		}
		if _, via, _ := c.SearchSource(tctx(t), "proxmox backup server", 5); via != "cache: "+tc.via {
			t.Fatalf("cached: %s", via)
		}
	}
	if fe.postCount() != 0 {
		t.Fatal("Exa asked here although the console answered")
	}

	// A 200 that is no search answer (a proxy's page) is a failure.
	page := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("<html>sign in</html>")) })
	fs := &fakeSearxng{}
	c := New(Options{ExaURL: serve(t, fe), ConsoleURL: serve(t, page) + "/v1", SearxngURL: serve(t, fs)})
	out, via, err := c.SearchSource(tctx(t), "golang context timeout", 5)
	if err != nil || via != "searxng" || !strings.HasPrefix(out, "Note: the Kyro console sent no search answer; answered by SearXNG.\n\n1. ") {
		t.Fatalf("%s %v\n%s", via, err, out)
	}
}

// When an earlier source failed and a later one answered, the answer's
// first line names what failed and who answered; an answer from the first
// source, or from the cache, has none.
func TestNoteWhenAnEarlierSourceFailed(t *testing.T) {
	gone := httptest.NewServer(http.NotFoundHandler())
	dead := gone.URL // nothing listens there once it is closed
	gone.Close()
	fs := &fakeSearxng{}
	down := &fakeConsole{status: http.StatusServiceUnavailable}
	c := New(Options{ExaURL: "http://127.0.0.1:1", ConsoleURL: serve(t, down) + "/v1", SearxngURL: serve(t, fs)})
	out, via, err := c.SearchSource(tctx(t), "golang context timeout", 5)
	if err != nil || via != "searxng" || !strings.HasPrefix(out, "Note: the Kyro console's search failed (503: nope); answered by SearXNG.\n\n1. golang context timeout answer 0") {
		t.Fatalf("%s %v\n%s", via, err, out)
	}
	if out, _, _ := c.SearchSource(tctx(t), "golang context timeout", 5); strings.HasPrefix(out, "Note:") {
		t.Fatalf("a cached answer with a note:\n%s", out)
	}

	// The console unreachable and SearXNG with nothing relevant: Exa, and
	// the line names both.
	fe := &fakeExa{searchText: exaSearchText}
	junk := &fakeSearxng{junk: true}
	c = New(Options{ExaURL: serve(t, fe), ConsoleURL: dead + "/v1", SearxngURL: serve(t, junk)})
	out, via, err = c.SearchSource(tctx(t), "go release notes", 3)
	if err != nil || via != "exa" || !strings.HasPrefix(out, "Note: the Kyro console could not be reached (") ||
		!strings.Contains(out, "); SearXNG found nothing relevant; answered by Exa.\n\n1. Go 1.27 Release Notes") {
		t.Fatalf("%s %v\n%s", via, err, out)
	}
	// The console rests a minute after that: the next search goes on
	// without it, and says nothing of it.
	out, _, _ = c.SearchSource(tctx(t), "go release notes again", 3)
	if !strings.HasPrefix(out, "Note: SearXNG found nothing relevant; answered by Exa.") {
		t.Fatalf("resting console:\n%s", out)
	}
}

// The route (where searches go before Exa) is asked before a search and
// kept a minute: a console signed in to after start is used from then, one
// signed out of is dropped, and each keeps its back-offs meanwhile.
func TestRouteAskedPerSearch(t *testing.T) {
	fc := &fakeConsole{results: 2}
	fs := &fakeSearxng{}
	consoleURL, sxURL := serve(t, fc)+"/v1", serve(t, fs)
	var mu sync.Mutex
	asked := 0
	r := Route{SearxngURL: sxURL} // not signed in yet
	c := New(Options{ExaURL: "http://127.0.0.1:1", Route: func() Route {
		mu.Lock()
		defer mu.Unlock()
		asked++
		return r
	}})
	now := time.Now()
	c.clock = func() time.Time { return now }
	set := func(nr Route) { mu.Lock(); r = nr; mu.Unlock() }

	if _, via, err := c.SearchSource(tctx(t), "first query here", 3); err != nil || via != "searxng" || asked != 1 {
		t.Fatalf("before the sign-in: %s %v asked %d", via, err, asked)
	}
	// Signed in: used once the minute is over, not before.
	set(Route{ConsoleURL: consoleURL, ConsoleHTTP: &http.Client{}, SearxngURL: sxURL})
	now = now.Add(30 * time.Second)
	if _, via, _ := c.SearchSource(tctx(t), "second query here", 3); via != "searxng" || asked != 1 {
		t.Fatalf("inside the minute: %s asked %d", via, asked)
	}
	now = now.Add(31 * time.Second)
	if _, via, _ := c.SearchSource(tctx(t), "third query here", 3); via != "console:searxng" || asked != 2 || fc.calls() != 1 {
		t.Fatalf("after the sign-in: %s asked %d console %d", via, asked, fc.calls())
	}
	if got := strings.Join(c.Sources(), ","); got != "Kyro console,SearXNG,Exa" {
		t.Fatalf("sources %s", got)
	}

	// The console busy: it rests, and a route that names it again keeps
	// the rest (the same console, not a new one).
	fc.status, fc.retry = http.StatusTooManyRequests, "120"
	if _, via, _ := c.SearchSource(tctx(t), "fourth query here", 3); via != "searxng" || fc.calls() != 2 {
		t.Fatalf("busy: %s %d", via, fc.calls())
	}
	now = now.Add(61 * time.Second)
	fc.status = 0
	if _, via, _ := c.SearchSource(tctx(t), "fifth query here", 3); via != "searxng" || asked != 3 || fc.calls() != 2 {
		t.Fatalf("the rest kept: %s asked %d console %d", via, asked, fc.calls())
	}

	// Signed out: dropped; signed in again: asked at once.
	set(Route{SearxngURL: sxURL})
	now = now.Add(61 * time.Second)
	if got := strings.Join(c.Sources(), ","); got != "SearXNG,Exa" {
		t.Fatalf("signed out: %s", got)
	}
	set(Route{ConsoleURL: consoleURL, SearxngURL: sxURL})
	now = now.Add(61 * time.Second)
	if _, via, _ := c.SearchSource(tctx(t), "sixth query here", 3); via != "console:searxng" || fc.calls() != 3 {
		t.Fatalf("signed in again: %s %d", via, fc.calls())
	}

	// SearXNG set in Settings later: used, with no console.
	set(Route{})
	now = now.Add(61 * time.Second)
	if got := strings.Join(c.Sources(), ","); got != "Exa" {
		t.Fatalf("nothing: %s", got)
	}
	set(Route{SearxngURL: sxURL + "/"})
	now = now.Add(61 * time.Second)
	n := fs.count()
	if _, via, _ := c.SearchSource(tctx(t), "seventh query here", 3); via != "searxng" || fs.count() == n {
		t.Fatalf("SearXNG set later: %s", via)
	}
}

// A news search pins the news pair first, then falls back to general
// engines; the console is told the kind; the cache key is the query and
// its kind, not the count.
func TestNewsPairAndCacheKey(t *testing.T) {
	q := parseQuery("What's the latest news on Proxmox VE 9?")
	if !q.news || !q.newsy || q.text != "Proxmox VE 9" || q.kind() != "news" {
		t.Fatalf("news query %+v", q)
	}
	for _, s := range []string{"rust headlines", "linux kernel news"} {
		if p := parseQuery(s); !p.news {
			t.Fatalf("%q is a news search", s)
		}
	}
	for _, s := range []string{"bitcoin price today", "golang context timeout", `site:bbc.co.uk news`} {
		if p := parseQuery(s); p.news {
			t.Fatalf("%q is no news search", s)
		}
	}
	if !parseQuery("bitcoin price today").newsy {
		t.Fatal("news-like, for the cache's 30 minutes and recency")
	}
	if parseQuery("Proxmox VE 9").key() == q.key() || parseQuery("latest news on proxmox ve 9").key() != q.key() {
		t.Fatal("key: the query as searched and its kind")
	}

	fs := &fakeSearxng{}
	c := New(Options{ExaURL: "http://127.0.0.1:1", SearxngURL: serve(t, fs)})
	out, via, err := c.SearchSource(tctx(t), "latest news on proxmox ve 9", 3)
	if err != nil || via != "searxng" || !strings.Contains(out, "bing-news.example") {
		t.Fatalf("%s %v\n%s", via, err, out)
	}
	if fs.queries[0]["engines"] != "bing news,google news" || fs.queries[0]["q"] != "proxmox ve 9" || fs.count() != 1 {
		t.Fatalf("news pair: %v", fs.queries)
	}
	// With the news engines out, general ones answer.
	fs2 := &fakeSearxng{down: map[string]string{"bing news": "Suspended: too many requests", "google news": "timeout"}}
	c = New(Options{ExaURL: "http://127.0.0.1:1", SearxngURL: serve(t, fs2)})
	out, _, err = c.SearchSource(tctx(t), "linux kernel news", 3)
	if err != nil || fs2.queries[1]["engines"] != "yahoo,mwmbl" || !strings.Contains(out, "yahoo.example") {
		t.Fatalf("general after news: %v %v\n%s", err, fs2.queries, out)
	}
	fs2.down = nil
	c.SearchSource(tctx(t), "rust news", 3)
	if fs2.last()["engines"] != "duckduckgo news,brave.news" {
		t.Fatalf("the news engines out, the next news pair: %v", fs2.last())
	}

	// The console is told the kind; one cached answer serves every count.
	fc := &fakeConsole{results: 10}
	c = New(Options{ExaURL: "http://127.0.0.1:1", ConsoleURL: serve(t, fc) + "/v1"})
	c.SearchSource(tctx(t), "latest news on proxmox ve 9", 2)
	if fc.bodies[0]["kind"] != "news" || fc.bodies[0]["query"] != "latest news on proxmox ve 9" {
		t.Fatalf("console body %v", fc.bodies[0])
	}
	for _, n := range []int{1, 5, 10} {
		out, via, _ := c.SearchSource(tctx(t), "latest news on proxmox ve 9", n)
		if via != "cache: console:searxng" || strings.Count(out, "\n   https://") != n {
			t.Fatalf("%d from the cache: %s\n%s", n, via, out)
		}
	}
	if fc.calls() != 1 {
		t.Fatalf("console asked %d times", fc.calls())
	}

	// An answer asked for fewer results than a later call wants, and that
	// had that many, is no answer for it.
	var sc searchCache
	now := time.Now()
	three := []searchResult{{URL: "https://a/1"}, {URL: "https://a/2"}, {URL: "https://a/3"}}
	sc.put("k", three, "exa", 3, time.Hour, now)
	if _, ok := sc.get("k", 3, now); !ok {
		t.Fatal("3 of 3")
	}
	if _, ok := sc.get("k", 5, now); ok {
		t.Fatal("3 asked, 5 wanted")
	}
	sc.put("k", three[:2], "exa", 3, time.Hour, now)
	if _, ok := sc.get("k", 5, now); !ok {
		t.Fatal("2 of 3 asked: all there is")
	}
	if _, ok := sc.get("k", 1, now.Add(2*time.Hour)); ok {
		t.Fatal("expired")
	}
	many := make([]searchResult, 30)
	sc.put("m", many, "searxng", cacheKeep, time.Hour, now)
	if e, _ := sc.get("m", 10, now); len(e.results) != cacheKeep {
		t.Fatalf("kept %d", len(e.results))
	}
}
