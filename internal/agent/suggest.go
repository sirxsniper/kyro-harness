package agent

import (
	"regexp"
	"strings"
)

// A reply that ends the turn may end with <next>…</next>: the message the
// user is most likely to send next, in their words. It is never shown with
// the reply nor kept in the conversation; the input box offers it, and Tab
// writes it in.

var reNext = regexp.MustCompile(`(?s)<next>(.*?)</next>`)

// takeNext takes the suggestion out of a reply: what it suggests (the last
// one, one short line) and the reply without it.
func takeNext(content string) (string, string) {
	all := reNext.FindAllStringSubmatch(content, -1)
	if len(all) == 0 {
		return "", content
	}
	s := strings.Join(strings.Fields(all[len(all)-1][1]), " ")
	if len([]rune(s)) > 120 {
		s = ""
	}
	return s, strings.TrimSpace(reNext.ReplaceAllString(content, ""))
}

// nextGate keeps a suggestion out of the reply as it streams to the screen.
type nextGate struct{ f tagFilter }

func (g *nextGate) feed(s string) string {
	return g.f.feed(s, []string{"<next>"}, []string{"</next>"})
}

// end is the text still held at the end of the reply, when it was not the
// start of a suggestion after all.
func (g *nextGate) end() string {
	if g.f.in {
		return ""
	}
	h := g.f.held
	g.f.held = ""
	return h
}
