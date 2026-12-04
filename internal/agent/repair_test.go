package agent

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

func TestRepairArgs(t *testing.T) {
	for _, in := range []string{
		"```json\n{\"file_path\": \"a.go\"}\n```",
		`"{\"file_path\": \"a.go\"}"`,
		"{\"file_path\": \"a.go\",}",
		"{\"content\": \"line one\nline two\", \"file_path\": \"a.go\"}",
	} {
		m, ok := repairArgs(in)
		if !ok || m["file_path"] != "a.go" {
			t.Fatalf("%q: %v %v", in, ok, m)
		}
	}
	if _, ok := repairArgs("{not json at all"); ok {
		t.Fatal("hopeless arguments stay an error")
	}
}

func TestFitArgs(t *testing.T) {
	schema := map[string]any{"properties": map[string]any{
		"file_path": map[string]any{"type": "string"}, "limit": map[string]any{"type": "integer"},
		"replace_all": map[string]any{"type": "boolean"}, "checks": map[string]any{"type": "array"},
	}}
	args := map[string]any{"path": "a.go", "limit": "20", "replace_all": "true", "checks": `["go test ./..."]`}
	if !fitArgs(args, schema, true) {
		t.Fatal("nothing fitted")
	}
	if args["file_path"] != "a.go" || args["limit"] != 20.0 || args["replace_all"] != true || len(args["checks"].([]any)) != 1 {
		t.Fatalf("%#v", args)
	}
	if _, left := args["path"]; left {
		t.Fatal("the familiar name must be renamed, not copied")
	}
}

// A familiar tool and argument name runs the tool here instead of failing.
func TestFamiliarToolNameRuns(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("bash", map[string]string{"cmd": "echo kyro-$((40+2))"}),
		"It printed kyro-42.",
	}, &seen)
	defer srv.Close()
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	if err := a.Run(context.Background(), "run it"); err != nil {
		t.Fatal(err)
	}
	if len(seen) < 2 {
		t.Fatalf("want 2 calls, got %d", len(seen))
	}
	res := fmt.Sprint(seen[1][len(seen[1])-1].Content)
	if !strings.Contains(res, "kyro-42") {
		t.Fatalf("bash with cmd must run as run_shell_command: %q", res)
	}
}

// Other agents' names for the shell's folder and background flag.
func TestShellArgumentsFromOtherAgents(t *testing.T) {
	schema := tools.RunShell{}.Schema()
	args := map[string]any{"command": "make", "cwd": "sub", "run_in_background": true, "timeout": "300"}
	if !fitArgs(args, schema, true) || args["directory"] != "sub" || args["is_background"] != true || args["timeout"] != 300.0 {
		t.Fatalf("%#v", args)
	}
}
