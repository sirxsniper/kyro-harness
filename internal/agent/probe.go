package agent

import (
	"context"
	"errors"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// The toolpick bench asks which tool the model picks: it scores one reply
// of the model, the one a conversation at a given point draws, and runs
// none of its calls. SeedMessages sets the point and FirstReply draws the
// reply, with the request a session would send there: the same system
// prompt, tools, reasoning level and notes.

// SeedMessages starts the conversation at m, as though it had been said in
// this session: unlike LoadMessages, nothing of a reopened conversation
// follows (no date told again, no hooks' words again, no jobs that
// stopped). The toolpick bench's cases begin part way into a conversation.
func (a *Agent) SeedMessages(m []provider.Message) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.msgs = append([]provider.Message(nil), m...)
	a.turns = turnsFrom(a.msgs)
}

// FirstReply sends input as the user's next message, as Run does (with the
// notes and guides a turn adds to it), and returns the model's first reply
// as it came: none of its calls runs and nothing follows it, so it costs one
// model call. With input "" it sends the conversation as it stands, which
// ends on a call's result, as the next step of a turn would, with the
// notes a turn's first step adds (today's date first of them). The reply
// is not added to the conversation.
func (a *Agent) FirstReply(ctx context.Context, input string) (*provider.Result, error) {
	if a.sub != "" {
		return nil, errors.New("FirstReply is for the main conversation")
	}
	if input == "" {
		// As a step of a turn: the notes its first step adds (today's date,
		// changes to the instructions and tools) come first, as they would
		// have in the conversation a case stands for.
		a.prepareExtensions(ctx)
		a.refreshInstructions()
		if note := a.takeSystemNote(); note != "" {
			a.addNote(note)
		}
		return a.call(ctx)
	}
	var got *provider.Result
	a.mu.Lock()
	a.replyProbe = func(res *provider.Result) { got = res }
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.replyProbe = nil
		a.mu.Unlock()
	}()
	err := a.Run(ctx, input)
	if got == nil && err == nil {
		err = errors.New("the turn ended before the model replied")
	}
	return got, err
}

// takeProbe hands res to FirstReply's probe, when one waits: the turn
// then ends there (true).
func (a *Agent) takeProbe(res *provider.Result) bool {
	if a.sub != "" {
		return false
	}
	a.mu.Lock()
	p := a.replyProbe
	a.mu.Unlock()
	if p == nil {
		return false
	}
	p(res)
	return true
}

// WroteCallAsText reports a reply whose call came written as text, not in
// its tool_calls: read from its words or its thinking, or, in a reply with
// no calls, one its words (or, with none, its thinking) end in, which a
// Kyro console never runs.
func WroteCallAsText(res *provider.Result) bool {
	if res == nil {
		return false
	}
	if res.CallsFromText() {
		return true
	}
	return len(res.ToolCalls) == 0 && (endsInCallMarkup(res.Content) || strings.TrimSpace(res.Content) == "" && endsInCallMarkup(res.Reasoning))
}

// AnnouncesWork reports a reply whose last sentence starts work it then
// does not do ("I'll start by exploring the project."), as Kyro's guide
// that catches it reads it.
func AnnouncesWork(reply string) bool { return announcesWork(reply) }
