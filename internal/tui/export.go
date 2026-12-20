package tui

import (
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
)

// /export saves the conversation: Markdown, or with "html" a page that
// opens in any browser (tool calls folded, dark and light), self-contained.

// exportTurn is one message for an export.
type exportTurn struct {
	role  string // "user" or "assistant"
	text  string
	tools []exportTool
}

type exportTool struct{ name, args, result string }

// exportTurns reads the conversation as the user saw it: what they typed
// (without Kyro's notes) and the replies, each with its tool calls and
// their results.
func exportTurns(msgs []provider.Message) []exportTurn {
	results := map[string]string{}
	for _, m := range msgs {
		if m.Role == "tool" {
			results[m.ToolCallID] = session.FlatText(m.Content)
		}
	}
	var out []exportTurn
	for _, m := range msgs {
		switch m.Role {
		case "user":
			t, ok := session.TypedText(m.Content)
			if !ok || strings.HasPrefix(t, "[Kyro]") || strings.HasPrefix(t, "[Summary of") {
				continue
			}
			out = append(out, exportTurn{role: "user", text: t})
		case "assistant":
			t := agent.ShownReply(strings.TrimSpace(session.StripNotes(session.FlatText(m.Content))))
			et := exportTurn{role: "assistant", text: t}
			for _, tc := range m.ToolCalls {
				et.tools = append(et.tools, exportTool{name: tc.Function.Name, args: tc.Function.Arguments, result: results[tc.ID]})
			}
			if t != "" || len(et.tools) > 0 {
				out = append(out, et)
			}
		}
	}
	return out
}

func exportMarkdown(turns []exportTurn) string {
	var b strings.Builder
	b.WriteString("# Kyro session\n\n")
	for _, t := range turns {
		if t.role == "user" {
			b.WriteString("## You\n\n" + t.text + "\n\n")
			continue
		}
		if t.text != "" {
			b.WriteString("## Kyro\n\n" + t.text + "\n\n")
		}
		for _, tc := range t.tools {
			b.WriteString("- `" + tc.name + "` " + tc.args + "\n")
		}
		if len(t.tools) > 0 {
			b.WriteString("\n")
		}
	}
	return b.String()
}

var (
	reInlineCode = regexp.MustCompile("`([^`]+)`")
	reHTMLBold   = regexp.MustCompile(`\*\*([^*]+)\*\*`)
)

// mdInline renders inline Markdown (code, bold) of escaped text.
func mdInline(s string) string {
	s = html.EscapeString(s)
	s = reInlineCode.ReplaceAllString(s, "<code>$1</code>")
	return reHTMLBold.ReplaceAllString(s, "<strong>$1</strong>")
}

// mdHTML renders the Markdown a model writes: paragraphs, headings, lists
// and code blocks.
func mdHTML(src string) string {
	var b strings.Builder
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	var para []string
	list := ""
	flush := func() {
		if len(para) > 0 {
			b.WriteString("<p>" + mdInline(strings.Join(para, " ")) + "</p>\n")
			para = nil
		}
	}
	endList := func() {
		if list != "" {
			b.WriteString("</" + list + ">\n")
			list = ""
		}
	}
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		t := strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(t, "```"):
			flush()
			endList()
			var code []string
			for i++; i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), "```"); i++ {
				code = append(code, lines[i])
			}
			b.WriteString("<pre><code>" + html.EscapeString(strings.Join(code, "\n")) + "</code></pre>\n")
		case t == "":
			flush()
			endList()
		case strings.HasPrefix(t, "#"):
			flush()
			endList()
			lvl := min(len(t)-len(strings.TrimLeft(t, "#")), 4)
			fmt.Fprintf(&b, "<h%d>%s</h%d>\n", lvl+2, mdInline(strings.TrimSpace(strings.TrimLeft(t, "#"))), lvl+2)
		case strings.HasPrefix(t, "- ") || strings.HasPrefix(t, "* "):
			flush()
			if list != "ul" {
				endList()
				b.WriteString("<ul>\n")
				list = "ul"
			}
			b.WriteString("<li>" + mdInline(t[2:]) + "</li>\n")
		case regexp.MustCompile(`^\d+[.)] `).MatchString(t):
			flush()
			if list != "ol" {
				endList()
				b.WriteString("<ol>\n")
				list = "ol"
			}
			b.WriteString("<li>" + mdInline(regexp.MustCompile(`^\d+[.)] `).ReplaceAllString(t, "")) + "</li>\n")
		default:
			endList()
			para = append(para, t)
		}
	}
	flush()
	endList()
	return b.String()
}

