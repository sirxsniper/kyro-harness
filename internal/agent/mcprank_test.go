package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// rankTool is an MCP tool as a server lists it: a name, a description and
// the properties of its input schema.
type rankTool struct {
	name, desc string
	props      map[string]any
}

func (t rankTool) Name() string        { return t.name }
func (t rankTool) Description() string { return t.desc }
func (t rankTool) Schema() map[string]any {
	return map[string]any{"type": "object", "properties": t.props}
}
func (t rankTool) Run(ctx context.Context, env *tools.Env, args map[string]any) tools.Result {
	return tools.Result{Content: "ran " + t.name}
}

// tool makes a rankTool whose parameters are strings, except one given as
// name{a,b} (an object with those properties) or name[a,b] (a list of them).
func tool(name, desc string, params ...string) rankTool {
	props := map[string]any{}
	for _, p := range params {
		if i := strings.IndexAny(p, "{["); i > 0 {
			inner := map[string]any{}
			for _, q := range strings.Split(strings.Trim(p[i:], "{}[]"), ",") {
				inner[q] = map[string]any{"type": "string"}
			}
			obj := map[string]any{"type": "object", "properties": inner}
			if p[i] == '[' {
				props[p[:i]] = map[string]any{"type": "array", "items": obj}
			} else {
				props[p[:i]] = obj
			}
			continue
		}
		props[p] = map[string]any{"type": "string"}
	}
	return rankTool{name, desc, props}
}

// realTools are the tools of servers people connect (GitHub, the file
// system, Slack, Playwright, Atlassian, Sentry, Postgres, time, Notion), with
// their descriptions and parameters as those servers give them.
func realTools() []tools.Tool {
	ts := []rankTool{
		tool("github__create_issue", "Create a new issue in a GitHub repository", "owner", "repo", "title", "body", "assignees", "labels", "milestone"),
		tool("github__list_issues", "List issues in a GitHub repository with filtering options", "owner", "repo", "state", "labels", "sort", "direction", "since", "page", "per_page"),
		tool("github__get_issue", "Get details of a specific issue in a GitHub repository.", "owner", "repo", "issue_number"),
		tool("github__update_issue", "Update an existing issue in a GitHub repository", "owner", "repo", "issue_number", "title", "body", "state", "labels", "assignees"),
		tool("github__add_issue_comment", "Add a comment to an existing issue", "owner", "repo", "issue_number", "body"),
		tool("github__create_pull_request", "Create a new pull request in a GitHub repository", "owner", "repo", "title", "body", "head", "base", "draft"),
		tool("github__list_pull_requests", "List and filter repository pull requests", "owner", "repo", "state", "head", "base", "sort"),
		tool("github__merge_pull_request", "Merge a pull request", "owner", "repo", "pull_number", "commit_title", "merge_method"),
		tool("github__get_pull_request_files", "Get the list of files changed in a pull request", "owner", "repo", "pull_number"),
		tool("github__search_repositories", "Search for GitHub repositories", "query", "page", "perPage"),
		tool("github__search_code", "Search for code across GitHub repositories", "q", "sort", "order", "per_page", "page"),
		tool("github__get_file_contents", "Get the contents of a file or directory from a GitHub repository", "owner", "repo", "path", "branch"),
		tool("github__create_or_update_file", "Create or update a single file in a GitHub repository", "owner", "repo", "path", "content", "message", "branch", "sha"),
		tool("github__push_files", "Push multiple files to a GitHub repository in a single commit", "owner", "repo", "branch", "files[path,content]", "message"),
		tool("github__create_branch", "Create a new branch in a GitHub repository", "owner", "repo", "branch", "from_branch"),
		tool("github__list_commits", "Get list of commits of a branch in a GitHub repository", "owner", "repo", "sha", "page", "perPage"),
		tool("github__fork_repository", "Fork a GitHub repository to your account or specified organization", "owner", "repo", "organization"),
		tool("filesystem__read_file", "Read the complete contents of a file from the file system.", "path"),
		tool("filesystem__write_file", "Create a new file or completely overwrite an existing file with new content.", "path", "content"),
		tool("filesystem__list_directory", "Get a detailed listing of all files and directories in a specified path.", "path"),
		tool("filesystem__search_files", "Recursively search for files and directories matching a pattern.", "path", "pattern", "excludePatterns"),
		tool("filesystem__move_file", "Move or rename files and directories.", "source", "destination"),
		tool("filesystem__create_directory", "Create a new directory or ensure a directory exists.", "path"),
		tool("filesystem__get_file_info", "Retrieve detailed metadata about a file or directory.", "path"),
		tool("slack__slack_list_channels", "List public channels in the workspace with pagination", "limit", "cursor"),
		tool("slack__slack_post_message", "Post a new message to a Slack channel", "channel_id", "text"),
		tool("slack__slack_reply_to_thread", "Reply to a specific message thread in Slack", "channel_id", "thread_ts", "text"),
		tool("slack__slack_add_reaction", "Add a reaction emoji to a message", "channel_id", "timestamp", "reaction"),
		tool("slack__slack_get_channel_history", "Get recent messages from a channel", "channel_id", "limit"),
		tool("slack__slack_get_users", "Get a list of all users in the workspace with their basic profile information", "cursor", "limit"),
		tool("playwright__browser_navigate", "Navigate to a URL", "url"),
		tool("playwright__browser_take_screenshot", "Take a screenshot of the current page", "filename", "fullPage"),
		tool("playwright__browser_click", "Perform click on a web page", "element", "ref"),
		tool("playwright__browser_type", "Type text into editable element", "element", "ref", "text", "submit"),
		tool("atlassian__jira_create_issue", "Create a new Jira ticket in a project", "project_key", "summary", "issue_type", "description"),
		tool("atlassian__jira_search", "Search Jira tickets using JQL (Jira Query Language)", "jql", "fields", "limit"),
		tool("atlassian__confluence_search", "Search Confluence content using simple terms or CQL", "query", "limit"),
		tool("sentry__get_issue_details", "Retrieve issue details from Sentry for a specific Issue ID", "issue_id", "organization_slug"),
		tool("postgres__query", "Run a read-only SQL query", "sql"),
		tool("time__get_current_time", "Get current time in a specific timezones", "timezone"),
		tool("time__convert_time", "Convert time between timezones", "source_timezone", "time", "target_timezone"),
		tool("notion__createPage", "Creates a page in a Notion workspace", "parent{page_id,database_id}", "properties"),
		tool("notion__queryDatabase", "Query a Notion database", "database_id", "filter", "sorts"),
	}
	out := make([]tools.Tool, len(ts))
	for i, t := range ts {
		out[i] = t
	}
	return out
}

