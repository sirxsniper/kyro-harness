package tools

import (
	"context"
	"fmt"
	"regexp"
	"strings"
)

type WebSearch struct{}

func (WebSearch) Name() string { return "web_search" }
func (WebSearch) Description() string {
	return "Search the web. Returns titles, links and short extracts. Use web_fetch to read a page in full."
}
func (WebSearch) Schema() map[string]any {
	return schema([]string{"query"}, map[string]any{
		"query": prop("string", "What to search for."),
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
	out, err := env.Web.Search(ctx, q, num(args, "num_results", 5))
	if err != nil {
		return errResult("%v", err)
	}
	n := strings.Count(out, "\n   http")
	return Result{Content: out, Display: fmt.Sprintf("%q · %d results · Exa", q, max(n, strings.Count(out, "\n1.")))}
}

type WebFetch struct{}

func (WebFetch) Name() string { return "web_fetch" }
func (WebFetch) Description() string {
	return "Read a web page as text. Give the url, and in prompt say what you are looking for."
}
func (WebFetch) Schema() map[string]any {
	return schema([]string{"url"}, map[string]any{
		"url":    prop("string", "The page to read (http or https)."),
		"prompt": prop("string", "What to look for on the page."),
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
	text, source, err := env.Web.Fetch(ctx, u, 20000)
	if err != nil {
		return errResult("cannot read %s: %v", u, err)
	}
	head := ""
	if p := strings.TrimSpace(str(args, "prompt")); p != "" {
		head = "Looking for: " + p + "\n\n"
	}
	return Result{Content: head + text, Display: fmt.Sprintf("%s · %d KB · %s", firstLine(u, 70), len(text)>>10, sourceName(source))}
}

func sourceName(s string) string {
	if s == "exa" {
		return "Exa"
	}
	return "direct"
}
