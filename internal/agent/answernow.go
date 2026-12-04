package agent

import (
	"context"
	"errors"
	"sync"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// Answering now: while the main conversation's reply thinks on a server
// whose answer's head named the request (X-Kyro-Request-Id, as Kyro's
// console does), the user may ask it to end the thinking and answer at once.
// The console knows the request only once it has reached the engine, so a
// request it does not know yet before the first event of the reply is asked
// once more after that event. A server whose heads name no request is never
// asked.

// answerNow is the main conversation's reply in flight, as answering now
// needs it.
type answerNow struct {
	mu      sync.Mutex
	client  *provider.Client
	id      string        // the request's id from the head ("" for none)
	first   chan struct{} // closed when the first event comes (or the call ends)
	got     bool          // the first event has come
	writing bool          // the reply writes its answer or a call: no thinking to end
	asked   bool          // answering now was asked of this request
	done    bool          // the call has ended
}

// begin starts tracking a call of the main conversation to client.
func (n *answerNow) begin(client *provider.Client) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.client, n.id = client, ""
	n.first, n.got, n.writing, n.asked, n.done = make(chan struct{}), false, false, false, false
}

// gotID takes the id a head gave the request. A new id is a new request (a
// drop sent it again): it is tracked afresh.
func (n *answerNow) gotID(id string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.done || id == n.id {
		return
	}
	if n.id != "" {
		n.closeFirst()
		n.first, n.got, n.writing, n.asked = make(chan struct{}), false, false, false
	}
	n.id = id
}

// event takes a piece of the reply (never a console's note).
func (n *answerNow) event(d provider.Delta) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.first == nil || n.done {
		return
	}
	if !n.got {
		n.got = true
		n.closeFirst()
	}
	if d.Content != "" || d.ToolName != "" || d.Args != "" {
		n.writing = true
	}
}

// end stops tracking the call; a wait for its first event ends too.
func (n *answerNow) end() {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.done, n.id = true, ""
	n.closeFirst()
}

func (n *answerNow) closeFirst() {
	if n.first == nil {
		return
	}
	select {
	case <-n.first:
	default:
		close(n.first)
	}
}

// Answer-now states (AnswerNowState).
const (
	AnswerNowReady = "ready" // the reply thinks on a server that can answer now
	AnswerNowAsked = "asked" // asked, and the reply still thinks
)

// AnswerNowState says whether the main conversation's reply can be asked
// to answer now: AnswerNowReady, AnswerNowAsked once asked, "" when it
// cannot (no reply in flight, a server that names no request, the reply
// writing already, or a level that turns thinking off).
func (a *Agent) AnswerNowState() string {
	n := &a.answer
	n.mu.Lock()
	ready, asked := n.id != "" && !n.done && !n.writing, n.asked
	n.mu.Unlock()
	switch {
	case !ready || !a.ThinkingOn():
		return ""
	case asked:
		return AnswerNowAsked
	}
	return AnswerNowReady
}

// ErrNoAnswerNow is AnswerNow when the reply cannot answer now.
var ErrNoAnswerNow = errors.New("there is no thinking to cut short now")

// AnswerNow asks the server to end the main conversation's reply's thinking
// and answer at once. Asked before the reply's first event, a refusal
// because the console does not know the request yet is tried once more
// after that event. It returns nil when the server took it, or when the
// reply ended or began its answer meanwhile; else the refusal, as one plain
// line. After a refusal the reply can be asked again while it thinks,
// unless the console said it was no longer thinking.
func (a *Agent) AnswerNow(ctx context.Context) error {
	if a.AnswerNowState() != AnswerNowReady {
		return ErrNoAnswerNow
	}
	n := &a.answer
	n.mu.Lock()
	n.asked = true
	client, id, first, early := n.client, n.id, n.first, !n.got // asked before the first event
	n.mu.Unlock()
	err := client.AnswerNow(ctx, id)
	var ae *provider.AnswerNowError
	if !early || !errors.As(err, &ae) || !ae.NotStarted() {
		return n.refused(id, err)
	}
	select {
	case <-first:
	case <-ctx.Done():
		n.notAsked(id) // the console never took it
		return nil
	}
	n.mu.Lock()
	again := n.id == id && !n.done && !n.writing
	n.mu.Unlock()
	if !again {
		return nil // the reply ended or is answering already
	}
	return n.refused(id, client.AnswerNow(ctx, id))
}

// refused takes the outcome of asking request id to answer now. A refusal
// leaves the request as not asked, so the thinking line names the key again
// and the key asks again, unless the console said the request no longer
// thinks.
func (n *answerNow) refused(id string, err error) error {
	var ae *provider.AnswerNowError
	if err != nil && !(errors.As(err, &ae) && ae.NotThinking()) {
		n.notAsked(id)
	}
	return err
}

// notAsked marks request id as not asked, while it is still the reply in
// flight.
func (n *answerNow) notAsked(id string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.id == id && !n.done {
		n.asked = false
	}
}
