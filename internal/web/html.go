package web

import (
	"bytes"
	"net/url"
	"strings"
	"unicode"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// htmlToText renders an HTML page as readable Markdown-ish text: the title
// as "# Title", headings as #/##/###, paragraphs separated by blank lines,
// list items as "- ", links as "text (url)" when the text differs from the
// URL, and pre/code blocks fenced with ```. Scripts, styles, navigation,
// page headers and footers, asides and forms are dropped.
func htmlToText(body []byte, base *url.URL) string {
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return collapseSpace(string(body))
	}
	title := ""
	if t := findFirst(doc, atom.Title); t != nil {
		title = collapseSpace(rawText(t))
	}
	if b := findFirst(doc, atom.Base); b != nil {
		if href := strings.TrimSpace(attr(b, "href")); href != "" {
			if bu, err := url.Parse(href); err == nil {
				if base != nil {
					bu = base.ResolveReference(bu)
				}
				base = bu
			}
		}
	}
	root := findFirst(doc, atom.Body)
	if root == nil {
		root = doc
	}
	cv := &converter{base: base, title: title}
	cv.walk(root)
	cv.flush()
	blocks := cv.blocks
	if title != "" {
		blocks = append([]string{"# " + title}, blocks...)
	}
	return strings.Join(blocks, "\n\n")
}

// converter collects finished blocks; inline text gathers in line until a
// block boundary flushes it.
type converter struct {
	base      *url.URL
	title     string
	titleUsed bool // an h1 repeating the title has been dropped
	inArticle int  // inside <article>/<main>, where <header> is content
	blocks    []string
	line      strings.Builder
}

func (c *converter) child() *converter {
	return &converter{base: c.base, title: c.title, titleUsed: true, inArticle: c.inArticle}
}

func (c *converter) walk(n *html.Node) {
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		c.node(ch)
	}
}

func (c *converter) node(n *html.Node) {
	switch n.Type {
	case html.TextNode:
		c.text(n.Data)
		return
	case html.DocumentNode:
		c.walk(n)
		return
	case html.ElementNode:
	default:
		return
	}
	if c.skip(n) {
		return
	}
	switch n.DataAtom {
	case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		c.heading(n)
	case atom.Article, atom.Main:
		c.inArticle++
		c.block(n)
		c.inArticle--
	case atom.P, atom.Div, atom.Section, atom.Header, atom.Address, atom.Figure, atom.Figcaption,
		atom.Details, atom.Summary, atom.Dl, atom.Dt, atom.Dd, atom.Center, atom.Fieldset,
		atom.Hgroup, atom.Tr, atom.Td, atom.Th, atom.Caption, atom.Tbody, atom.Thead, atom.Tfoot:
		c.block(n)
	case atom.Br:
		c.line.WriteByte('\n')
	case atom.Hr:
		c.flush()
		c.blocks = append(c.blocks, "---")
	case atom.Ul, atom.Ol:
		c.flush()
		c.list(n)
	case atom.Li:
		c.flush()
		if s := c.item(n); s != "" {
			c.blocks = append(c.blocks, s)
		}
	case atom.Pre:
		c.flush()
		c.fence(rawText(n), langOf(n))
	case atom.Code:
		c.code(n)
	case atom.A:
		c.link(n)
	case atom.Blockquote:
		c.flush()
		c.quote(n)
	case atom.Table:
		c.flush()
		c.table(n)
	default:
		c.walk(n)
	}
}

func (c *converter) block(n *html.Node) {
	c.flush()
	c.walk(n)
	c.flush()
}

var skipAtoms = map[atom.Atom]bool{
	atom.Script: true, atom.Style: true, atom.Noscript: true, atom.Svg: true, atom.Nav: true,
	atom.Footer: true, atom.Aside: true, atom.Form: true, atom.Template: true, atom.Head: true,
	atom.Iframe: true, atom.Object: true, atom.Embed: true, atom.Canvas: true, atom.Select: true,
	atom.Button: true, atom.Input: true, atom.Textarea: true, atom.Title: true, atom.Dialog: true,
	atom.Link: true, atom.Meta: true,
}

// skip reports elements that carry no reading content: scripts and styles,
// navigation, page header (outside an article), footer, asides, forms, and
// anything hidden.
func (c *converter) skip(n *html.Node) bool {
	if skipAtoms[n.DataAtom] {
		return true
	}
	if n.DataAtom == atom.Header && c.inArticle == 0 {
		return true
	}
	if n.DataAtom == 0 && n.Namespace == "svg" {
		return true
	}
	return hidden(n)
}

func hidden(n *html.Node) bool {
	for _, a := range n.Attr {
		switch strings.ToLower(a.Key) {
		case "hidden":
			return true
		case "aria-hidden":
			if strings.EqualFold(strings.TrimSpace(a.Val), "true") {
				return true
			}
		case "role":
			switch strings.ToLower(strings.TrimSpace(a.Val)) {
			case "navigation", "banner", "contentinfo", "search", "dialog", "alertdialog":
				return true
			}
		case "style":
			s := strings.ToLower(strings.ReplaceAll(a.Val, " ", ""))
			if strings.Contains(s, "display:none") || strings.Contains(s, "visibility:hidden") {
				return true
			}
		}
	}
	return false
}

