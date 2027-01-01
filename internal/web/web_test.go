package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/mcp"
)

// The input schemas Exa's hosted server returned from tools/list.
const exaSearchSchema = `{"type":"object","properties":{"query":{"type":"string","minLength":1},"numResults":{"type":"number"},"objective":{"type":"string","minLength":1,"maxLength":4096}},"required":["query","objective"],"additionalProperties":false}`
const exaFetchSchema = `{"type":"object","properties":{"urls":{"type":"array","items":{"type":"string"}},"maxCharacters":{"type":"number","minimum":1}},"required":["urls"],"additionalProperties":false}`

func schema(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestSearchArgsMapping(t *testing.T) {
	args := searchArgs(schema(t, exaSearchSchema), "go generics", 5)
	if args["query"] != "go generics" || args["numResults"] != 5 {
		t.Fatalf("exa schema args = %v", args)
	}
	if obj, _ := args["objective"].(string); !strings.Contains(obj, "go generics") {
		t.Fatalf("objective not filled: %v", args)
	}

	args = searchArgs(schema(t, `{"properties":{"q":{"type":"string"},"num_results":{"type":"integer","maximum":8}},"required":["q"]}`), "x", 10)
	if !reflect.DeepEqual(args, map[string]any{"q": "x", "num_results": 8}) {
		t.Fatalf("q/num_results args = %v", args)
	}

	args = searchArgs(schema(t, `{"properties":{"searchTerm":{"type":"string"},"maxResultCount":{"type":"integer","minimum":1},"safe":{"type":"boolean","default":true},"mode":{"type":"string","enum":["fast","deep"]},"lang":{"type":"string"}},"required":["searchTerm","safe","mode"]}`), "x", 3)
	want := map[string]any{"searchTerm": "x", "maxResultCount": 3, "safe": true, "mode": "fast"}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("unusual names args = %v, want %v", args, want)
	}

	args = searchArgs(nil, "x", 4)
	if !reflect.DeepEqual(args, map[string]any{"query": "x", "numResults": 4}) {
		t.Fatalf("no-schema args = %v", args)
	}
}

func TestFetchArgsMapping(t *testing.T) {
	const u = "https://example.com/a"
	args := fetchArgs(schema(t, exaFetchSchema), u, 1234)
	if !reflect.DeepEqual(args, map[string]any{"urls": []string{u}, "maxCharacters": 1234}) {
		t.Fatalf("urls array args = %v", args)
	}
	args = fetchArgs(schema(t, `{"properties":{"url":{"type":"string"},"max_chars":{"type":"integer","maximum":1000}},"required":["url"]}`), u, 5000)
	if !reflect.DeepEqual(args, map[string]any{"url": u, "max_chars": 1000}) {
		t.Fatalf("url string args = %v", args)
	}
	args = fetchArgs(schema(t, `{"properties":{"targetLinks":{"type":["array","null"],"items":{"type":"string"}}},"required":["targetLinks"]}`), u, 10)
	if !reflect.DeepEqual(args, map[string]any{"targetLinks": []string{u}}) {
		t.Fatalf("link array args = %v", args)
	}
	args = fetchArgs(schema(t, `{"properties":{"ids":{"type":"array","items":{"type":"string"}},"livecrawl":{"type":"string","enum":["never","always"]}},"required":["ids","livecrawl"]}`), u, 10)
	if !reflect.DeepEqual(args, map[string]any{"ids": []string{u}, "livecrawl": "never"}) {
		t.Fatalf("ids args = %v", args)
	}
}

const exaSearchText = `Title: Go 1.27 Release Notes - The Go Programming Language
URL: https://go.dev/doc/go1.27
Published: 2026-08-12T00:00:00.000Z
Author: N/A
Highlights:
## Introduction to Go 1.27

The latest Go release, version 1.27, arrives in August 2026.

...

## Changes to the language

Go 1.27 now supports generic methods.

---

Title: Go blog
URL: https://go.dev/blog/
Published: N/A
Author: N/A
Highlights:
Posts about Go.

---

Title: Third
URL: https://example.com/third
Highlights:
Third snippet.`

