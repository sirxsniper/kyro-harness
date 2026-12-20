package tui

import (
	"encoding/json"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
)

// historyLimit is how many of the latest exchanges a reopened session shows.
const historyLimit = 6

// historyBlock redraws the latest exchanges of a reopened conversation: what
// the user typed, each reply, and how many tools ran in between. textCalls
// says the server may write its reasoning as text (not Anthropic), so its
// think tags are taken out of a reply.
func historyBlock(msgs []provider.Message, textCalls bool) block {
	return pastBlock(msgs, false, textCalls, nil, "")
}

// reopenedHistory is historyBlock for this session: its calls that had
// danger flags, or ran unasked in Bypass, are drawn under their turn with
// the same ⚑ and chips as when they ran, from what the session log kept.
func (m *model) reopenedHistory() block {
	return pastBlock(m.a.Messages(), false, m.textCalls(), m.a.CallMarks(), m.o.Root)
}

// keptBlock is the part of a compacted conversation kept word for word, as
// it shows under the summary: the messages and replies, not the tool output.
func keptBlock(msgs []provider.Message, textCalls bool) block {
	return pastBlock(msgs, true, textCalls, nil, "")
}

// textCalls says the connected server may write its calls and reasoning as
// text; Anthropic never does.
func (m *model) textCalls() bool { return m.a == nil || m.a.Model().Client.TextCalls() }

func pastBlock(msgs []provider.Message, kept, textCalls bool, marks map[string]agent.CallMark, root string) block {
	type reply struct {
		text   string
		native bool // from Anthropic: a think tag in it is the model's own words
	}
	type turn struct {
		user    string
		replies []reply
		tools   int
		marked  []agent.Event // its calls with danger flags or that ran unasked, as their lines draw them
	}
	var turns []turn
	for _, m := range msgs {
		switch m.Role {
		case "user":
			if s, ok := session.TypedText(m.Content); ok {
				turns = append(turns, turn{user: s})
			} else if s := session.FlatText(m.Content); strings.HasPrefix(s, "[Summary of the earlier conversation]") {
				turns = append(turns, turn{user: ""})
			}
		case "assistant":
			if len(turns) == 0 {
				if !kept {
					continue
				}
				turns = append(turns, turn{user: "\x00"}) // the turn the kept part starts in
			}
			t := &turns[len(turns)-1]
			t.tools += len(m.ToolCalls)
			for _, tc := range m.ToolCalls {
				mk, ok := marks[tc.ID]
				if !ok {
					continue
				}
				var args map[string]any
				json.Unmarshal([]byte(tc.Function.Arguments), &args)
				t.marked = append(t.marked, agent.Event{Kind: agent.EvToolEnd, Tool: tc.Function.Name,
					Summary: agent.SummariseIn(root, tc.Function.Name, args), Flags: mk.Flags, Unasked: mk.Unasked})
			}
			if s, _ := m.Content.(string); s != "" {
				s = agent.ShownReply(s)
				// A reply with signed reasoning came from Anthropic, whose
				// reasoning is never written into the text.
				native := !textCalls || provider.HasThinking(m.Blocks)
				rest := s
				if !native {
					if _, rest = provider.SplitThink(s); rest == "" && !strings.Contains(s, "<think>") {
						rest = s
					}
				}
				if rest = strings.TrimSpace(rest); rest != "" {
					t.replies = append(t.replies, reply{rest, native})
				}
			}
		}
	}
	if len(turns) == 0 {
		return nil
	}
	earlier := 0
	if len(turns) > historyLimit {
		earlier = len(turns) - historyLimit
		turns = turns[earlier:]
	}
	return func(w int) string {
		var out []string
		if earlier > 0 {
			out = append(out, sDim.Render("  … "+plural(earlier, "earlier exchange")))
		}
		for _, t := range turns {
			if kept && t.user == "" && len(t.replies) == 0 && t.tools == 0 {
				continue // the summary itself, shown above
			}
			if t.user == "\x00" {
				out = append(out, sDim.Render("  ◇ The turn being worked on, kept word for word"))
			} else if t.user == "" {
				out = append(out, sDim.Render("  ◇ Earlier turns were compacted into a summary"))
			} else {
				out = append(out, renderUser(t.user, w))
			}
			for _, r := range t.replies {
				out = append(out, drawMarkdown(r.text, streamState{width: w, native: r.native}))
			}
			if t.tools > 0 {
				out = append(out, sDim.Render("  "+plural(t.tools, "tool call")))
			}
			for _, e := range t.marked {
				out = append(out, renderToolEnd(e, w, false))
			}
		}
		if len(out) == 0 {
			return hiddenBlock
		}
		if !kept {
			out = append(out, sDim.Render("  "+strings.Repeat("─", max(min(w-4, 40), 0))+" earlier conversation above"))
		}
		return strings.Join(out, "\n")
	}
}