// text adds inline text with white space collapsed to single spaces.
func (c *converter) text(s string) {
	var b strings.Builder
	space := false
	for _, r := range s {
		if unicode.IsSpace(r) {
			space = true
			continue
		}
		if space {
			b.WriteByte(' ')
		}
		space = false
		b.WriteRune(r)
	}
	if space {
		b.WriteByte(' ')
	}
	t := b.String()
	if t == "" {
		return
	}
	if t[0] == ' ' && c.atLineStart() {
		t = t[1:]
	}
	c.line.WriteString(t)
}

func (c *converter) atLineStart() bool {
	s := c.line.String()
	return s == "" || strings.HasSuffix(s, " ") || strings.HasSuffix(s, "\n")
}

// flush ends the current paragraph.
func (c *converter) flush() {
	s := c.line.String()
	c.line.Reset()
	var keep []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			keep = append(keep, l)
		}
	}
	if len(keep) > 0 {
		c.blocks = append(c.blocks, strings.Join(keep, "\n"))
	}
}

func (c *converter) heading(n *html.Node) {
	t := plainText(n)
	if t == "" {
		return
	}
	c.flush()
	level := int(n.Data[1] - '0')
	if level == 1 && !c.titleUsed && strings.EqualFold(t, c.title) {
		c.titleUsed = true
		return
	}
	if level > 3 {
		level = 3
	}
	c.blocks = append(c.blocks, strings.Repeat("#", level)+" "+t)
}

func (c *converter) link(n *html.Node) {
	t := plainText(n)
	if t == "" {
		return
	}
	href := strings.TrimSpace(attr(n, "href"))
	lower := strings.ToLower(href)
	if strings.HasPrefix(href, "#") && !hasAlnum(t) {
		return // a permalink marker such as ¶ or #
	}
	if href == "" || strings.HasPrefix(href, "#") || strings.HasPrefix(lower, "javascript:") || strings.HasPrefix(lower, "data:") {
		c.text(t)
		return
	}
	abs := resolve(c.base, href)
	if sameURL(t, abs) || sameURL(t, href) {
		c.text(t)
		return
	}
	c.text(t + " (" + abs + ")")
}

func (c *converter) code(n *html.Node) {
	raw := rawText(n)
	if strings.Contains(strings.TrimSpace(raw), "\n") {
		c.flush()
		c.fence(raw, langOf(n))
		return
	}
	if t := collapseSpace(raw); t != "" {
		c.text("`" + t + "`")
	}
}

// fence adds a fenced code block, keeping the text's own white space.
func (c *converter) fence(raw, lang string) {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) == 0 {
		return
	}
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \t")
	}
	code := strings.Join(lines, "\n")
	f := "```"
	for strings.Contains(code, f) {
		f += "`"
	}
	c.blocks = append(c.blocks, f+lang+"\n"+code+"\n"+f)
}

func (c *converter) list(n *html.Node) {
	var items []string
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		if ch.Type != html.ElementNode || c.skip(ch) {
			continue
		}
		switch ch.DataAtom {
		case atom.Li:
			if s := c.item(ch); s != "" {
				items = append(items, s)
			}
		case atom.Ul, atom.Ol: // a list directly inside a list nests under the item before it
			sub := c.child()
			sub.list(ch)
			for _, b := range sub.blocks {
				items = append(items, indent(b, "  "))
			}
		default:
			sub := c.child()
			sub.node(ch)
			sub.flush()
			items = append(items, sub.blocks...)
		}
	}
	if len(items) > 0 {
		c.blocks = append(c.blocks, strings.Join(items, "\n"))
	}
}

// item renders one list item as "- first line" with later lines indented.
func (c *converter) item(li *html.Node) string {
	sub := c.child()
	sub.walk(li)
	sub.flush()
	content := strings.Join(sub.blocks, "\n")
	if content == "" {
		return ""
	}
	return "- " + strings.TrimPrefix(indent(content, "  "), "  ")
}

func (c *converter) quote(n *html.Node) {
	sub := c.child()
	sub.walk(n)
	sub.flush()
	if len(sub.blocks) == 0 {
		return
	}
	lines := strings.Split(strings.Join(sub.blocks, "\n\n"), "\n")
	for i, l := range lines {
		if l == "" {
			lines[i] = ">"
		} else {
			lines[i] = "> " + l
		}
	}
	c.blocks = append(c.blocks, strings.Join(lines, "\n"))
}

