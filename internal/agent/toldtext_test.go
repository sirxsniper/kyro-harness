package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// What the inbox keeps of a told message: blank lines before it and spaces
// after it go, the indent of its first written line stays.
func TestToldText(t *testing.T) {
	for in, want := range map[string]string{
		"\tgo build\n":              "\tgo build",
		"\n\n\tfoo:\n\t\tbar\n":     "\tfoo:\n\t\tbar",
		"  \n  x  \n\n":             "  x",
		"\r\n\tline\r\n":            "\tline",
		"plain words":               "plain words",
		"\t\n \n":                   "",
		"":                          "",
		"  two\n\n\n  lines\t  \n ": "  two\n\n\n  lines",
	} {
		if got := ToldText(in); got != want {
			t.Errorf("ToldText(%q) = %q, want %q", in, got, want)
		}
	}
}

// A message told while Kyro works that starts with a tab reaches the model
// with its tab, in the note at its next step.
func TestToldPasteReachesTheModelWithItsTab(t *testing.T) {
	s := newCrewServer(
		call("run_shell_command", map[string]string{"command": "true"}),
		"Noted.",
	)
	a, _ := newTestAgent(t, s.serve(t), permission.Full, &recUI{}, true)
	a.Tell("\n\tgo build ./...\n")
	if err := a.Run(context.Background(), "build it"); err != nil {
		t.Fatal(err)
	}
	got := lastMsgText(s.request(1))
	if !strings.Contains(got, "The user wrote while you were working:\n«\tgo build ./...»") {
		t.Fatalf("the next step does not carry it with its tab: %q", got)
	}
}
