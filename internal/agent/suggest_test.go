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