func names(ts []tools.Tool) []string {
	out := make([]string, len(ts))
	for i, t := range ts {
		out[i] = t.Name()
	}
	return out
}

func TestMCPSearchRanksRealTools(t *testing.T) {
	all := realTools()
	cases := []struct {
		query string
		first string   // the best
		top   []string // the best len(top), in any order ("" first: not checked)
	}{
		// Several words, none of them all in one tool: any word finds.
		{query: "send a message to a slack channel", first: "slack__slack_post_message"},
		{query: "new ticket for the login bug", first: "atlassian__jira_create_issue"},
		{query: "commit history of a branch", first: "github__list_commits"},
		{query: "take a screenshot of the page", first: "playwright__browser_take_screenshot"},
		{query: "current time in Tokyo", first: "time__get_current_time"},
		{query: "rename a file", first: "filesystem__move_file"},
		{query: "open a pull request for my branch", top: []string{
			"github__create_pull_request", "github__list_pull_requests", "github__merge_pull_request", "github__get_pull_request_files"}},
		// Plurals and verb forms meet.
		{query: "list issues", first: "github__list_issues"},
		{query: "listing all the issues", first: "github__list_issues"},
		{query: "merging pull requests", first: "github__merge_pull_request"},
		// A word found in the description only, a synonym of the name's.
		{query: "tickets", top: []string{"atlassian__jira_create_issue", "atlassian__jira_search"}},
		{query: "rename", first: "filesystem__move_file"},
		// A word found in the parameters' names only.
		{query: "organization slug", first: "sentry__get_issue_details"},
		{query: "timezone", top: []string{"time__convert_time", "time__get_current_time"}},
		{query: "thread_ts", first: "slack__slack_reply_to_thread"},
		// camelCase names and parameters.
		{query: "query database", first: "notion__queryDatabase"},
		{query: "query db", first: "notion__queryDatabase"},
		{query: "create page", first: "notion__createPage"},
		{query: "full page", first: "playwright__browser_take_screenshot"},
		// Short forms and synonyms.
		{query: "fork repo", first: "github__fork_repository"},
		{query: "make a PR", top: []string{
			"github__create_pull_request", "github__list_pull_requests", "github__merge_pull_request", "github__get_pull_request_files"}},
		{query: "remove reaction", first: "slack__slack_add_reaction"},
		// A tool's name comes first.
		{query: "github__get_file_contents", first: "github__get_file_contents"},
		{query: "read_file", first: "filesystem__read_file"},
		{query: "sql", first: "postgres__query"},
	}
	for _, c := range cases {
		got := names(rankMCP(all, c.query))
		if len(got) == 0 {
			t.Errorf("%q: nothing found", c.query)
			continue
		}
		if c.first != "" && got[0] != c.first {
			t.Errorf("%q: first %s, want %s (got %v)", c.query, got[0], c.first, got[:min(5, len(got))])
		}
		if len(c.top) > 0 {
			if len(got) < len(c.top) {
				t.Errorf("%q: %d found, want at least %d", c.query, len(got), len(c.top))
				continue
			}
			best := slices.Clone(got[:len(c.top)])
			want := slices.Clone(c.top)
			slices.Sort(best)
			slices.Sort(want)
			if !slices.Equal(best, want) {
				t.Errorf("%q: best %v, want %v", c.query, got[:len(c.top)], c.top)
			}
		}
	}
}

