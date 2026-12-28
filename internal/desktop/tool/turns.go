package tool

import (
	"path/filepath"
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
	// Media are the files its calls made for the user (Kyro Cloud's
	// pictures and songs), from the log's media events. Those of calls no
	// longer in the messages (compacted, or of turns past the list) are the
	// first turn's.
	Media []TurnMedia `json:"media,omitempty"`
}

// TurnMedia is a file a turn's call made: a picture or a song, by its path
// (the sessions view lists it with Open and Show in folder; no file is
// read).
type TurnMedia struct {
	Kind    string  `json:"kind"` // "picture" | "song"
	Path    string  `json:"path"`
	Name    string  `json:"name"`
	Title   string  `json:"title,omitempty"`
	Seconds float64 `json:"seconds,omitempty"`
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
	made := map[string][]TurnMedia{}
	var order []string
	for _, md := range session.Media(p) {
		kind := "picture"
		if md.Kind == "audio" {
			kind = "song"
		}
		if _, ok := made[md.ID]; !ok {
			order = append(order, md.ID)
		}
		made[md.ID] = append(made[md.ID], TurnMedia{Kind: kind, Path: md.Path, Name: filepath.Base(md.Path), Title: md.Title, Seconds: md.Seconds})
	}
	used := map[string]bool{}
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
			for _, tc := range m.ToolCalls {
				if md, ok := made[tc.ID]; ok && !used[tc.ID] {
					used[tc.ID] = true
					t.Media = append(t.Media, md...)
				}
			}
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
	var earlier []TurnMedia // calls a compaction took, and the turns left out below
	for _, id := range order {
		if !used[id] {
			earlier = append(earlier, made[id]...)
		}
	}
	if len(out) > turnsMax {
		for _, t := range out[:len(out)-turnsMax] {
			earlier = append(earlier, t.Media...)
		}
		out = out[len(out)-turnsMax:]
	}
	if len(earlier) > 0 {
		if len(out) == 0 {
			out = append(out, Turn{Index: -1, Replies: []string{}, Summary: true})
		}
		out[0].Media = append(earlier, out[0].Media...)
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
