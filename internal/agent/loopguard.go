package agent

import (
	"bytes"
	"errors"
)

// A model can fall into a loop, writing the same block over and over. With
// no output cap of Kyro's own (the server's limit can be the whole window),
// nothing else would end such a reply, and the server is busy with it all
// the while. The loop guard watches the reasoning and the reply as they
// stream and stops the request once the end of either is one block repeated
// many times: an exact repetition, never a long reply as such.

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
}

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
	g.since = 0
	return repeating(g.buf)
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