// heldOutTools are realTools and a few more servers' (news, analytics, AWS,
// Xcode): the held-out queries below were written after the ranking was
// tuned on TestMCPSearchRanksRealTools' and were not used to tune it.
func heldOutTools() []tools.Tool {
	return append(realTools(),
		tool("news__get_headlines", "Get the latest news headlines for a topic", "topic", "country"),
		tool("analytics__run_report", "Build a sales report for a date range", "start_date", "end_date", "metrics"),
		tool("aws__s3_list_buckets", "List S3 buckets in the AWS account", "region"),
		tool("xcode__build_ios_app", "Build an iOS app with Xcode", "scheme", "destination"),
	)
}

func TestMCPSearchHeldOut(t *testing.T) {
	all := heldOutTools()
	cases := []struct {
		query, first string
		notTop       []string // none of these in the first three
	}{
		{query: "latest news", first: "news__get_headlines", notTop: []string{"github__create_issue", "notion__createPage"}},
		{query: "new page", first: "notion__createPage", notTop: []string{"news__get_headlines"}},
		{query: "create report", first: "analytics__run_report"},
		{query: "adding a comment to an issue", first: "github__add_issue_comment"},
		{query: "list my aws buckets", first: "aws__s3_list_buckets"},
		{query: "build the ios app", first: "xcode__build_ios_app"},
		{query: "reply in a thread", first: "slack__slack_reply_to_thread"},
		{query: "search confluence pages", first: "atlassian__confluence_search"},
		{query: "convert 3pm London to New York time", first: "time__convert_time"},
		{query: "files changed in a PR", first: "github__get_pull_request_files"},
		{query: "run sql", first: "postgres__query"},
		{query: "user profiles in slack", first: "slack__slack_get_users"},
		{query: "emoji reaction", first: "slack__slack_add_reaction"},
		{query: "take a full page screenshot", first: "playwright__browser_take_screenshot"},
		{query: "edit a file in the repo", first: "github__create_or_update_file"},
	}
	for _, c := range cases {
		got := names(rankMCP(all, c.query))
		if len(got) == 0 || got[0] != c.first {
			t.Errorf("%q: got %v, want %s first", c.query, got[:min(5, len(got))], c.first)
			continue
		}
		for _, n := range c.notTop {
			if i := slices.Index(got, n); i >= 0 && i < 3 {
				t.Errorf("%q: %s at %d: %v", c.query, n, i, got[:min(5, len(got))])
			}
		}
	}
}

func TestMCPSearchAllWordsBeforeSome(t *testing.T) {
	got := names(rankMCP(realTools(), "create github issue"))
	at := func(name string) int {
		i := slices.Index(got, name)
		if i < 0 {
			t.Fatalf("%s not found: %v", name, got)
		}
		return i
	}
	if got[0] != "github__create_issue" {
		t.Fatalf("all three words first: %v", got[:5])
	}
	// Two of the words, then one (create_directory), then only a word that
	// stands for one (add_reaction: add for create).
	for _, two := range []string{"atlassian__jira_create_issue", "github__get_issue", "github__create_pull_request", "github__add_issue_comment"} {
		if at(two) > at("filesystem__create_directory") {
			t.Fatalf("%s before create_directory: %v", two, got)
		}
	}
	if at("filesystem__create_directory") > at("slack__slack_add_reaction") {
		t.Fatalf("a word itself before a word that stands for it: %v", got)
	}
}