// table renders a data table as one line per row, cells joined with " | ".
// A layout table (nested tables or block content in cells) is read as
// ordinary blocks instead.
func (c *converter) table(n *html.Node) {
	if layoutTable(n) {
		c.block(n)
		return
	}
	var rows []string
	var visit func(*html.Node)
	visit = func(p *html.Node) {
		for ch := p.FirstChild; ch != nil; ch = ch.NextSibling {
			if ch.Type != html.ElementNode || c.skip(ch) {
				continue
			}
			switch ch.DataAtom {
			case atom.Thead, atom.Tbody, atom.Tfoot:
				visit(ch)
			case atom.Caption:
				if t := plainText(ch); t != "" {
					rows = append(rows, t)
				}
			case atom.Tr:
				var cells []string
				filled := false
				for cell := ch.FirstChild; cell != nil; cell = cell.NextSibling {
					if cell.Type != html.ElementNode || (cell.DataAtom != atom.Td && cell.DataAtom != atom.Th) || c.skip(cell) {
						continue
					}
					sub := c.child()
					sub.walk(cell)
					sub.flush()
					t := collapseSpace(strings.Join(sub.blocks, " "))
					if t != "" {
						filled = true
					}
					cells = append(cells, t)
				}
				if filled {
					rows = append(rows, strings.Join(cells, " | "))
				}
			}
		}
	}
	visit(n)
	if len(rows) > 0 {
		c.blocks = append(c.blocks, strings.Join(rows, "\n"))
	}
}

func layoutTable(t *html.Node) bool {
	found := false
	var visit func(*html.Node, bool)
	visit = func(n *html.Node, inCell bool) {
		for ch := n.FirstChild; ch != nil && !found; ch = ch.NextSibling {
			if ch.Type != html.ElementNode {
				continue
			}
			switch ch.DataAtom {
			case atom.Table:
				found = true
				return
			case atom.Td, atom.Th:
				visit(ch, true)
				continue
			case atom.P, atom.Div, atom.Ul, atom.Ol, atom.Pre, atom.Blockquote,
				atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6, atom.Section, atom.Article:
				if inCell {
					found = true
					return
				}
			}
			visit(ch, inCell)
		}
	}
	visit(t, false)
	return found
}

// plainText is the visible text inside n on one line (links without their
// URLs, permalink markers dropped).
func plainText(n *html.Node) string {
	var b strings.Builder
	var visit func(*html.Node)
	visit = func(p *html.Node) {
		for ch := p.FirstChild; ch != nil; ch = ch.NextSibling {
			switch ch.Type {
			case html.TextNode:
				b.WriteString(ch.Data)
			case html.ElementNode:
				if skipAtoms[ch.DataAtom] || hidden(ch) {
					continue
				}
				if ch.DataAtom == atom.Br {
					b.WriteByte(' ')
					continue
				}
				if ch.DataAtom == atom.A && strings.HasPrefix(strings.TrimSpace(attr(ch, "href")), "#") && !hasAlnum(rawText(ch)) {
					continue
				}
				visit(ch)
			}
		}
	}
	visit(n)
	return collapseSpace(b.String())
}

// rawText is all text inside n with its white space kept; <br> becomes a
// newline.
func rawText(n *html.Node) string {
	var b strings.Builder
	var visit func(*html.Node)
	visit = func(p *html.Node) {
		for ch := p.FirstChild; ch != nil; ch = ch.NextSibling {
			switch ch.Type {
			case html.TextNode:
				b.WriteString(ch.Data)
			case html.ElementNode:
				switch ch.DataAtom {
				case atom.Br:
					b.WriteByte('\n')
				case atom.Script, atom.Style:
				default:
					visit(ch)
				}
			}
		}
	}
	visit(n)
	return b.String()
}

// langOf reads a "language-x" or "lang-x" class from a pre/code element or
// its first code child.
func langOf(n *html.Node) string {
	nodes := []*html.Node{n}
	if c := findFirst(n, atom.Code); c != nil && c != n {
		nodes = append(nodes, c)
	}
	for _, x := range nodes {
		for _, cls := range strings.Fields(attr(x, "class")) {
			for _, p := range []string{"language-", "lang-"} {
				if l, ok := strings.CutPrefix(cls, p); ok && l != "" {
					return strings.Map(func(r rune) rune {
						if unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("+#-_.", r) {
							return r
						}
						return -1
					}, l)
				}
			}
		}
	}
	return ""
}

func findFirst(n *html.Node, a atom.Atom) *html.Node {
	if n.Type == html.ElementNode && n.DataAtom == a {
		return n
	}
	for ch := n.FirstChild; ch != nil; ch = ch.NextSibling {
		if f := findFirst(ch, a); f != nil {
			return f
		}
	}
	return nil
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}

func hasAlnum(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

func indent(s, prefix string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if l != "" {
			lines[i] = prefix + l
		}
	}
	return strings.Join(lines, "\n")
}

func resolve(base *url.URL, href string) string {
	u, err := url.Parse(href)
	if err != nil {
		return href
	}
	if base != nil {
		u = base.ResolveReference(u)
	}
	return u.String()
}

// sameURL reports whether link text is just the URL written out.
func sameURL(text, u string) bool {
	norm := func(s string) string {
		s = strings.ToLower(strings.TrimSpace(s))
		for _, p := range []string{"https://", "http://", "www."} {
			s = strings.TrimPrefix(s, p)
		}
		return strings.TrimRight(s, "/")
	}
	return norm(text) == norm(u)
}
