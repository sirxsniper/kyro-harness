package tools

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

type WebSearch struct{}

func (WebSearch) Name() string { return "web_search" }
func (WebSearch) Description() string {
	return "Search the web for free: through the Kyro console, then SearXNG, with Exa only as the fallback. Gives titles, links and short extracts; web_fetch reads a page in full."
}
func (WebSearch) Schema() map[string]any {
	return schema([]string{"query"}, map[string]any{
		"query": map[string]any{"type": "string"},
	})
}

func (WebSearch) Run(ctx context.Context, env *Env, args map[string]any) Result {
	if env.Web == nil {
		return errResult("web search is not available")
	}
	q := strings.TrimSpace(str(args, "query"))
	if q == "" {
		return errResult("query is required")
	}
	var out string
	var err error
	via := "web"
	if ss, ok := env.Web.(interface {
		SearchSource(ctx context.Context, query string, num int) (string, string, error)
	}); ok {
		out, via, err = ss.SearchSource(ctx, q, num(args, "num_results", 5))
	} else {
		out, err = env.Web.Search(ctx, q, num(args, "num_results", 5))
	}
	if err != nil {
		env.State.NoteWebFailed()
		return errResult("%v", err)
	}
	n := strings.Count(out, "\n   http")
	return Result{Content: out, Display: fmt.Sprintf("%q · %d results · %s", q, max(n, strings.Count(out, "\n1.")), searchVia(via))}
}

type WebFetch struct{}

func (WebFetch) Name() string { return "web_fetch" }
func (WebFetch) Description() string {
	return "Read a web page as text (http or https; local and private addresses are read directly)."
}
func (WebFetch) Schema() map[string]any {
	return schema([]string{"url"}, map[string]any{
		"url":    map[string]any{"type": "string"},
		"prompt": prop("string", "What to look for."),
	})
}

var reURL = regexp.MustCompile(`https?://[^\s<>"')]+`)

func (WebFetch) Run(ctx context.Context, env *Env, args map[string]any) Result {
	if env.Web == nil {
		return errResult("web fetch is not available")
	}
	u := strings.TrimSpace(str(args, "url"))
	if u == "" {
		u = reURL.FindString(str(args, "prompt"))
	}
	if u == "" {
		return errResult("url is required")
	}
	text, source, err := env.Web.Fetch(ctx, u, webFetchMax)
	if err == nil {
		env.State.NoteFetched(u)
	} else {
		env.State.NoteWebFailed()
	}
	if err != nil {
		// A page that answered with an error often says why: an API's
		// error names the cause.
		var page interface {
			PageStatus() string
			PageBody() string
		}
		if errors.As(err, &page) && strings.TrimSpace(page.PageBody()) != "" {
			return Result{Content: page.PageStatus() + "\n\n" + cutChars(strings.TrimSpace(page.PageBody()), webErrorShow),
				Display: firstLine(u, 70) + " · " + page.PageStatus(), IsError: true}
		}
		return errResult("cannot read %s: %v", u, err)
	}
	size := len(text)
	text = keepWholePage(env, text, webShow)
	head := ""
	if p := strings.TrimSpace(str(args, "prompt")); p != "" {
		head = "Looking for: " + p + "\n\n"
	}
	return Result{Content: head + text, Display: fmt.Sprintf("%s · %d KB · %s", firstLine(u, 70), size>>10, sourceName(source))}
}

const (
	webFetchMax  = 200000 // characters asked of the web service
	webShow      = 20000  // characters of a page the model is given
	webErrorShow = 4000   // characters of an error page the model is given
)

// keepWholePage cuts a long page to show characters and keeps the whole
// of it in a file, named at the end of the cut text, which the model can
// read on in.
func keepWholePage(env *Env, text string, show int) string {
	n := utf8.RuneCountInString(text)
	if n <= show {
		return text
	}
	cut := cutChars(text, show)
	rest := n - utf8.RuneCountInString(cut)
	dir := env.TmpDir
	if dir == "" {
		dir = os.TempDir()
	}
	f := filepath.Join(dir, fmt.Sprintf("web-%d.md", fileStamp()))
	if os.MkdirAll(dir, 0o700) != nil || os.WriteFile(f, []byte(text), 0o600) != nil {
		return fmt.Sprintf("%s\n\n[cut: %d more characters]", cut, rest)
	}
	return fmt.Sprintf("%s\n\n[cut: %d more characters; the whole page is in %s: read_file it with offset, or grep_search it]", cut, rest, f)
}

// cutChars is at most n characters of s, ending at a line or a word where
// one is near.
func cutChars(s string, n int) string {
	i := 0
	for pos := range s {
		if i == n {
			cut := s[:pos]
			if j := strings.LastIndexAny(cut, "\n "); j > len(cut)-200 && j > 0 {
				cut = cut[:j]
			}
			return strings.TrimRight(cut, " \t\n")
		}
		i++
	}
	return s
}

// searchVia names where a search was answered: "Kyro console (SearXNG)",
// "Kyro console (Exa fallback)", "SearXNG", "Exa" (", cached" when it came
// from a cache, the console's or this one's). s is web.SearchSource's
// source: "console:exa:fallback", "cache: searxng".
func searchVia(s string) string {
	cached := strings.HasPrefix(s, "cache: ")
	parts := strings.Split(strings.TrimPrefix(s, "cache: "), ":")
	name := map[string]string{"console": "Kyro console", "searxng": "SearXNG", "exa": "Exa"}[parts[0]]
	if name == "" {
		name = "web"
	}
	fallback := false
	for _, p := range parts[1:] {
		switch p {
		case "cached":
			cached = true
		case "fallback":
			fallback = true
		}
	}
	if parts[0] == "console" && len(parts) > 1 {
		if by := map[string]string{"searxng": "SearXNG", "exa": "Exa"}[parts[1]]; by != "" {
			if fallback {
				by += " fallback"
			}
			name += " (" + by + ")"
		}
	}
	if cached {
		name += ", cached"
	}
	return name
}

func sourceName(s string) string {
	switch s {
	case "exa":
		return "Exa"
	case "exa-pdf":
		return "Exa, a PDF"
	}
	return "direct"
}
