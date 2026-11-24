package agent

import (
	"context"
	"fmt"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
)

const (
	reserveTokens = 16384 // compact this many tokens before the window ends
	keepTokens    = 20000 // the latest turns kept word for word
)

func msgChars(m provider.Message) int {
	n := len(m.ReasoningContent)
	switch c := m.Content.(type) {
	case string:
		n += len(c)
	case []provider.Part:
		for _, p := range c {
			n += len(p.Text)
			if p.ImageURL != nil {
				n += 3000 // an image costs roughly this many characters' worth
			}
		}
	}
	for _, tc := range m.ToolCalls {
		n += len(tc.Function.Name) + len(tc.Function.Arguments)
	}
	return n
}

func estTokens(chars int) int { return chars * 10 / 35 } // about 3.5 characters per token

// estimate is the expected prompt size of the next call.
func (a *Agent) estimate() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.lastPrompt > 0 {
		// last measured size plus whatever was added since then is unknown
		// precisely; the tail after the last assistant message is new.
		extra := 0
		for i := len(a.msgs) - 1; i >= 0 && a.msgs[i].Role != "assistant"; i-- {
			extra += msgChars(a.msgs[i])
		}
		return a.lastPrompt + estTokens(extra)
	}
	total := len(a.cfg.System) + 6000 // tools
	for _, m := range a.msgs {
		total += msgChars(m)
	}
	return estTokens(total)
}

func (a *Agent) window() int {
	if c := a.cfg.Main.Info.Context; c > 0 {
		return c
	}
	return 32768
}

func (a *Agent) maybeCompact(ctx context.Context) error {
	w := a.window()
	reserve := reserveTokens
	if w < 65536 {
		reserve = w / 4
	}
	est := a.estimate()
	if est > w*6/10 && !a.pruned {
		a.pruneToolOutput()
	}
	if est < w-reserve-a.maxTokens()/4 {
		return nil
	}
	return a.Compact(ctx, "")
}

// pruneToolOutput trims long, old tool results (the cheapest way to free room).
func (a *Agent) pruneToolOutput() {
	a.mu.Lock()
	defer a.mu.Unlock()
	seen := 0
	for i := len(a.msgs) - 1; i >= 0; i-- {
		m := &a.msgs[i]
		if m.Role != "tool" {
			continue
		}
		seen++
		if seen <= 8 {
			continue
		}
		if s, ok := m.Content.(string); ok && len(s) > 1500 {
			m.Content = s[:600] + "\n[… older output trimmed to save context …]\n" + s[len(s)-300:]
		}
	}
	a.pruned = true
}

// Compact summarises older turns and keeps the latest ones word for word.
func (a *Agent) Compact(ctx context.Context, focus string) error {
	msgs := a.Messages()
	if len(msgs) < 4 {
		return nil
	}
	// Find the cut: keep about keepTokens at the end, starting at a user message
	// that is not a tool result, so tool calls stay paired with their results.
	keep := 0
	cut := -1
	for i := len(msgs) - 1; i > 0; i-- {
		keep += estTokens(msgChars(msgs[i]))
		if keep > keepTokens && msgs[i].Role == "user" {
			cut = i
			break
		}
	}
	if cut <= 0 {
		for i := len(msgs) - 1; i > 0; i-- {
			if msgs[i].Role == "user" {
				cut = i
				break
			}
		}
	}
	if cut <= 0 {
		return nil
	}
	old := msgs[:cut]
	ask := "Summarise the conversation so far so you can continue the work without it. Include: the goal; decisions made and why; files changed (paths) and what changed; commands that work and their results; checks run and whether they passed; open tasks and the exact current step; anything the user asked for that is not done yet. Be specific and brief. Do not call tools."
	if focus != "" {
		ask += " Keep in full: " + focus
	}
	req := provider.Request{
		Model:     a.cfg.Main.Info.ID,
		Messages:  append(append([]provider.Message{{Role: "system", Content: a.cfg.System}}, flatten(old)...), provider.Message{Role: "user", Content: ask}),
		MaxTokens: 4096,
	}
	if a.cfg.Effort != "" {
		req.Effort = effortFor("low", a.cfg.Main.Info) // a summary needs little thinking
	}
	a.ui.Event(Event{Kind: EvNotice, Text: "Compacting the context…", Level: "info"})
	res, err := a.cfg.Main.Client.Complete(ctx, req)
	if err != nil {
		return err
	}
	summary := strings.TrimSpace(res.Content)
	if summary == "" {
		return fmt.Errorf("the summary came back empty")
	}
	before := a.estimate()
	newMsgs := append([]provider.Message{{Role: "user", Content: "[Summary of the earlier conversation]\n" + summary}}, msgs[cut:]...)
	a.mu.Lock()
	a.msgs = newMsgs
	shiftTurns(a.turns, cut)
	a.lastPrompt = 0
	a.pruned = false
	a.mu.Unlock()
	a.cfg.Log.Reset(newMsgs)
	after := a.estimate()
	a.ui.Event(Event{Kind: EvCompacted, Text: fmt.Sprintf("Context compacted at %s of %s: %d turns summarised into %s; the last %s kept word for word.",
		kTok(before), kTok(a.window()), countUser(old), kTok(estTokens(len(summary))), kTok(max(after-estTokens(len(summary)), 0)))})
	return nil
}

