package agent

import (
	"regexp"
	"strings"
)

// callGate keeps tool calls written as text (the XML tool-call format, read
// by the provider after a reply that has no tool_calls) out of the reply
// streamed to the screen. From the first tag on nothing more is shown; a
// chunk ending in what may start a tag waits for the next. If no call is
// read from it after all, the rest is shown then. A server that never
// writes calls as text (off) has every word shown as it comes.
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

// callMarks start a tool call written as text, in the formats engines read
// calls in: the XML tool-call format, [TOOL_CALLS], atem and DSML tags.
// callEnds close one, or a part of one.
var (
	callMarks = []string{"<tool_call>", "<function=", "[TOOL_CALLS]", "<atem:invoke", "<｜DSML｜", "<|DSML|"}
	callEnds  = []string{"</tool_call>", "</function>", "</parameter>", "</atem:", "</｜DSML｜", "</|DSML|"}
)

// endsInCallMarkup reports text that ends in a tool call written as text:
// the last call mark in it, outside code, is followed by the call alone,
// closed or cut off (in a parameter, or after one), with nothing written
// after it.
func endsInCallMarkup(s string) bool {
	s = strings.TrimSpace(s)
	at := -1
	for _, m := range callMarks {
		at = max(at, strings.LastIndex(s, m))
	}
	if at < 0 || !callShape.MatchString(s[at:]) || strings.Count(s[:at], "```")%2 == 1 {
		return false // none, or in a code block
	}
	if line := s[strings.LastIndexByte(s[:at], '\n')+1 : at]; strings.Count(line, "`")%2 == 1 {
		return false // in inline code
	}
	tail := s[at:]
	end := -1
	for _, m := range callEnds {
		end = max(end, strings.LastIndex(tail, m))
	}
	if end < 0 {
		return true // the reply stopped inside the call
	}
	closed := strings.IndexByte(tail[end:], '>')
	if closed < 0 {
		return true // cut off in its closing tag
	}
	rest := strings.TrimSpace(tail[end+closed+1:])
	return rest == "" || strings.HasPrefix(rest, "<parameter=") || strings.HasPrefix(rest, "<atem:")
}

// callShape is what follows a call mark that starts a call, whole or cut
// off: a mark named in passing in prose is not one.
var callShape = regexp.MustCompile(`^(?:<tool_call>\s*(?:<function=|\{|$)|<function=(?:[\w.:-]+(?:>|$)|$)|\[TOOL_CALLS\](?:\[|\{|[\w.:-]+(?:\[ARGS\]|\[CALL_ID\]|$)|$)|<atem:invoke(?:\s+name=|$)|<[｜|]DSML[｜|](?:function_calls(?:>|$)|(?:invoke|parameter)\s+name=|$))`)
