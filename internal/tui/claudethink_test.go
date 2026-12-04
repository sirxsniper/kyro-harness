package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// claudeModel is a window on an Anthropic server that is never reached.
func claudeModel(t *testing.T) *model {
	c := provider.NewKind(provider.KindAnthropic, "http://127.0.0.1:1/v1", "sk-ant-test")
	a := agent.New(agent.Config{Root: t.TempDir(), Main: agent.Model{Provider: "anthropic", Client: c, Info: provider.ModelInfo{ID: "claude", Context: 200000}}}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}, MemDir: t.TempDir()})
	m.Update(teaSize(120, 40))
	return m
}

// A Claude reply that mentions </think> in its prose is shown whole when the
// session is reopened, on Anthropic and, with its signed reasoning, on any
// other server too. A Qwen reply still has its reasoning taken out.
func TestClaudeReplyWithThinkTagInHistory(t *testing.T) {
	reply := "Qwen's template closes the reasoning with </think> and the answer follows on the next line."
	signed := []provider.Message{
		{Role: "user", Content: "how does the template end the reasoning?"},
		{Role: "assistant", Content: reply, Blocks: []provider.Block{
			{Type: provider.BlockThinking, Text: "Explain the closing tag.", Signature: "sig-1"},
			{Type: provider.BlockText, Text: reply},
		}},
	}
	plain := []provider.Message{signed[0], {Role: "assistant", Content: reply}}
	for name, c := range map[string]struct {
		msgs      []provider.Message
		textCalls bool
	}{
		"anthropic":            {plain, false},
		"anthropic, signed":    {signed, false},
		"other server, signed": {signed, true},
	} {
		out := strings.Join(strings.Fields(ansi.Strip(historyBlock(c.msgs, c.textCalls)(160))), " ")
		if !strings.Contains(out, "◆ "+reply) {
			t.Fatalf("%s: the reply must show whole:\n%s", name, out)
		}
		kept := strings.Join(strings.Fields(ansi.Strip(keptBlock(c.msgs, c.textCalls)(160))), " ")
		if !strings.Contains(kept, reply) {
			t.Fatalf("%s: the kept reply must show whole:\n%s", name, kept)
		}
	}
	qwen := []provider.Message{signed[0], {Role: "assistant", Content: "<think>Explain the tag.</think>It ends with the closing tag."}}
	if out := ansi.Strip(historyBlock(qwen, true)(160)); strings.Contains(out, "Explain the tag.") || !strings.Contains(out, "◆ It ends with the closing tag.") {
		t.Fatalf("a Qwen reply's reasoning must stay out:\n%s", out)
	}
}

const claudeTagLines = "Qwen's template writes this line before the reasoning:\n\n<think>\n\nand this one after it:\n\n</think>"

func hasTagLines(rows []string) bool {
	var open, close bool
	for _, r := range rows {
		for _, l := range strings.Split(r, "\n") {
			switch strings.TrimSpace(l) {
			case "<think>":
				open = true
			case "</think>":
				close = true
			}
		}
	}
	return open && close
}

// A line of a Claude reply that is just <think> or </think> is drawn, both
// while the reply streams and when it is shown again from the history. On a
// server that may write its reasoning as text it is still taken out.
func TestClaudeReplyThinkLineDrawn(t *testing.T) {
	m := claudeModel(t)
	m.onEvent(agent.Event{Kind: agent.EvText, Text: claudeTagLines[:40]})
	m.onEvent(agent.Event{Kind: agent.EvText, Text: claudeTagLines[40:] + "\n\nThat is all.\n"})
	m.onEvent(agent.Event{Kind: agent.EvReplyDone})
	if got := printedText(m); !hasTagLines(got) {
		t.Fatalf("the streamed reply lost its tag lines:\n%s", strings.Join(got, "\n"))
	}

	msgs := []provider.Message{{Role: "user", Content: "show me"}, {Role: "assistant", Content: claudeTagLines}}
	if out := ansi.Strip(historyBlock(msgs, false)(120)); !hasTagLines([]string{out}) {
		t.Fatalf("the reply from the history lost its tag lines:\n%s", out)
	}

	q := &model{width: 120}
	q.streamFeed(claudeTagLines + "\n")
	q.streamFlush()
	if got := printedText(q); hasTagLines(got) || !strings.Contains(strings.Join(got, "\n"), "and this one after it:") {
		t.Fatalf("a Qwen reply's tag lines must stay out:\n%s", strings.Join(got, "\n"))
	}
	if out := ansi.Strip(historyBlock(msgs, true)(120)); hasTagLines([]string{out}) {
		t.Fatalf("a Qwen reply from the history must not draw its tag lines:\n%s", out)
	}
}
