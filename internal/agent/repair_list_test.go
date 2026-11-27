package agent

import (
	"reflect"
	"testing"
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
		if !fitArgs(args, schema) || !reflect.DeepEqual(args["checks"], c.want) {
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
		if fitArgs(args, schema) || args["checks"] != in {
			t.Fatalf("%q became %#v", in, args["checks"])
		}
	}
	cmd := `["a"]` + "\n</parameter>\n<parameter=command>\n" + `["b"]`
	if args := map[string]any{"command": cmd}; fitArgs(args, schema) || args["command"] != cmd {
		t.Fatalf("a string parameter is left as it is: %#v", args["command"])
	}
}