func TestParseAndFormatSearch(t *testing.T) {
	rs := parseSearch(exaSearchText)
	if len(rs) != 3 {
		t.Fatalf("parsed %d results: %+v", len(rs), rs)
	}
	if rs[0].Title != "Go 1.27 Release Notes - The Go Programming Language" || rs[0].URL != "https://go.dev/doc/go1.27" {
		t.Fatalf("first result = %+v", rs[0])
	}
	if rs[0].Snippet != "Introduction to Go 1.27 The latest Go release, version 1.27, arrives in August 2026. Changes to the language Go 1.27 now supports generic methods." {
		t.Fatalf("snippet = %q", rs[0].Snippet)
	}
	out := formatSearch(exaSearchText, 2)
	want := "1. Go 1.27 Release Notes - The Go Programming Language\n   https://go.dev/doc/go1.27 (2026-08-12)\n   Introduction to Go 1.27 The latest Go release, version 1.27, arrives in August 2026. Changes to the language Go 1.27 now supports generic methods.\n\n2. Go blog\n   https://go.dev/blog/\n   Posts about Go."
	if out != want {
		t.Fatalf("formatted:\n%s\nwant:\n%s", out, want)
	}

	// Long results stay inside the budget.
	var b strings.Builder
	for i := range 10 {
		fmt.Fprintf(&b, "Title: Result %d\nURL: https://example.com/%d\nHighlights:\n%s\n\n", i, i, strings.Repeat("lorem ipsum dolor ", 200))
	}
	out = formatSearch(b.String(), 10)
	if n := runeLen(out); n > searchBudget {
		t.Fatalf("formatted search is %d characters", n)
	}
	if !strings.Contains(out, "10. Result 9") || !strings.Contains(out, "…") {
		t.Fatalf("all ten results with cut snippets expected:\n%s", out)
	}

	// JSON-shaped answers are understood too.
	js := `{"results":[{"title":"A","url":"https://a.example","highlights":["first","second"]}]}`
	if out := formatSearch(js, 5); out != "1. A\n   https://a.example\n   first second" {
		t.Fatalf("json formatted: %q", out)
	}
}

// fakeExa is a Streamable HTTP MCP endpoint shaped like Exa's.
type fakeExa struct {
	status       int // when set, every POST answers this status
	searchText   string
	fetchText    string
	fetchIsError bool
	delay        time.Duration // before answering tools/call

	mu    sync.Mutex
	posts int
	calls []map[string]any // arguments of each tools/call, with "_tool"
	ua    string
	key   string
}

func (f *fakeExa) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodDelete {
		return
	}
	f.mu.Lock()
	f.posts++
	f.ua, f.key = r.Header.Get("User-Agent"), r.Header.Get("x-api-key")
	status := f.status
	f.mu.Unlock()
	if status != 0 {
		http.Error(w, "limited", status)
		return
	}
	var msg struct {
		ID     json.RawMessage `json:"id"`
		Method string          `json:"method"`
		Params struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		} `json:"params"`
	}
	body, _ := io.ReadAll(r.Body)
	_ = json.Unmarshal(body, &msg)
	var result any
	switch msg.Method {
	case "initialize":
		w.Header().Set("Mcp-Session-Id", "s1")
		result = map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}}
	case "tools/list":
		var s1, s2 map[string]any
		_ = json.Unmarshal([]byte(exaSearchSchema), &s1)
		_ = json.Unmarshal([]byte(exaFetchSchema), &s2)
		result = map[string]any{"tools": []any{
			map[string]any{"name": "web_search_exa", "inputSchema": s1},
			map[string]any{"name": "web_fetch_exa", "inputSchema": s2},
		}}
	case "tools/call":
		if f.delay > 0 {
			select {
			case <-time.After(f.delay):
			case <-r.Context().Done():
				return
			}
		}
		args := msg.Params.Arguments
		args["_tool"] = msg.Params.Name
		f.mu.Lock()
		f.calls = append(f.calls, args)
		f.mu.Unlock()
		text, isErr := f.searchText, false
		if msg.Params.Name == "web_fetch_exa" {
			text, isErr = f.fetchText, f.fetchIsError
		}
		result = map[string]any{"content": []any{map[string]any{"type": "text", "text": text}}, "isError": isErr}
	default:
		w.WriteHeader(http.StatusAccepted)
		return
	}
	out, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": result})
	w.Header().Set("Content-Type", "text/event-stream")
	fmt.Fprintf(w, "event: message\ndata: %s\n\n", out)
}

func (f *fakeExa) toolCalls() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]any(nil), f.calls...)
}

func (f *fakeExa) postCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.posts
}

