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
	question = strings.TrimSpace(question)
	if question == "" {
		return "", errors.New("ask a question after /btw")
	}
	a.mu.Lock()
	m, system := a.cfg.Main, a.cfg.System
	a.mu.Unlock()
	if m.Client == nil {
		return "", ErrNoModel
	}
	msgs := a.Messages()
	ask := question + "\n\n[Kyro] This is a side question: answer it briefly from what you already know of this conversation and project. Do not call tools. The question and your answer are not kept in the conversation."
	req := provider.Request{
		Model:     m.Info.ID,
		Messages:  append(append([]provider.Message{{Role: "system", Content: system}}, msgs...), provider.Message{Role: "user", Content: ask}),
		Tools:     a.toolDefs(),
		MaxTokens: a.maxTokens(),
		Effort:    effortFor(a.Effort(), m.Info),
		Conv:      a.convID(), ConvLabel: "a side question", Priority: true,
	}
	res, err := m.Client.Complete(ctx, req)
	a.logUsage("aside", res)
	if err != nil {
		if ae := quotaError(err); ae != nil {
			return "", errors.New(WeekLine(a.Week()))
		}
		return "", err
	}
	_, answer := takeNext(res.Content)
	answer = strings.TrimSpace(answer)
	if answer == "" && len(res.ToolCalls) > 0 {
		return "", errors.New("the model wanted to look something up; ask it in the conversation instead")
	}
	return answer, nil
}
