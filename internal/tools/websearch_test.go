package tools

import (
	"context"
	"strings"
	"testing"
)

// sourcedWeb answers web_search as web.Client does, with where it came from.
type sourcedWeb struct {
	fakeWeb
	out, via string
	src      string // web_fetch's source
}

func (w *sourcedWeb) SearchSource(context.Context, string, int) (string, string, error) {
	return w.out, w.via, nil
}

func (w *sourcedWeb) Fetch(context.Context, string, int) (string, string, error) {
	return w.page, w.src, nil
}

// The web_search line says where the answer came from, the console's own
// provider and fallback included, in one line; the model gets the note
// line the client put first.
func TestWebSearchSaysWhereItWasAnswered(t *testing.T) {
	list := "1. A\n   https://a.example/\n   a\n\n2. B\n   https://b.example/\n   b"
	for via, want := range map[string]string{
		"console":                     "Kyro console",
		"console:searxng":             "Kyro console (SearXNG)",
		"console:exa:fallback":        "Kyro console (Exa fallback)",
		"console:exa":                 "Kyro console (Exa)",
		"console:searxng:cached":      "Kyro console (SearXNG), cached",
		"cache: console:exa:fallback": "Kyro console (Exa fallback), cached",
		"searxng":                     "SearXNG",
		"cache: searxng":              "SearXNG, cached",
		"exa":                         "Exa",
		"something else":              "web",
	} {
		if got := searchVia(via); got != want {
			t.Errorf("searchVia(%q) = %q, want %q", via, got, want)
		}
	}
	env := newEnv(t)
	note := "Note: the Kyro console could not be reached (timed out); answered by SearXNG.\n\n"
	env.Web = &sourcedWeb{out: note + list, via: "searxng"}
	r := WebSearch{}.Run(context.Background(), env, map[string]any{"query": "a b"})
	if r.IsError || !strings.HasPrefix(r.Content, note) || r.Display != `"a b" · 2 results · SearXNG` || strings.Contains(r.Display, "\n") {
		t.Fatalf("result %+v", r)
	}
	if d := (WebSearch{}).Description(); !strings.Contains(d, "Kyro console, then SearXNG, with Exa only as the fallback") {
		t.Fatalf("description %q", d)
	}

	// A PDF Exa read is named as one.
	env.Web = &sourcedWeb{fakeWeb: fakeWeb{page: "A PDF, read by Exa (Kyro reads no PDFs itself).\n\n# Manual"}, src: "exa-pdf"}
	f := WebFetch{}.Run(context.Background(), env, map[string]any{"url": "https://example.com/manual.pdf"})
	if f.IsError || !strings.HasSuffix(f.Display, "· Exa, a PDF") || !strings.HasPrefix(f.Content, "A PDF, read by Exa") {
		t.Fatalf("pdf %+v", f)
	}
}
