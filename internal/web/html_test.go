package web

import (
	"net/url"
	"strings"
	"testing"
)

const samplePage = `<!DOCTYPE html>
<html><head><title>Sample Page</title><style>body{color:red}</style><script>var x=1;</script></head>
<body>
<header><nav><a href="/">Home</a> <a href="/about">About</a></nav><div>Site banner</div></header>
<main>
<article>
<header><h1>Sample Page</h1><p class="byline">By  Someone</p></header>
<h2>Getting   started</h2>
<p>This is   a
   paragraph with <b>bold</b> and <a href="/docs/intro">the intro</a>.</p>
<p>Visit <a href="https://example.com/">https://example.com/</a>, <a href="https://go.dev">go.dev</a> or <a href="#top">jump</a>.</p>
<h4>Details <a href="#details" class="anchor">¶</a></h4>
<ul>
  <li>First item</li>
  <li>Second item
    <ul><li>Nested one</li><li>Nested two</li></ul>
  </li>
  <li hidden>Hidden item</li>
</ul>
<p>Run <code>go test ./...</code> now.<br>Second   line.</p>
<pre><code class="language-go">func main() {
	fmt.Println("hi")
}
</code></pre>
<blockquote><p>Quoted text.</p></blockquote>
<table><tr><th>Name</th><th>Value</th></tr><tr><td>alpha</td><td><a href="/a">one</a></td></tr></table>
<div aria-hidden="true">decorative</div>
<div style="display: none">invisible</div>
<form><input name="q"><button>Search</button></form>
<noscript>Enable JS</noscript>
<script>console.log("x")</script>
<svg><text>vector</text></svg>
</article>
<aside>Related links</aside>
</main>
<footer>Copyright 2026</footer>
</body></html>`

func TestHTMLToText(t *testing.T) {
	base, _ := url.Parse("https://example.org/blog/post")
	got := htmlToText([]byte(samplePage), base)
	want := strings.Join([]string{
		"# Sample Page",
		"By Someone",
		"## Getting started",
		"This is a paragraph with bold and the intro (https://example.org/docs/intro).",
		"Visit https://example.com/, go.dev or jump.",
		"### Details",
		"- First item\n- Second item\n  - Nested one\n  - Nested two",
		"Run `go test ./...` now.\nSecond line.",
		"```go\nfunc main() {\n\tfmt.Println(\"hi\")\n}\n```",
		"> Quoted text.",
		"Name | Value\nalpha | one (https://example.org/a)",
	}, "\n\n")
	if got != want {
		t.Fatalf("got:\n%s\n\nwant:\n%s", got, want)
	}
	for _, gone := range []string{"Home", "Site banner", "color:red", "var x", "console", "decorative", "invisible", "Search", "Enable JS", "vector", "Related", "Copyright", "Hidden item", "¶"} {
		if strings.Contains(got, gone) {
			t.Errorf("output still contains %q", gone)
		}
	}
}

func TestHTMLDetails(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"no title, heading levels", `<h1>One</h1><h2>Two</h2><h3>Three</h3><h5>Five</h5>`, "# One\n\n## Two\n\n### Three\n\n### Five"},
		{"whitespace and nbsp", "<p>  a \n\t b&nbsp;&nbsp;c  </p><p></p><p>   </p><div>d</div>", "a b c\n\nd"},
		{"inline text between blocks", `<div>before<p>para</p>after</div>`, "before\n\npara\n\nafter"},
		{"ordered list and stray li", `<ol><li>a</li><li><p>b</p><p>c</p></li></ol>`, "- a\n- b\n  c"},
		{"empty link and javascript link", `<p><a href="/x"><img src="i.png"></a> <a href="javascript:void(0)">menu</a></p>`, "menu"},
		{"mailto link", `<p><a href="mailto:a@b.c">write</a></p>`, "write (mailto:a@b.c)"},
		{"multi-line code outside pre", "<code>a\nb</code>", "```\na\nb\n```"},
		{"pre with backticks", "<pre>x ``` y</pre>", "````\nx ``` y\n````"},
		{"pre with markup", `<pre class="lang-sh"><span>$ </span><b>ls</b>  -la</pre>`, "```sh\n$ ls  -la\n```"},
		{"hr", `<p>a</p><hr><p>b</p>`, "a\n\n---\n\nb"},
		{"layout table", `<table><tr><td><p>left</p></td><td><div>right</div></td></tr></table>`, "left\n\nright"},
		{"role navigation", `<div role="navigation">menu</div><p>body</p>`, "body"},
		{"header inside article kept", `<header>site</header><article><header><h2>Post</h2></header><p>x</p></article>`, "## Post\n\nx"},
	}
	for _, tc := range cases {
		got := htmlToText([]byte(tc.in), nil)
		if got != tc.want {
			t.Errorf("%s:\ngot:  %q\nwant: %q", tc.name, got, tc.want)
		}
	}
}

func TestBaseHref(t *testing.T) {
	page := `<html><head><base href="https://cdn.example.net/docs/"></head><body><a href="guide.html">Guide</a></body></html>`
	base, _ := url.Parse("https://example.org/x")
	if got := htmlToText([]byte(page), base); got != "Guide (https://cdn.example.net/docs/guide.html)" {
		t.Fatalf("got %q", got)
	}
}

func TestCutText(t *testing.T) {
	text := strings.Repeat("word ", 100) // 500 characters
	got := cutText(text, 103, false)
	if !strings.HasSuffix(got, " more characters]") {
		t.Fatalf("no cut note: %q", got)
	}
	body, note, _ := strings.Cut(got, "\n\n[cut: ")
	if strings.HasSuffix(body, "wor") || runeLen(body) > 103 {
		t.Fatalf("cut mid-word or too long: %q", body)
	}
	if want := "[cut: " + note; want != "[cut: "+itoa(runeLen(text)-runeLen(body))+" more characters]" {
		t.Fatalf("note %q does not count the rest (body %d runes)", want, runeLen(body))
	}
	if cutText("short", 10, false) != "short" {
		t.Fatal("short text was changed")
	}
	if got := cutText(strings.Repeat("é", 50), 10, true); !strings.HasPrefix(got, strings.Repeat("é", 10)+"\n\n[cut: at least 40 more characters]") {
		t.Fatalf("rune cut / lower bound note: %q", got)
	}
}

func TestTidyLines(t *testing.T) {
	in := "# T  \r\nURL: u\n\n\n\n line one \n\t\n\nline two\t\n\n"
	if got := tidyLines(in); got != "# T\nURL: u\n\n line one\n\nline two" {
		t.Fatalf("got %q", got)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	return string(b)
}