const exportCSS = `:root{--bg:#fbfaf8;--fg:#1c1b19;--dim:#6b6862;--line:#e4e1db;--you:#efe9df;--code:#f2efe9;--accent:#c4521f}
@media (prefers-color-scheme:dark){:root{--bg:#161514;--fg:#ecebe8;--dim:#9a968f;--line:#2c2a27;--you:#24221f;--code:#1f1d1b;--accent:#ea7a45}}
*{box-sizing:border-box}body{margin:0;background:var(--bg);color:var(--fg);font:15px/1.6 system-ui,-apple-system,"Segoe UI",sans-serif}
main{max-width:860px;margin:0 auto;padding:32px 16px 64px}header{border-bottom:1px solid var(--line);margin-bottom:24px;padding-bottom:12px}
header h1{font-size:20px;margin:0}header p{color:var(--dim);margin:4px 0 0;font-size:13px}
.you{background:var(--you);border-radius:10px;padding:10px 14px;margin:24px 0 12px;white-space:pre-wrap}
.kyro{margin:8px 0}.kyro p{margin:8px 0}h2,h3,h4,h5,h6{margin:16px 0 6px}
code{background:var(--code);border-radius:4px;padding:1px 4px;font:13px/1.5 ui-monospace,"Cascadia Code",Menlo,monospace}
pre{background:var(--code);border-radius:8px;padding:10px 12px;overflow-x:auto}pre code{padding:0;background:none}
details{border-left:2px solid var(--line);margin:6px 0;padding:2px 0 2px 12px}summary{cursor:pointer;color:var(--dim);font-size:13px}
summary b{color:var(--accent);font-weight:600}details pre{max-height:360px;font-size:12px}`

func exportHTML(turns []exportTurn, title string, when time.Time) string {
	var b strings.Builder
	b.WriteString("<!doctype html><html lang=\"en\"><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width,initial-scale=1\">")
	b.WriteString("<title>" + html.EscapeString(title) + "</title><style>" + exportCSS + "</style></head><body><main>")
	fmt.Fprintf(&b, "<header><h1>%s</h1><p>Kyro session · %s</p></header>\n", html.EscapeString(title), when.Format("Monday 2 January 2006, 15:04"))
	for _, t := range turns {
		if t.role == "user" {
			b.WriteString("<div class=\"you\">" + html.EscapeString(t.text) + "</div>\n")
			continue
		}
		b.WriteString("<div class=\"kyro\">")
		if t.text != "" {
			b.WriteString(mdHTML(t.text))
		}
		for _, tc := range t.tools {
			res := tc.result
			if len(res) > 6000 {
				res = res[:6000] + "\n…"
			}
			fmt.Fprintf(&b, "<details><summary><b>%s</b> %s</summary><pre><code>%s</code></pre>", html.EscapeString(tc.name), html.EscapeString(truncate(tc.args, 120)), html.EscapeString(tc.args))
			if res != "" {
				b.WriteString("<pre><code>" + html.EscapeString(res) + "</code></pre>")
			}
			b.WriteString("</details>\n")
		}
		b.WriteString("</div>\n")
	}
	b.WriteString("</main></body></html>\n")
	return b.String()
}

// cmdExport is /export [html|md].
func (m *model) cmdExport(how string) tea.Cmd {
	turns := exportTurns(m.a.Messages())
	if len(turns) == 0 {
		return m.say("Nothing to export yet.", "info")
	}
	stamp := time.Now().Format("2006-01-02-1504")
	var f, body string
	switch strings.ToLower(strings.TrimSpace(how)) {
	case "html", "page":
		title := "Kyro session"
		for _, t := range turns {
			if t.role == "user" {
				title = truncate(firstLineOf(t.text), 80)
				break
			}
		}
		f, body = filepath.Join(m.o.Root, "kyro-session-"+stamp+".html"), exportHTML(turns, title, time.Now())
	case "", "md", "markdown":
		f, body = filepath.Join(m.o.Root, "kyro-session-"+stamp+".md"), exportMarkdown(turns)
	default:
		return m.say("/export saves Markdown; /export html saves a page for the browser.", "info")
	}
	if err := os.WriteFile(f, []byte(body), 0o644); err != nil {
		return m.say("Cannot save: "+err.Error(), "error")
	}
	return m.say("Saved the conversation to "+f, "ok")
}
