package provider

import "strconv"

// A Kyro console keeps a stream whose request says X-Kyro-Resume: 1: its
// head names it (X-Kyro-Stream-Id), each event has an id: line, and when the
// connection drops after the head the console reads the answer to its end
// and keeps the events, for GET /kyro/streams/<id> with Last-Event-ID to
// replay the rest and go on live. The price is that such a request cannot be
// cancelled once its head has come: closing the connection no longer stops
// the engine, which keeps writing an answer no one may read. So Kyro asks
// for it only where an abandoned answer blocks no one: a helper agent's call
// on a model whose card says it runs more than one chat at once. The main
// conversation never asks (Esc must stop its answer at once), and nothing
// asks on a model that runs one chat, where a stopped helper's answer would
// keep the engine busy for the user's next turn. A stream the console no
// longer has (404, or 409 resume_gap) is sent again from the start, its
// partial answer dropped.

// resumeHeader asks for a stream the server keeps; streamIDHeader names it
// in the answer's head, and requestIDHeader names the request there.
const (
	resumeHeader    = "X-Kyro-Resume"
	streamIDHeader  = "X-Kyro-Stream-Id"
	requestIDHeader = "X-Kyro-Request-Id"
)

// resumable reports whether r asks for a stream the server keeps: a helper
// agent's call to a model whose card, as last listed, says it runs more
// than one chat at once.
func (c *Client) resumable(r Request) bool {
	if !r.Helper || c.Kind == KindAnthropic {
		return false
	}
	m, ok := c.Listed(r.Model)
	return ok && m.Chats > 1
}

// seenEvent reports whether the event id came at or before last, the id of
// the last event applied: a replay of an event the reply has already. Ids
// that are not whole numbers are never taken as seen.
func seenEvent(id, last string) bool {
	n, err := strconv.ParseUint(id, 10, 64)
	if err != nil {
		return false
	}
	l, err := strconv.ParseUint(last, 10, 64)
	return err == nil && n <= l
}