// site serves the pages direct fetches read.
func site(t *testing.T) *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/page", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, `<html><head><title>Direct page</title></head><body><nav>menu</nav><p>Hello from <a href="/other">the site</a>.</p></body></html>`)
	})
	mux.HandleFunc("/plain", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprint(w, "  plain\n  text  ")
	})
	mux.HandleFunc("/md", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		fmt.Fprint(w, "# Title\n\n* a")
	})
	mux.HandleFunc("/json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"a": 1}`)
	})
	mux.HandleFunc("/img", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte{0x89, 'P', 'N', 'G'})
	})
	mux.HandleFunc("/latin1", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=iso-8859-1")
		_, _ = w.Write([]byte("caf\xe9 \x93quoted\x94"))
	})
	mux.HandleFunc("/missing", func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	})
	mux.HandleFunc("/ua", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprint(w, r.Header.Get("User-Agent"))
	})
	mux.HandleFunc("/redir/", func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Path, "/redir/"))
		if n == 0 {
			w.Header().Set("Content-Type", "text/plain")
			fmt.Fprint(w, "arrived")
			return
		}
		http.Redirect(w, r, fmt.Sprintf("/redir/%d", n-1), http.StatusFound)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// newWithExa is a client of the fake Exa that takes every host for a
// public one: the test pages are served on this machine, and a public name
// is never looked up.
func newWithExa(t *testing.T, f *fakeExa, key string) *Client {
	t.Helper()
	exa := httptest.NewServer(f)
	t.Cleanup(exa.Close)
	c := New(Options{ExaURL: exa.URL, ExaKey: key})
	c.local = func(context.Context, string) bool { return false }
	return c
}

func tctx(t *testing.T) context.Context {
	c, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	t.Cleanup(cancel)
	return c
}

func TestSearchThroughExa(t *testing.T) {
	f := &fakeExa{searchText: exaSearchText}
	c := newWithExa(t, f, "")
	out, err := c.Search(tctx(t), "  go release notes ", 0)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out, "1. Go 1.27 Release Notes") || !strings.Contains(out, "3. Third\n   https://example.com/third\n   Third snippet.") {
		t.Fatalf("search output:\n%s", out)
	}
	calls := f.toolCalls()
	if len(calls) != 1 {
		t.Fatalf("tool calls = %v", calls)
	}
	a := calls[0]
	if a["_tool"] != "web_search_exa" || a["query"] != "go release notes" || a["numResults"] != float64(5) {
		t.Fatalf("search arguments = %v", a)
	}
	if obj, _ := a["objective"].(string); obj == "" {
		t.Fatalf("objective missing: %v", a)
	}
	if f.ua != DefaultUserAgent || f.key != "" {
		t.Fatalf("headers: ua=%q key=%q", f.ua, f.key)
	}

	// num is capped at 10 and the schema is not listed again.
	if _, err := c.Search(tctx(t), "x", 50); err != nil {
		t.Fatal(err)
	}
	if got := f.toolCalls()[1]["numResults"]; got != float64(10) {
		t.Fatalf("numResults = %v", got)
	}
	if _, err := c.Search(tctx(t), " ", 3); err == nil {
		t.Fatal("empty query accepted")
	}
}

func TestSearchErrors(t *testing.T) {
	cases := []struct {
		status int
		key    string
		want   string
	}{
		{http.StatusTooManyRequests, "", "web search is unavailable: Exa's free limit was reached (429); try again later or add an Exa key in /connect"},
		{http.StatusForbidden, "", "web search is unavailable: Exa refused keyless access (403), which happens over IPv6 or through a proxy; add an Exa key in /connect"},
		{http.StatusUnauthorized, "bad-key", "web search is unavailable: Exa rejected the API key; check it in /connect"},
		{http.StatusInternalServerError, "", "web search failed: HTTP 500"},
	}
	for _, tc := range cases {
		f := &fakeExa{status: tc.status}
		c := newWithExa(t, f, tc.key)
		_, err := c.Search(tctx(t), "anything", 3)
		if err == nil || err.Error() != tc.want {
			t.Errorf("status %d: got %v\nwant %s", tc.status, err, tc.want)
			continue
		}
		var he *mcp.HTTPError
		if !errors.As(err, &he) || he.Status != tc.status {
			t.Errorf("status %d: cause not kept: %v", tc.status, err)
		}
		if tc.key != "" && f.key != tc.key {
			t.Errorf("key header = %q", f.key)
		}
	}

	// An error result (isError) whose text speaks of a rate limit counts as
	// a 429.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var msg struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		_ = json.NewDecoder(r.Body).Decode(&msg)
		var result any = map[string]any{"protocolVersion": "2025-06-18"}
		switch msg.Method {
		case "tools/list":
			result = map[string]any{"tools": []any{map[string]any{"name": "web_search_exa"}}}
		case "tools/call":
			result = map[string]any{"content": []any{map[string]any{"type": "text", "text": "You have hit the free rate limit. Please add an API key."}}, "isError": true}
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": msg.ID, "result": result})
	}))
	defer srv.Close()
	c := New(Options{ExaURL: srv.URL})
	_, err := c.Search(tctx(t), "x", 3)
	if err == nil || !strings.Contains(err.Error(), "free limit was reached (429)") {
		t.Fatalf("rate-limit error result: %v", err)
	}
}