func TestMCPSearchShorterWordDoesNotSayTheQuerysWord(t *testing.T) {
	// repo (a parameter) only begins report: it finds create_issue, but a
	// tool that says report comes before it, though create_issue also says
	// create.
	ts := []tools.Tool{
		tool("github__create_issue", "Create a new issue in a GitHub repository", "owner", "repo", "title"),
		tool("analytics__report", "Build a sales report", "start", "end"),
	}
	if got := names(rankMCP(ts, "create report")); !slices.Equal(got, []string{"analytics__report", "github__create_issue"}) {
		t.Fatalf("got %v", got)
	}
	// A longer word the query's begins does say it: config in configuration.
	ts = []tools.Tool{
		tool("app__update_configuration", "Change the app's settings", "key", "value"),
		tool("app__update_user", "Change a user", "id"),
	}
	if got := names(rankMCP(ts, "update config")); got[0] != "app__update_configuration" {
		t.Fatalf("got %v", got)
	}
}

func TestMCPSearchLongQuery(t *testing.T) {
	// A query of many words looks for the first 32 of them.
	q := strings.Repeat("zzz ", 40) + "weather"
	ts := []tools.Tool{tool("wx__forecast", "Look up the weather for a city", "city")}
	if n := len(queryWords(q)); n != 2 {
		t.Fatalf("zzz once, and weather: %d words", n)
	}
	var many []string
	for i := range 40 {
		many = append(many, fmt.Sprintf("w%d", i))
	}
	if n := len(queryWords(strings.Join(many, " "))); n != rankMaxWords {
		t.Fatalf("%d words looked for", n)
	}
	if got := names(rankMCP(ts, q)); !slices.Equal(got, []string{"wx__forecast"}) {
		t.Fatalf("got %v", got)
	}
}

func TestMCPSearchFindsNothing(t *testing.T) {
	if got := rankMCP(realTools(), "xylophone"); len(got) != 0 {
		t.Fatalf("got %v", names(got))
	}
}

func TestMCPSearchEmptyListsAllByName(t *testing.T) {
	all := realTools()
	for _, q := range []string{"", "  ", "?!"} {
		got := names(rankMCP(all, q))
		if len(got) != len(all) || !slices.IsSorted(got) {
			t.Fatalf("%q: %v", q, got)
		}
	}
}

func TestMCPSearchStopWordsOnly(t *testing.T) {
	// A query of words that say nothing still looks for them.
	ts := []tools.Tool{tool("a__x", "Use this tool for anything", "input"), tool("b__y", "Nothing here")}
	if got := names(rankMCP(ts, "this tool")); !slices.Equal(got, []string{"a__x"}) {
		t.Fatalf("got %v", got)
	}
}

func TestMCPSearchTiesKeepTheNamesOrder(t *testing.T) {
	// The same tool on two servers: the same score, so by name, whatever
	// order the servers connected in.
	ping := func(server string) tools.Tool { return tool(server+"__ping", "Check that the server answers") }
	for _, order := range [][]tools.Tool{
		{ping("beta"), ping("alpha"), ping("gamma")},
		{ping("gamma"), ping("alpha"), ping("beta")},
	} {
		if got := names(rankMCP(order, "ping the server")); !slices.Equal(got, []string{"alpha__ping", "beta__ping", "gamma__ping"}) {
			t.Fatalf("got %v", got)
		}
	}
}

func TestMCPSearchSameOrderWhateverTheRegistryOrder(t *testing.T) {
	all := realTools()
	r := rand.New(rand.NewSource(1))
	for _, q := range []string{"create issue", "file", "search", "get", "list channels", "page", "repository", "a b c", ""} {
		want := names(rankMCP(all, q))
		for range 5 {
			shuffled := slices.Clone(all)
			r.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
			if got := names(rankMCP(shuffled, q)); !slices.Equal(got, want) {
				t.Fatalf("%q:\n got %v\nwant %v", q, got, want)
			}
		}
	}
}

func TestMCPSearchNestedParameters(t *testing.T) {
	ts := []tools.Tool{
		tool("github__push_files", "Push several files in one commit", "owner", "files[path,content]"),
		tool("x__other", "Something else", "name"),
	}
	if got := names(rankMCP(ts, "content")); !slices.Equal(got, []string{"github__push_files"}) {
		t.Fatalf("a property of the list's items: %v", got)
	}
}

