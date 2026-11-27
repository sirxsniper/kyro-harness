package tui

import (
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
)

// historyLimit is how many of the latest exchanges a reopened session shows.
const historyLimit = 6

// historyBlock redraws the latest exchanges of a reopened conversation: what
// the user typed, each reply, and how many tools ran in between.
func historyBlock(msgs []provider.Message) block {
	type turn struct {
		user    string
		replies []string
		tools   int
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
				continue
			}
			t := &turns[len(turns)-1]
			t.tools += len(m.ToolCalls)
			if s, _ := m.Content.(string); s != "" {
				_, rest := provider.SplitThink(s)
				if rest == "" && !strings.Contains(s, "<think>") {
					rest = s
				}
				if rest = strings.TrimSpace(rest); rest != "" {
					t.replies = append(t.replies, rest)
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
			if t.user == "" {
				out = append(out, sDim.Render("  ◇ Earlier turns were compacted into a summary"))
			} else {
				out = append(out, renderUser(t.user, w))
			}
			for _, r := range t.replies {
				out = append(out, renderReply(r, w))
			}
			if t.tools > 0 {
				out = append(out, sDim.Render("  "+plural(t.tools, "tool call")))
			}
		}
		out = append(out, sDim.Render("  "+strings.Repeat("─", max(min(w-4, 40), 0))+" earlier conversation above"))
		return strings.Join(out, "\n")
	}
}
