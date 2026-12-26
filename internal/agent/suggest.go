package agent

import (
	"regexp"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// A reply that ends the turn may end with <next>…</next>: the message the
// user is most likely to send next, in their words. It is never shown with
// the reply nor kept in the conversation; the input box offers it, and Tab
// writes it in.

var reNext = regexp.MustCompile(`(?s)<next>(.*?)</next>`)

// reNoNext is a suggestion that only says there is none: a model told to
// leave the line out when there is no sensible next step writes
// <next>nothing else to do</next> instead, which the input box would offer
// as the user's next message. Its "none" may come with why after a dash,
// colon or bracket (<next>nothing — answer only</next>, "N/A: answered");
// "none of the tests should change" is a real one.
var reNoNext = regexp.MustCompile(`(?i)^\W*((n/?a|none( needed)?|no suggestions?|no (further|more|next|other) (steps?|actions?|messages?|tasks?)( needed)?|nothing( (else|more|further))?( (to do|needed|to add))?)(\s*[—–:;,(.-].*)?|that'?s all|all done|done)\W*$`)

// takeNext takes the suggestion out of a reply: what it suggests (the last
// one, one short line) and the reply without it.
func takeNext(content string) (string, string) {
	all := reNext.FindAllStringSubmatch(content, -1)
	if len(all) == 0 {
		return "", content
	}
	s := strings.Join(strings.Fields(all[len(all)-1][1]), " ")
	if len([]rune(s)) > 120 || reNoNext.MatchString(s) {
		s = ""
	}
	return s, strings.TrimSpace(reNext.ReplaceAllString(content, ""))
}

// ShownReply is a reply's text as it is shown: without the suggestion,
// which a reply with tool calls keeps in the conversation, as it came.
func ShownReply(text string) string {
	_, rest := takeNext(text)
	return rest
}

// takeReplyNext takes the suggestion out of a reply, as takeNext does, and
// returns it. With signed reasoning the text in front of a thinking block
// goes back to the server exactly as it came, or the reasoning after it is
// refused: the suggestion is then taken out only of the reply's last text
// block, when no thinking follows it. One written anywhere else stays in the
// reply (it was kept off the screen as it streamed) and is still offered.
func takeReplyNext(res *provider.Result) string {
	if !provider.HasThinking(res.Blocks) {
		sug, rest := takeNext(res.Content)
		res.Content = rest
		return sug
	}
	sug, _ := takeNext(res.Content)
	last := -1
	for i, b := range res.Blocks {
		switch b.Type {
		case provider.BlockText:
			if strings.TrimSpace(b.Text) != "" {
				last = i
			}
		case provider.BlockThinking, provider.BlockRedacted:
			last = -1
		}
	}
	if last < 0 {
		return sug
	}
	// The reply's text ends with its last block's.
	body := strings.TrimRight(res.Content, " \t\r\n")
	tail := strings.TrimRight(res.Blocks[last].Text, " \t\r\n")
	if !strings.HasSuffix(body, tail) {
		return sug
	}
	if _, kept := takeNext(tail); kept != tail {
		res.Content = strings.TrimSpace(body[:len(body)-len(tail)] + kept)
	}
	return sug
}

// nextGate keeps a suggestion out of the reply as it streams to the screen.
type nextGate struct{ f tagFilter }

func (g *nextGate) feed(s string) string {
	return g.f.feed(s, []string{"<next>"}, []string{"</next>"})
}

// end is the text still held at the end of the reply, when it was not the
// start of a suggestion after all.
func (g *nextGate) end() string {
	if g.f.in {
		return ""
	}
	h := g.f.held
	g.f.held = ""
	return h
}

// wordlessNotice says that a turn ended with a reply of no words for the
// user, and where its words are when the model wrote them in its thinking:
// a model may think its answer through and send only its suggestion of the
// next message as the reply, which would leave the turn ending in silence.
func wordlessNotice(model, reasoning string) string {
	if model == "" {
		model = "The model"
	}
	if strings.TrimSpace(reasoning) != "" {
		return model + " ended its turn with no reply, only its thinking: Ctrl T shows it."
	}
	return model + " ended its turn with no reply."
}