// blockDirect makes every direct read fail as a site that refuses the
// connection would, so Fetch goes on to Exa (and nothing reaches the net).
func blockDirect(c *Client) {
	c.directHTTP = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("connection refused")
	})}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestFetchThroughExa(t *testing.T) {
	page := "# Example Domain\nURL: https://example.com/\n\nThis domain is for use in examples."
	f := &fakeExa{fetchText: page}
	c := newWithExa(t, f, "")
	blockDirect(c)
	text, source, err := c.Fetch(tctx(t), "https://example.com/#frag", 0)
	if err != nil {
		t.Fatal(err)
	}
	if source != "exa" || text != page {
		t.Fatalf("source=%s text=%q", source, text)
	}
	a := f.toolCalls()[0]
	if a["_tool"] != "web_fetch_exa" || !reflect.DeepEqual(a["urls"], []any{"https://example.com/"}) {
		t.Fatalf("fetch arguments = %v", a)
	}
	if got := a["maxCharacters"]; got != float64(exaAskChars(defaultMaxChars)) {
		t.Fatalf("maxCharacters = %v", got)
	}

	// A long page is cut with an exact count of what is left.
	full := "# T\nURL: https://example.com/\n\n" + strings.Repeat("abcd ", 2000)
	f.fetchText = full
	text, _, err = c.Fetch(tctx(t), "https://example.com/", 1000)
	if err != nil {
		t.Fatal(err)
	}
	body, note, ok := strings.Cut(text, "\n\n[cut: ")
	if !ok || runeLen(body) > 1000 || !strings.HasPrefix(full, body) {
		t.Fatalf("cut text wrong: %q", text)
	}
	if want := fmt.Sprintf("%d more characters]", runeLen(strings.TrimRight(full, " "))-runeLen(body)); note != want {
		t.Fatalf("note %q, want %q", note, want)
	}
}

