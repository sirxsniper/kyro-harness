package tools

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

// fakeWeb answers web_fetch with a page or an error, and notes how many
// characters it was asked for.
type fakeWeb struct {
	page  string
	err   error
	asked int
}

func (w *fakeWeb) Search(context.Context, string, int) (string, error) { return "", nil }
func (w *fakeWeb) Fetch(_ context.Context, _ string, max int) (string, string, error) {
	w.asked = max
	return w.page, "direct", w.err
}

type pageError struct{ status, body string }

func (e *pageError) Error() string      { return "fetch: " + e.status }
func (e *pageError) PageStatus() string { return e.status }
func (e *pageError) PageBody() string   { return e.body }

// A long page is cut at 20,000 characters, and kept whole in a file the
// result names; a short one is given whole.
func TestWebFetchKeepsLongPagesWhole(t *testing.T) {
	env := newEnv(t)
	var b strings.Builder
	for i := 0; b.Len() < 50000; i++ {
		fmt.Fprintf(&b, "Paragraph %d of the page, with some words in it.\n", i)
	}
	w := &fakeWeb{page: b.String()}
	env.Web = w
	r := run(t, env, WebFetch{}, map[string]any{"url": "https://example.com/doc"})
	if r.IsError || w.asked != 200000 {
		t.Fatalf("%v asked %d", r.IsError, w.asked)
	}
	m := regexp.MustCompile(`\n\n\[cut: (\d+) more characters; the whole page is in (\S+): read_file it with offset, or grep_search it\]$`).FindStringSubmatch(r.Content)
	if m == nil {
		t.Fatalf("no cut note: %s", r.Content[len(r.Content)-300:])
	}
	shown := strings.TrimSuffix(r.Content, m[0])
	if n := utf8.RuneCountInString(shown); n > 20000 || n < 19800 || !strings.HasPrefix(b.String(), shown) {
		t.Fatalf("shown %d characters", n)
	}
	if fmt.Sprint(utf8.RuneCountInString(b.String())-utf8.RuneCountInString(shown)) != m[1] {
		t.Fatalf("the count of what is left: %s", m[1])
	}
	if whole, err := os.ReadFile(m[2]); err != nil || string(whole) != b.String() {
		t.Fatalf("the file holds the whole page: %v", err)
	}

	w.page = "short page"
	if r := run(t, env, WebFetch{}, map[string]any{"url": "https://example.com/"}); r.Content != "short page" {
		t.Fatalf("short: %q", r.Content)
	}
}

// A page that answered with an error shows what it said.
func TestWebFetchShowsErrorBodies(t *testing.T) {
	env := newEnv(t)
	env.Web = &fakeWeb{err: &pageError{"HTTP 500 Internal Server Error", `{"error":"nil pointer in handler"}`}}
	r := run(t, env, WebFetch{}, map[string]any{"url": "http://127.0.0.1:37931/admin"})
	if !r.IsError || r.Content != "HTTP 500 Internal Server Error\n\n{\"error\":\"nil pointer in handler\"}" {
		t.Fatalf("%+v", r)
	}
	env.Web = &fakeWeb{err: &pageError{"HTTP 500 Internal Server Error", strings.Repeat("e", 9000)}}
	if r := run(t, env, WebFetch{}, map[string]any{"url": "http://127.0.0.1/x"}); len(r.Content) > 4100 {
		t.Fatalf("a long error page is cut: %d", len(r.Content))
	}
	env.Web = &fakeWeb{err: &pageError{"HTTP 404 Not Found", ""}}
	if r := run(t, env, WebFetch{}, map[string]any{"url": "http://127.0.0.1/x"}); !r.IsError || !strings.HasPrefix(r.Content, "cannot read http://127.0.0.1/x: fetch: HTTP 404") {
		t.Fatalf("no text: %+v", r)
	}
}
