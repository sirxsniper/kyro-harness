package agent

import (
	"bytes"
	"errors"
	"strings"
)

// A model can fall into a loop, writing the same block over and over. With
// no output cap of Kyro's own (the server's limit can be the whole window),
// nothing else would end such a reply, and the server is busy with it all
// the while. The loop guard watches the reasoning and the reply as they
// stream and stops the request once the end of either is one block repeated
// many times: an exact repetition, never a long reply as such. Anthropic's
// replies are not watched: each ends at the max_tokens Kyro sends, and its
// calls are tool_use blocks, never text.

// errLooping ends a request whose reply was repeating itself.
var errLooping = errors.New("the reply was repeating itself")

const (
	loopKeep  = 64 << 10 // the tail of the text the guard keeps
	loopEvery = 1 << 10  // how often it looks, in new bytes
	loopSpan  = 4000     // the repeated tail must be at least this long
	loopTimes = 12       // and hold the block at least this many times
)

type loopGuard struct {
	buf   []byte
	since int
	// minRun is how long the repetition must have gone on before it counts
	// (0: as soon as it is seen). The model's own words loop at once; a
	// tool call's arguments (a file's content) may repeat a line hundreds
	// of times on purpose, so for them only a run far past any real file
	// counts.
	minRun int
	run    int
}

// loopArgsRun is how long everything a reply streams, tool calls' arguments
// included, must repeat one block before it counts as a loop: 256 KB, far
// past a file of repeated rows (a 500-line fixture is 5 KB).
const loopArgsRun = 256 << 10

// feed adds streamed text and reports whether it has become a loop.
func (g *loopGuard) feed(s string) bool {
	g.buf = append(g.buf, s...)
	if len(g.buf) > loopKeep {
		g.buf = append(g.buf[:0:0], g.buf[len(g.buf)-loopKeep/2:]...)
	}
	g.since += len(s)
	if g.since < loopEvery {
		return false
	}
	grew := g.since
	g.since = 0
	if !repeating(g.buf) {
		g.run = 0
		return false
	}
	g.run += grew
	return g.run >= g.minRun
}

// repeating reports whether b ends in one block written over and over: the
// last 48 bytes occurred earlier at a distance p, and the last
// max(loopSpan, loopTimes*p) bytes repeat with period p.
func repeating(b []byte) bool {
	n := len(b)
	if n < loopSpan {
		return false
	}
	key := b[n-48:]
	prev := bytes.LastIndex(b[:n-1], key)
	if prev < 0 {
		return false
	}
	p := n - 48 - prev
	span := max(loopSpan, loopTimes*p)
	if p <= 0 || span > n {
		return false
	}
	for i := n - span + p; i < n; i++ {
		if b[i] != b[i-p] {
			return false
		}
	}
	return true
}

// trimLoop keeps what came before a loop and one turn of it: the history
// never holds the repetition.
func trimLoop(s string) string {
	b := []byte(s)
	n := len(b)
	if n < loopSpan || !repeating(b) {
		return s
	}
	key := b[n-48:]
	p := n - 48 - bytes.LastIndex(b[:n-1], key)
	start := n - p
	for start-p >= 0 && bytes.Equal(b[start-p:start], b[start:start+p]) {
		start -= p
	}
	return string(b[:min(start+p, n)]) + "\n[… the same, repeated, was cut]"
}

// callFilter passes on streamed text without the tool calls written out in
// it (<tool_call> … </tool_call>, <function=…> … </function>), which carry a
// file's content or a command: those are the work, not words that can loop.
type callFilter struct{ f tagFilter }

var (
	callOpen  = []string{"<tool_call>", "<function="}
	callClose = []string{"</tool_call>", "</function>"}
)

func (c *callFilter) feed(s string) string { return c.f.feed(s, callOpen, callClose) }

// tagFilter passes on streamed text without what stands between an opening
// and a closing tag; a tag split across chunks is held until the next one.
type tagFilter struct {
	held string
	in   bool
}

func (f *tagFilter) feed(s string, open, close []string) string {
	s = f.held + s
	f.held = ""
	var out strings.Builder
	for s != "" {
		tags := open
		if f.in {
			tags = close
		}
		at, size := -1, 0
		for _, t := range tags {
			if i := strings.Index(s, t); i >= 0 && (at < 0 || i < at) {
				at, size = i, len(t)
			}
		}
		if at >= 0 {
			if !f.in {
				out.WriteString(s[:at])
			}
			s, f.in = s[at+size:], !f.in
			continue
		}
		keep := partialTag(s, tags)
		if !f.in {
			out.WriteString(s[:len(s)-keep])
		}
		f.held = s[len(s)-keep:]
		break
	}
	return out.String()
}

// partialTag is how many bytes at the end of s could start one of tags.
func partialTag(s string, tags []string) int {
	for k := min(len(s), 12); k > 0; k-- {
		for _, t := range tags {
			if strings.HasPrefix(t, s[len(s)-k:]) {
				return k
			}
		}
	}
	return 0
}
