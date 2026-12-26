package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
)

func TestTakeNext(t *testing.T) {
	sug, rest := takeNext("All done, the tests pass.\n<next>commit the changes</next>")
	if sug != "commit the changes" || rest != "All done, the tests pass." {
		t.Fatalf("%q / %q", sug, rest)
	}
	if sug, rest := takeNext("No suggestion here."); sug != "" || rest != "No suggestion here." {
		t.Fatal("nothing to take")
	}
	// A line that only says there is no next step is no suggestion: it goes from the reply and offers nothing.
	for _, none := range []string{"nothing else to do", "Nothing.", "none", "N/A", "no further steps", "No next step needed", "nothing more to add", "All done!", "that's all", "nothing — answer only", "None - this was a one-off question", "N/A: the question is answered", "nothing (answer only)", "no next step – the picture is described"} {
		if sug, rest := takeNext("The picture shows a red circle.\n\n<next>" + none + "</next>"); sug != "" || rest != "The picture shows a red circle." {
			t.Fatalf("%q offered as a suggestion: %q / %q", none, sug, rest)
		}
	}
	for _, real := range []string{"make the counter persist across reloads", "do nothing else in this file", "none of the tests should change: run them", "done with this, commit it", "nothing broke? run the tests again", "no-op: remove the unused flag"} {
		if sug, _ := takeNext("Done.\n<next>" + real + "</next>"); sug != real {
			t.Fatalf("%q lost: %q", real, sug)
		}
	}
	var g nextGate
	shown := g.feed("Done.\n<ne") + g.feed("xt>commit the") + g.feed(" changes</next>") + g.end()
	if shown != "Done.\n" {
		t.Fatalf("the suggestion never reaches the screen: %q", shown)
	}
}

// The reply's suggestion goes to the input box at the end of the turn; the
// screen and the conversation never hold it.
func TestSuggestionReachesTheEndOfTheTurnOnly(t *testing.T) {
	var bodies []map[string]any
	srv := scripted(t, [][]string{
		{`{"choices":[{"delta":{"content":"The tests pass.\n<next>commit"}}]}`, `{"choices":[{"delta":{"content":" the changes</next>"},"finish_reason":"stop"}]}`},
	}, &bodies)
	defer srv.Close()
	ui := &recUI{}
	a, _ := newTestAgent(t, srv.URL, permission.Full, ui, true)
	a.cfg.Checks = nil
	a.Run(context.Background(), "check it")
	var shown strings.Builder
	suggest := ""
	for _, e := range ui.events {
		if e.Kind == EvText {
			shown.WriteString(e.Text)
		}
		if e.Kind == EvTurnEnd {
			suggest = e.Suggest
		}
	}
	if strings.Contains(shown.String(), "next>") || !strings.Contains(shown.String(), "The tests pass.") {
		t.Fatalf("shown: %q", shown.String())
	}
	if suggest != "commit the changes" {
		t.Fatalf("suggest: %q", suggest)
	}
	b, _ := json.Marshal(a.Messages())
	if strings.Contains(string(b), "next>") {
		t.Fatal("the conversation does not keep it")
	}
}

// A reply whose words are all in its thinking, its reply only the
// suggestion: the turn ends saying so and where the words are, never in
// silence; a reply with words says nothing more.
func TestAReplyWithNoWordsIsSaid(t *testing.T) {
	var bodies []map[string]any
	srv := scripted(t, [][]string{
		{`{"choices":[{"delta":{"reasoning_content":"The user wants a hello. Hello from Kyro Desktop."}}]}`, `{"choices":[{"delta":{"content":"\n\n<next>what can you do?</next>"},"finish_reason":"stop"}]}`},
		{`{"choices":[{"delta":{"content":"Hello from Kyro Desktop."},"finish_reason":"stop"}]}`},
	}, &bodies)
	defer srv.Close()
	ui := &recUI{}
	a, _ := newTestAgent(t, srv.URL, permission.Full, ui, true)
	a.cfg.Checks = nil
	notices := func() []string {
		var out []string
		for _, e := range ui.events {
			if e.Kind == EvNotice {
				out = append(out, e.Text)
			}
		}
		return out
	}
	a.Run(context.Background(), "say hello")
	if n := notices(); len(n) != 1 || n[0] != "qwen3.8-flash-next ended its turn with no reply, only its thinking: Ctrl T shows it." {
		t.Fatalf("notices: %q", n)
	}
	suggest := ""
	for _, e := range ui.events {
		if e.Kind == EvTurnEnd {
			suggest = e.Suggest
		}
	}
	if suggest != "what can you do?" {
		t.Fatalf("the suggestion is still offered: %q", suggest)
	}
	ui.events = nil
	a.Run(context.Background(), "say hello again")
	if n := notices(); len(n) != 0 {
		t.Fatalf("a reply with words: %q", n)
	}
	if got := wordlessNotice("Velo", ""); got != "Velo ended its turn with no reply." {
		t.Fatal(got)
	}
}
