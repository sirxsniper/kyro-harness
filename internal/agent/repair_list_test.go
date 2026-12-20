package agent

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// A list parameter written out several times arrives as one string with
// the parameter's closing and opening lines inside: every part's commands
// are kept, in order.
func TestFitArgsJoinsARepeatedListParameter(t *testing.T) {
	schema := map[string]any{"properties": map[string]any{
		"checks": map[string]any{"type": "array"}, "command": map[string]any{"type": "string"},
	}}
	sep := "\n</parameter>\n<parameter=checks>\n"
	cases := []struct {
		in   string
		want []any
	}{
		{`["python3 -m unittest -q"]` + sep + `["sh .kyro/checks/tags.sh"]` + sep + `["sh .kyro/checks/list.sh", "git diff --check"]` + sep + `["python3 -m notes.cli list"]`,
			[]any{"python3 -m unittest -q", "sh .kyro/checks/tags.sh", "sh .kyro/checks/list.sh", "git diff --check", "python3 -m notes.cli list"}},
		{"[]" + sep + `["go test ./...", "go vet ./..."]`, []any{"go test ./...", "go vet ./..."}},
	}
	for _, c := range cases {
		args := map[string]any{"checks": c.in}
		if !fitArgs(args, schema, true) || !reflect.DeepEqual(args["checks"], c.want) {
			t.Fatalf("%q became %#v", c.in, args["checks"])
		}
	}
	// Anything else stays as it came, for the tool to refuse: a plain
	// string, a part that is not a list, the marker of another parameter,
	// and a string parameter.
	for _, in := range []string{
		"go test ./...",
		`["go test ./..."]` + sep + "go vet ./...",
		`["go test ./..."]` + "\n</parameter>\n<parameter=reason>\n" + `["x"]`,
	} {
		args := map[string]any{"checks": in}
		if fitArgs(args, schema, true) || args["checks"] != in {
			t.Fatalf("%q became %#v", in, args["checks"])
		}
	}
	cmd := `["a"]` + "\n</parameter>\n<parameter=command>\n" + `["b"]`
	if args := map[string]any{"command": cmd}; fitArgs(args, schema, true) || args["command"] != cmd {
		t.Fatalf("a string parameter is left as it is: %#v", args["command"])
	}
}

// Anthropic's calls never come as text: a string that holds the marker is
// what the model meant, and stays as it came.
func TestRepeatedListIsNotReadForAnthropic(t *testing.T) {
	schema := map[string]any{"properties": map[string]any{"checks": map[string]any{"type": "array"}}}
	in := `["go test ./..."]` + "\n</parameter>\n<parameter=checks>\n" + `["go vet ./..."]`
	if args := map[string]any{"checks": in}; fitArgs(args, schema, false) || args["checks"] != in {
		t.Fatalf("joined for a server whose calls are never text: %#v", args["checks"])
	}
	// A list sent as JSON text is still read.
	if args := map[string]any{"checks": `["go test ./..."]`}; !fitArgs(args, schema, false) || !reflect.DeepEqual(args["checks"], []any{"go test ./..."}) {
		t.Fatalf("a JSON list: %#v", args["checks"])
	}
}

// A server's parser can deliver a list parameter written several times
// over as one string inside tool_calls: the call runs with the lists
// joined, and the reply goes back to the server exactly as it came, its
// arguments unchanged.
func TestRepeatedListInToolCallsIsJoined(t *testing.T) {
	sep := "\n</parameter>\n<parameter=todos>\n"
	todos := `[{"content": "read the parser", "status": "in_progress"}]` + sep + `[{"content": "fix the bug", "status": "pending"}, {"content": "run the tests", "status": "pending"}]`
	args, _ := json.Marshal(map[string]string{"todos": todos})
	calls := []provider.ToolCall{fc("call_t", "todo_write", string(args))}
	srv := &oaServer{replies: [][]string{append(callChunks(calls), toolsDone)}}
	a, _ := roundAgent(t, srv.serve(t).URL, permission.Full, &recUI{}, true, permission.Rules{})
	if err := a.Run(context.Background(), "plan it"); err != nil {
		t.Fatal(err)
	}
	list, _ := a.State().Snapshot()
	var got []string
	for _, td := range list {
		got = append(got, td.Content)
	}
	if want := []string{"read the parser", "fix the bug", "run the tests"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("the list the call ran with: %q, want %q", got, want)
	}
	sent := srv.sent()
	checkRound(t, messagesOf(t, sent[1]), "", calls, []string{""})
}
