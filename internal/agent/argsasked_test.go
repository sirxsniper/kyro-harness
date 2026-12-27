package agent

import (
	"context"
	"fmt"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// A call's arguments are said at most every 150 ms while they stream, so a
// call written in one burst is said once, before its file's name has come.
// When it waits for the user's yes, its row names the file all the same
// (a remote-control page showed "Writing Write" beside the card): the call
// is said once more, with its whole arguments' summary, before Kyro asks.
func TestACallWaitingForItsCardNamesItsFile(t *testing.T) {
	head := `{"content":"Hello from the model.\n",`
	tail := `"file_path":"hello.txt"}`
	part := func(id, name, args string) string {
		b := fmt.Sprintf("%q", args)
		idf := ""
		if id != "" {
			idf = fmt.Sprintf(`"id":%q,"type":"function",`, id)
		}
		return fmt.Sprintf(`{"choices":[{"delta":{"tool_calls":[{"index":0,%s"function":{"name":%q,"arguments":%s}}]}}]}`, idf, name, b)
	}
	var bodies []map[string]any
	srv := scripted(t, [][]string{{part("c1", "write_file", head), part("", "", tail)}}, &bodies)
	defer srv.Close()
	ui := &recUI{answers: []PermissionAnswer{{Allow: false, Reason: "not now"}}}
	a, _ := newTestAgent(t, srv.URL, permission.Ask, ui, false)
	if err := a.Run(context.Background(), "write it"); err != nil {
		t.Fatal(err)
	}
	if len(ui.asked) != 1 {
		t.Fatalf("want one permission question, got %d", len(ui.asked))
	}
	var args []Event
	asked := -1
	ui.mu.Lock()
	for i, e := range ui.events {
		if e.Tool != "write_file" {
			continue
		}
		switch e.Kind {
		case EvToolArgs:
			args = append(args, e)
		case EvToolEnd:
			if asked < 0 {
				asked = i
			}
		}
	}
	ui.mu.Unlock()
	if len(args) < 2 {
		t.Fatalf("want the streamed update and the one before the card, got %+v", args)
	}
	if args[0].Summary != "" {
		t.Fatalf("the first update came after the file's name (the test no longer covers the held-back one): %+v", args[0])
	}
	last := args[len(args)-1]
	if last.Summary != "hello.txt" || last.CallID != "c1" || last.Size != len(head)+len(tail) {
		t.Fatalf("before the card the call says %+v, want hello.txt, c1 and its whole size", last)
	}
}