func TestFetchReadsDirectFirst(t *testing.T) {
	web := site(t)
	f := &fakeExa{fetchText: "# from Exa\nURL: https://x/\n\nExa's copy"}
	c := newWithExa(t, f, "")
	text, source, err := c.Fetch(tctx(t), web.URL+"/page", 0)
	if err != nil || source != "direct" {
		t.Fatalf("direct: %s %v", source, err)
	}
	if want := "# Direct page\n\nHello from the site (" + web.URL + "/other)."; text != want {
		t.Fatalf("text = %q", text)
	}
	if f.postCount() != 0 {
		t.Fatal("Exa was asked for a page the site served")
	}

	// A site that refuses us, rate-limits us or sends a bot check: Exa.
	mux := http.NewServeMux()
	mux.HandleFunc("/blocked", func(w http.ResponseWriter, r *http.Request) { http.Error(w, "no", http.StatusForbidden) })
	mux.HandleFunc("/limited", func(w http.ResponseWriter, r *http.Request) { http.Error(w, "slow down", http.StatusTooManyRequests) })
	mux.HandleFunc("/check", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<html><head><title>Just a moment...</title></head><body><p>Enable JavaScript and cookies to continue</p></body></html>`)
	})
	mux.HandleFunc("/gone", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	odd := httptest.NewServer(mux)
	t.Cleanup(odd.Close)
	for _, p := range []string{"/blocked", "/limited", "/check"} {
		text, source, err := c.Fetch(tctx(t), odd.URL+p, 0)
		if err != nil || source != "exa" || !strings.Contains(text, "Exa's copy") {
			t.Fatalf("%s: %q %s %v", p, text, source, err)
		}
	}
	// A page that is not there: its own 404, Exa not asked.
	n := f.postCount()
	if _, _, err := c.Fetch(tctx(t), odd.URL+"/gone", 0); err == nil || !strings.Contains(err.Error(), "HTTP 404") {
		t.Fatalf("404: %v", err)
	}
	if f.postCount() != n {
		t.Fatal("Exa was asked for a page that is not there")
	}

	// Exa failing too: the site's error with Exa's; after Exa's 429 it is
	// not asked again for a while.
	f2 := &fakeExa{status: http.StatusTooManyRequests}
	c = newWithExa(t, f2, "")
	if _, _, err := c.Fetch(tctx(t), odd.URL+"/check", 0); err == nil || !strings.Contains(err.Error(), "Exa could not read it either") {
		t.Fatalf("both failing: %v", err)
	}
	n = f2.postCount()
	if _, _, err := c.Fetch(tctx(t), odd.URL+"/check", 0); err == nil {
		t.Fatal("a bot check read as a page")
	}
	if f2.postCount() != n {
		t.Fatal("Exa was asked again inside the 429 back-off")
	}
}

func TestDirectFetch(t *testing.T) {
	web := site(t)
	// Exa is out of the way: every fetch below is direct.
	c := newWithExa(t, &fakeExa{status: http.StatusTooManyRequests}, "")

	get := func(path string, max int) (string, error) {
		text, src, err := c.Fetch(tctx(t), web.URL+path, max)
		if err == nil && src != "direct" {
			t.Fatalf("%s served by %s", path, src)
		}
		return text, err
	}
	if got, err := get("/plain", 0); err != nil || got != "plain\n  text" {
		t.Fatalf("plain: %q %v", got, err)
	}
	if got, err := get("/md", 0); err != nil || got != "# Title\n\n* a" {
		t.Fatalf("markdown: %q %v", got, err)
	}
	if got, err := get("/json", 0); err != nil || got != `{"a": 1}` {
		t.Fatalf("json: %q %v", got, err)
	}
	if got, err := get("/latin1", 0); err != nil || got != "café “quoted”" {
		t.Fatalf("latin1: %q %v", got, err)
	}
	if got, err := get("/ua", 0); err != nil || got != DefaultUserAgent {
		t.Fatalf("user agent: %q %v", got, err)
	}
	if _, err := get("/img", 0); err == nil || !strings.Contains(err.Error(), "not a text page (content-type image/png)") {
		t.Fatalf("image: %v", err)
	}
	if _, err := get("/missing", 0); err == nil || !strings.Contains(err.Error(), "HTTP 404") {
		t.Fatalf("404: %v", err)
	}
	if got, err := get("/redir/5", 0); err != nil || got != "arrived" {
		t.Fatalf("5 redirects: %q %v", got, err)
	}
	if _, err := get("/redir/6", 0); err == nil || !strings.Contains(err.Error(), "redirects") {
		t.Fatalf("6 redirects: %v", err)
	}
	if got, err := get("/page", 20); err != nil || !strings.Contains(got, "\n\n[cut: ") {
		t.Fatalf("cut: %q %v", got, err)
	}
	for _, bad := range []string{"ftp://example.com/x", "file:///etc/passwd", "example.com", "", "http://"} {
		if _, _, err := c.Fetch(tctx(t), bad, 0); err == nil || !strings.Contains(err.Error(), "only http and https") {
			t.Fatalf("%q: %v", bad, err)
		}
	}
}

func TestStatus(t *testing.T) {
	c := newWithExa(t, &fakeExa{}, "")
	state, ping, err := c.Status(tctx(t))
	// An answer from this machine can come within one tick of Windows' clock.
	if err != nil || state != "free, no key" || ping < 0 {
		t.Fatalf("ok: %q %v %v", state, ping, err)
	}
	c = newWithExa(t, &fakeExa{}, "k")
	if state, _, err := c.Status(tctx(t)); err != nil || state != "ok, with key" {
		t.Fatalf("with key: %q %v", state, err)
	}
	c = newWithExa(t, &fakeExa{status: http.StatusTooManyRequests}, "")
	if state, _, err := c.Status(tctx(t)); err == nil || state != "rate limited" {
		t.Fatalf("429: %q %v", state, err)
	}
	c = newWithExa(t, &fakeExa{status: http.StatusForbidden}, "")
	if state, _, err := c.Status(tctx(t)); err == nil || state != "needs a key (IPv6 or proxy)" {
		t.Fatalf("403: %q %v", state, err)
	}
	dead := httptest.NewServer(http.NotFoundHandler())
	deadURL := dead.URL
	dead.Close()
	c = New(Options{ExaURL: deadURL})
	if state, ping, err := c.Status(tctx(t)); err == nil || state != "unreachable" || ping != 0 {
		t.Fatalf("unreachable: %q %v %v", state, ping, err)
	}

	// A 429 seen on a search is still reported while it is recent.
	f := &fakeExa{status: http.StatusTooManyRequests}
	c = newWithExa(t, f, "")
	_, _ = c.Search(tctx(t), "x", 1)
	f.mu.Lock()
	f.status = 0
	f.mu.Unlock()
	if state, _, _ := c.Status(tctx(t)); state != "rate limited" {
		t.Fatalf("recent 429: %q", state)
	}
}