func TestSplitWords(t *testing.T) {
	for in, want := range map[string]string{
		"github__create_pull_request": "github create pull request",
		"getPullRequest":              "get pull request",
		"HTTPServer":                  "http server",
		"userIDs and ids":             "user ids and ids",
		"v2Api":                       "v2 api",
		"per-page, perPage":           "per page per page",
		"Café's menü":                 "café s menü",
		"":                            "",
	} {
		if got := strings.Join(splitWords(nil, in), " "); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestStemMeets(t *testing.T) {
	for _, group := range [][]string{
		{"issue", "issues"},
		{"create", "creates", "created", "creating"},
		{"branch", "branches"},
		{"repository", "repositories"},
		{"stop", "stopped", "stopping"},
		{"run", "running"},
		{"list", "lists", "listing", "listed"},
		{"process", "processes"},
		{"search", "searches", "searching"},
		{"pull", "pulls", "pulling"},
		{"update", "updates", "updated", "updating"},
		{"id", "ids"},
		{"status", "statuses"},
		{"embed", "embedded"},
		{"add", "adds", "adding", "added"},
		{"fix", "fixes", "fixing", "fixed"},
		{"tag", "tags", "tagging", "tagged"},
		{"get", "gets", "getting"},
		{"alias", "aliases"},
	} {
		for _, w := range group[1:] {
			if stem(w) != stem(group[0]) {
				t.Errorf("%s: %s, %s: %s", w, stem(w), group[0], stem(group[0]))
			}
		}
	}
	for _, w := range []string{"string", "class", "status", "analysis", "is", "k8s", "news", "has", "ios", "aws", "yes", "bus"} {
		if stem(w) != w {
			t.Errorf("%s: %s, want it as it is", w, stem(w))
		}
	}
	// Words that must not meet.
	for _, pair := range [][2]string{{"news", "new"}, {"caring", "car"}, {"string", "str"}, {"aws", "aw"}, {"ios", "io"}} {
		if stem(pair[0]) == stem(pair[1]) {
			t.Errorf("%s and %s meet as %s", pair[0], pair[1], stem(pair[0]))
		}
	}
}

func TestMCPSearchShowsTheBest20(t *testing.T) {
	reg := tools.NewRegistry()
	for i := range 25 {
		reg.Add(tool(fmt.Sprintf("srv__tool_%02d", i), strings.Repeat("thing ", 1+i%3)+"here"))
	}
	reg.Add(tool("srv__other", "Nothing to see"))
	res := mcpSearch{reg: reg}.Run(context.Background(), nil, map[string]any{"query": "things"})
	if !strings.HasPrefix(res.Content, "25 MCP tools match, the best first. Run one with mcp_call") || !strings.Contains(res.Content, "The first 20:") {
		t.Fatalf("head: %q", res.Content[:120])
	}
	if n := strings.Count(res.Content, "\n  parameters: "); n != 20 {
		t.Fatalf("%d shown", n)
	}
	if strings.Contains(res.Content, "srv__other") {
		t.Fatal("a tool without the word")
	}
	// The ones that say it most often first (tool_02: three times).
	if i, j := strings.Index(res.Content, "srv__tool_02:"), strings.Index(res.Content, "srv__tool_00:"); i < 0 || j >= 0 && j < i {
		t.Fatalf("order: %q", res.Content)
	}
	all := mcpSearch{reg: reg}.Run(context.Background(), nil, map[string]any{"query": ""})
	if !strings.HasPrefix(all.Content, "26 MCP tools match. Run one") {
		t.Fatalf("empty query: %q", all.Content[:80])
	}
	none := mcpSearch{reg: reg}.Run(context.Background(), nil, map[string]any{"query": "xylophone"})
	if none.Display != "no match" {
		t.Fatalf("no match: %+v", none)
	}
}

// The model's list holds mcp_search from the start of every conversation:
// what it says of itself stays the same, so the start of every request does.
func TestMCPSearchDefinitionUnchanged(t *testing.T) {
	b, _ := json.Marshal(tools.Def(mcpSearch{}))
	want := `{"type":"function","function":{"name":"mcp_search","description":"Find tools of the connected MCP servers that are not in your list: by words in their name or description (empty: all). Run one with mcp_call.","parameters":{"properties":{"query":{"description":"Words to look for; empty lists them all.","type":"string"}},"type":"object"}}}`
	if string(b) != want {
		t.Fatalf("mcp_search's definition changed:\n%s", b)
	}
}

func BenchmarkRankMCP(b *testing.B) {
	var all []tools.Tool
	for s := range 7 { // about 300 tools from 21 servers
		for _, t := range realTools() {
			rt := t.(rankTool)
			rt.name = fmt.Sprintf("s%d", s) + rt.name
			all = append(all, rt)
		}
	}
	b.ResetTimer()
	for range b.N {
		rankMCP(all, "open a pull request for my branch")
	}
}
