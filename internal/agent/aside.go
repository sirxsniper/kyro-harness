package agent

import (
	"context"
	"errors"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// Aside answers a side question from the conversation as it stands, and
// keeps neither the question nor the answer in it (/btw). It is asked at
// the end of the conversation as last sent, with the same tools and
// reasoning level, so the server reads only the question from its cache.
func (a *Agent) Aside(ctx context.Context, question string) (string, error) {
	question, _ = a.KeepSecrets(strings.TrimSpace(question))
	if question == "" {
		return "", errors.New("ask a question after /btw")
	}
	a.mu.Lock()
	m, system := a.cfg.Main, a.cfg.System
	a.mu.Unlock()
	if m.Client == nil {
		return "", ErrNoModel
	}
	// While tools run, the last reply's calls have no results yet: the side
	// question goes after the last whole exchange, which is also what the
	// server last read.
	msgs := shownTo(m.Info, wholeExchanges(a.Messages()))
	ask := question + "\n\n[Kyro] This is a side question: answer it briefly from what you already know of this conversation and project. Do not call tools. The question and your answer are not kept in the conversation."
	req := provider.Request{
		Model:     m.Info.ID,
		Messages:  append(append([]provider.Message{{Role: "system", Content: system}}, msgs...), provider.Message{Role: "user", Content: ask}),
		Tools:     a.toolDefs(),
		MaxTokens: a.replyCap(a.estimate() + estTokens(len(ask))),
		Effort:    effortFor(a.Effort(), m.Info),
		Toggles:   a.toggles(m),
		Session:   a.affinity(), // read from the conversation's cache, as it is asked at its end
		Conv:      a.convID(), ConvLabel: "a side question", Priority: true,
	}
	a.watchWaits(&req)
	res, err := m.Client.Complete(ctx, req)
	if !a.inTurn.Load() {
		m.Client.TurnDone(req.Conv) // a one-off call: others need not wait out its lease
	}
	a.logUsage("aside", req.Effort, res)
	if err != nil {
		if ae := quotaError(err); ae != nil {
			return "", errors.New(WeekLine(a.Week()))
		}
		return "", err
	}
	if res.FinishReason == "refusal" {
		// Asking again gets the same answer: the screen says why instead.
		return "", errors.New(refusalText(res))
	}
	_, answer := takeNext(res.Content)
	answer = strings.TrimSpace(answer)
	if answer == "" && len(res.ToolCalls) > 0 {
		return "", errors.New("the model wanted to look something up; ask it in the conversation instead")
	}
	return answer, nil
}

// wholeExchanges leaves out a last assistant message whose tool calls do
// not all have their results yet, with the results already in: a request
// must never hold a call without its result.
func wholeExchanges(msgs []provider.Message) []provider.Message {
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		if m.Role == "tool" {
			continue
		}
		if m.Role == "assistant" && len(m.ToolCalls) > len(msgs)-1-i {
			return msgs[:i]
		}
		break
	}
	return msgs
}

// refusalText is a declined answer's reason in one line, as a turn says it.
func refusalText(res *provider.Result) string {
	if r := strings.TrimSpace(res.Refusal); r != "" {
		return r
	}
	return "The model declined to answer."
}
