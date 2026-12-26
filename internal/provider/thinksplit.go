package provider

import "strings"

// Some servers stream a model's reasoning inside the reply's content, as a
// leading <think>…</think> block (a local server without a reasoning
// parser). thinkSplit moves that block to the reasoning as it streams, so
// every screen shows it as thinking and never as the answer: a tag cut
// between two chunks is held back until it is whole, and nothing else of
// the content is held. A reply whose content does not begin with the tag,
// or whose reasoning comes in its own field, is passed through untouched.
type thinkSplit struct {
	state int
	hold  string // content held back: what may still be the start of a tag
	began bool   // some reasoning was passed on (the space before it dropped)
	used  bool   // the reply's reasoning came this way
}

const (
	thinkUndecided = iota // the content so far is space, or the start of <think>
	thinkInside           // in the block: content is reasoning until </think>
	thinkAfter            // after </think>: the space before the answer is dropped
	thinkOff              // content is content
)

const (
	thinkOpen  = "<think>"
	thinkClose = "</think>"
)

// feed takes a piece of the content; it gives what of it is reasoning and
// what is content, as far as is known now.
func (t *thinkSplit) feed(s string) (reasoning, content string) {
	for s != "" {
		switch t.state {
		case thinkOff:
			return reasoning, content + s
		case thinkUndecided:
			t.hold += s
			s = ""
			lead := strings.TrimLeft(t.hold, " \t\r\n")
			switch {
			case strings.HasPrefix(lead, thinkOpen):
				t.state, t.used = thinkInside, true
				s, t.hold = lead[len(thinkOpen):], ""
			case lead == "" || strings.HasPrefix(thinkOpen, lead):
				return reasoning, content // may still be the tag
			default:
				t.state = thinkOff
				content += t.hold
				t.hold = ""
			}
		case thinkInside:
			buf := t.hold + s
			s, t.hold = "", ""
			if i := strings.Index(buf, thinkClose); i >= 0 {
				reasoning += t.thought(buf[:i])
				t.state = thinkAfter
				s = buf[i+len(thinkClose):]
				continue
			}
			keep := tagStart(buf, thinkClose)
			reasoning += t.thought(buf[:len(buf)-keep])
			t.hold = buf[len(buf)-keep:]
		case thinkAfter:
			if s = strings.TrimLeft(s, " \t\r\n"); s != "" {
				t.state = thinkOff
			}
		}
	}
	return reasoning, content
}

// thought is a piece of the block's reasoning, without the space it begins
// with.
func (t *thinkSplit) thought(s string) string {
	if !t.began {
		s = strings.TrimLeft(s, " \t\r\n")
		t.began = s != ""
	}
	return s
}

// off ends the splitting: the reasoning came in its own field, or the
// reply moved on (a tool call). What was held back is given.
func (t *thinkSplit) off() (reasoning, content string) {
	switch t.state {
	case thinkUndecided:
		content = t.hold
	case thinkInside:
		reasoning = t.thought(t.hold)
	}
	t.state, t.hold = thinkOff, ""
	return reasoning, content
}

// tagStart is how many bytes at the end of s may be the start of tag.
func tagStart(s, tag string) int {
	for k := min(len(tag)-1, len(s)); k > 0; k-- {
		if strings.HasSuffix(s, tag[:k]) {
			return k
		}
	}
	return 0
}

// openAIRefusal says in one line that the model declined, with what it
// said (an OpenAI-compatible server's refusal field, or the text of a
// reply that finished with "refusal"), as refusalLine does for Anthropic.
func openAIRefusal(said string) string {
	said = strings.Join(strings.Fields(said), " ")
	if r := []rune(said); len(r) > 300 {
		said = string(r[:299]) + "…"
	}
	if said == "" {
		return "The model declined to answer."
	}
	return "The model declined to answer: " + said
}
