package tool

import (
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
)

// Turn is one exchange of a saved conversation, as a reopened session's
// history shows it: what the user wrote, what Kyro answered (its words,
// without its thinking), how many tools it called. For the window's
// sessions view, which shows a conversation not open in a session.
type Turn struct {
	// Index is its place among the conversation's messages from the user,
	// 0 the first: the order /rewind lists them in.
	Index int    `json:"index"`
	User  string `json:"user"`
	// At is when the user sent it (unix ms; 0 when the log does not say).
	At      int64    `json:"at,omitempty"`
	Replies []string `json:"replies"`
	Tools   int      `json:"tools"`
	// Summary: the turns before it were compacted into a summary.
	Summary bool `json:"summary,omitempty"`
}

// The most a turn's texts and the list keep: a preview, not the log.
const (
	turnsMax     = 400
	userMax      = 4000
	replyMax     = 1200
	repliesShown = 6
)

// Turns reads a saved conversation's exchanges, the newest last (at most
// the last turnsMax).
func Turns(p string) ([]Turn, error) {
	msgs, err := session.Load(p)
	if err != nil {
		return nil, err
	}
	sent := session.SentTimes(p)
	out := []Turn{}
	n := 0
	for _, m := range msgs {
		switch m.Role {
		case "user":
			if s, ok := session.TypedText(m.Content); ok {
				t := Turn{Index: n, User: cut(session.StripNotes(s), userMax), Replies: []string{}}
				if at := sent[s]; !at.IsZero() {
					t.At = at.UnixMilli()
				}
				out = append(out, t)
				n++
			} else if s := session.FlatText(m.Content); strings.HasPrefix(s, "[Summary of the earlier conversation]") {
				out = append(out, Turn{Index: -1, Replies: []string{}, Summary: true})
			}
		case "assistant":
			if len(out) == 0 {
				continue
			}
			t := &out[len(out)-1]
			t.Tools += len(m.ToolCalls)
			s, _ := m.Content.(string)
			if s = agent.ShownReply(s); s == "" {
				continue
			}
			if !provider.HasThinking(m.Blocks) {
				if _, rest := provider.SplitThink(s); rest != "" || strings.Contains(s, "<think>") {
					s = rest
				}
			}
			if s = strings.TrimSpace(s); s != "" && len(t.Replies) < repliesShown {
				t.Replies = append(t.Replies, cut(s, replyMax))
			}
		}
	}
	if len(out) > turnsMax {
		out = out[len(out)-turnsMax:]
	}
	return out, nil
}

// cut is s at most max bytes long, ended with … when cut.
func cut(s string, max int) string {
	if len(s) <= max {
		return s
	}
	r := []rune(s[:max])
	return string(r[:len(r)-1]) + "…"
}