// flatten turns tool traffic into plain text so the summary call needs no tools.
func flatten(msgs []provider.Message) []provider.Message {
	var out []provider.Message
	for _, m := range msgs {
		switch m.Role {
		case "tool":
			s, _ := m.Content.(string)
			if len(s) > 2000 {
				s = s[:1400] + "\n[…]\n" + s[len(s)-400:]
			}
			out = append(out, provider.Message{Role: "user", Content: "[result of " + m.Name + "]\n" + s})
		case "assistant":
			var b strings.Builder
			if s, ok := m.Content.(string); ok {
				b.WriteString(s)
			}
			for _, tc := range m.ToolCalls {
				args := tc.Function.Arguments
				if len(args) > 600 {
					args = args[:600] + "…"
				}
				fmt.Fprintf(&b, "\n[called %s %s]", tc.Function.Name, args)
			}
			out = append(out, provider.Message{Role: "assistant", Content: b.String()})
		default:
			if parts, ok := m.Content.([]provider.Part); ok {
				var b strings.Builder
				for _, p := range parts {
					if p.Type == "text" {
						b.WriteString(p.Text + "\n")
					} else {
						b.WriteString("[image]\n")
					}
				}
				out = append(out, provider.Message{Role: m.Role, Content: b.String()})
				continue
			}
			out = append(out, provider.Message{Role: m.Role, Content: m.Content})
		}
	}
	// merge consecutive same-role messages; some templates require alternation
	var merged []provider.Message
	for _, m := range out {
		if n := len(merged); n > 0 && merged[n-1].Role == m.Role {
			merged[n-1].Content = fmt.Sprint(merged[n-1].Content) + "\n\n" + fmt.Sprint(m.Content)
			continue
		}
		merged = append(merged, m)
	}
	return merged
}

func countUser(msgs []provider.Message) int {
	n := 0
	for _, m := range msgs {
		if m.Role == "user" {
			if _, ok := session.TypedText(m.Content); ok {
				n++
			}
		}
	}
	return n
}

func kTok(n int) string {
	if n >= 1000 {
		return fmt.Sprintf("%.1fk", float64(n)/1000)
	}
	return fmt.Sprint(n)
}

// ContextReport breaks down what fills the context.
type ContextReport struct {
	Window, Used, CompactAt                         int
	System, Summary, Conversation, ToolOutput, Free int
	CachePct                                        int
	Largest                                         []string
}

// Context reports what fills the context window.
func (a *Agent) Context() ContextReport {
	msgs := a.Messages()
	r := ContextReport{Window: a.window()}
	reserve := reserveTokens
	if r.Window < 65536 {
		reserve = r.Window / 4
	}
	r.CompactAt = r.Window - reserve
	r.System = estTokens(len(a.cfg.System) + 6000)
	type item struct {
		name string
		n    int
	}
	var items []item
	for _, m := range msgs {
		n := estTokens(msgChars(m))
		switch {
		case m.Role == "tool":
			r.ToolOutput += n
			items = append(items, item{m.Name + " output", n})
		case m.Role == "user":
			if s, ok := m.Content.(string); ok && strings.HasPrefix(s, "[Summary of the earlier conversation]") {
				r.Summary += n
				continue
			}
			r.Conversation += n
		default:
			r.Conversation += n
		}
	}
	r.Used = r.System + r.Summary + r.Conversation + r.ToolOutput
	st := a.stats()
	if st.CtxUsed > 0 {
		r.Used = st.CtxUsed
		r.CachePct = st.CachePct
	}
	r.Free = max(r.Window-r.Used, 0)
	for i := 0; i < len(items); i++ {
		for j := i + 1; j < len(items); j++ {
			if items[j].n > items[i].n {
				items[i], items[j] = items[j], items[i]
			}
		}
	}
	for i := 0; i < len(items) && i < 3; i++ {
		r.Largest = append(r.Largest, fmt.Sprintf("%s · %s", items[i].name, kTok(items[i].n)))
	}
	return r
}
