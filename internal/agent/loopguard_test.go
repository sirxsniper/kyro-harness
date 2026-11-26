package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
)

func TestRepeatingSeesLoopsOnly(t *testing.T) {
	loops := map[string]string{
		"a line over and over":  "Let me think about this.\n" + strings.Repeat("I should check the store again.\n", 300),
		"one character":         "ok " + strings.Repeat("=", 6000),
		"a phrase with no line": "So " + strings.Repeat("and then the note is restored and ", 400),
		"a long block":          strings.Repeat("def f(x):\n    return x + 1\n\n# check it again carefully before moving on to the next part of the work\n", 80),
	}
	for name, text := range loops {
		if !repeating([]byte(text)) {
			t.Errorf("%s: not seen", name)
		}
	}
	var steps, rows, prose strings.Builder
	for i := 1; i <= 600; i++ {
		fmt.Fprintf(&steps, "Step %d: checking part %d, the total so far is %d.\n", i, i, i*(i+1)/2)
		fmt.Fprintf(&rows, "| note %03d | pinned | 2026-11-%02d |\n", i, i%28+1)
	}
	for i := 0; i < 200; i++ {
		fmt.Fprintf(&prose, "Paragraph %d talks about a different part of the change, file %c.go, and why it matters. ", i, 'a'+i%26)
	}
	for name, text := range map[string]string{"numbered steps": steps.String(), "table rows": rows.String(), "prose": prose.String(), "short repeat": strings.Repeat("ab\n", 100)} {
		if repeating([]byte(text)) {
			t.Errorf("%s: a long reply is not a loop", name)
		}
	}
	var g loopGuard
	seen := false
	for i := 0; i < 400 && !seen; i++ {
		seen = g.feed("I should check the store again.\n")
	}
	if !seen {
		t.Fatal("the guard sees it as it streams")
	}
	if got := trimLoop("Start.\n" + strings.Repeat("again and again\n", 500)); got != "Start.\nagain and again\n\n[… the same, repeated, was cut]" {
		t.Fatalf("the history keeps one turn of it: %q", got)
	}
}

func TestLoopingReplyIsStoppedAndTheTurnGoesOn(t *testing.T) {
	var bodies []map[string]any
	var loop []string
	loop = append(loop, `{"choices":[{"delta":{"reasoning_content":"Let me look at the store.\n"}}]}`)
	for i := 0; i < 600; i++ {
		loop = append(loop, `{"choices":[{"delta":{"reasoning_content":"I need to check the undo file once more.\n"}}]}`)
	}
	srv := scripted(t, [][]string{loop}, &bodies)
	defer srv.Close()
	ui := &recUI{}
	a, _ := newTestAgent(t, srv.URL, permission.Full, ui, true)
	if err := a.Run(context.Background(), "add undo"); err != nil {
		t.Fatal(err)
	}
	if len(bodies) != 2 {
		t.Fatalf("stopped, then asked again: %d requests", len(bodies))
	}
	b, _ := json.Marshal(bodies[1]["messages"])
	next := string(b)
	if !strings.Contains(next, "writing the same thing over and over") || strings.Count(next, "check the undo file once more") > 2 {
		t.Fatalf("the model is told, and the repetition is not sent back: %d copies", strings.Count(next, "check the undo file once more"))
	}
	said := false
	for _, e := range ui.events {
		if e.Kind == EvNotice && strings.Contains(e.Text, "kept repeating itself") {
			said = true
		}
	}
	if !said {
		t.Fatal("the user is told")
	}
}
