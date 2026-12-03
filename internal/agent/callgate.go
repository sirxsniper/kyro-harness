package agent

import "strings"

// callGate keeps tool calls a server writes as text (Qwen's XML, read by the
// provider after the reply) out of the reply streamed to the screen. From the
// first tag on nothing more is shown; a chunk ending in what may start a tag
// waits for the next. If no call is read from it after all, the rest is
// shown then. A server that never writes calls as text (off) has every word
// shown as it comes.
type callGate struct {
	held string // the end of the text so far, that may start a tag
	rest string // what came from the first tag on
	cut  bool
	off  bool
}

var callTags = []string{"<tool_call>", "<function="}

func (g *callGate) feed(s string) string {
	if g.off {
		return s
	}
	if g.cut {
		g.rest += s
		return ""
	}
	s = g.held + s
	g.held = ""
	at := -1
	for _, t := range callTags {
		if i := strings.Index(s, t); i >= 0 && (at < 0 || i < at) {
			at = i
		}
	}
	if at >= 0 {
		g.cut, g.rest = true, s[at:]
		return s[:at]
	}
	for k := min(len(s), len("<tool_call>")-1); k > 0; k-- {
		tail := s[len(s)-k:]
		for _, t := range callTags {
			if strings.HasPrefix(t, tail) {
				g.held = tail
				return s[:len(s)-k]
			}
		}
	}
	return s
}

// end is what is still to show when the reply ends: the held text, and what
// followed a tag unless a call was read from it or it was cut off.
func (g *callGate) end(hide bool) string {
	out := g.held
	if g.cut && !hide {
		out += g.rest
	}
	g.held, g.rest, g.cut = "", "", false
	return out
}
