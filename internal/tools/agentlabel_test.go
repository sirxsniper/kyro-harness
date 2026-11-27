package tools

import (
	"context"
	"strings"
	"testing"
)

func TestAgentLabelSaysWhatTheAgentDoes(t *testing.T) {
	builder := "You are the build step of a workflow in the notes CLI project. Build exactly the plan in .kyro/plans/notes-tags.md, then run the checks."
	cases := []struct{ role, task, title, phase, want string }{
		{"builder", builder, "", "build", "builder · Build step"},
		{"builder", builder, "Add the tags command", "build", "builder · Add the tags command"},
		{"builder", builder, "", "", "builder"},
		{"builder", builder + "\nBuild exactly the plan in .kyro/plans/notes-tags.md, then run every check.", "", "", "builder · Build exactly the plan in .kyro/plans/notes-tags.md, then…"},
		{"checker", "x", "", "final_checks", "checker · Final checks step"},
		{"explorer", "", "", "", "explorer"},
		{"reviewer", "Review the diff\nin detail", "  Review   the change ", "", "reviewer · Review the change"},
		// The first line that is not a lead-in, without its Markdown marks.
		{"critic", "The user's exact request:\nAdd tags to notes.\nBreak it.", "", "", "critic · Add tags to notes"},
		{"reviewer", "## Review the diff\n- Check it for bugs", "", "", "reviewer · Review the diff"},
		{"reviewer", "**Task:**\n- Check the diff for bugs.", "", "", "reviewer · Check the diff for bugs"},
		{"fixer", "- **Goal**: Fix `notes tag` for a missing note.", "", "", "fixer · Goal: Fix notes tag for a missing note"},
		{"builder", "Run the tests with `go test ./...`", "", "", "builder · Run the tests with go test ./..."},
		{"builder", "\n\n  Review internal/...  ", "", "", "builder · Review internal/..."},
	}
	for _, c := range cases {
		got := AgentLabel(c.role, c.task, c.title, c.phase)
		if got != c.want {
			t.Errorf("%s %q %q: got %q, want %q", c.role, c.task, c.title, got, c.want)
		}
		if strings.Contains(got, "(background)") || strings.Contains(got, "You are") || len([]rune(got)) > len(c.role)+3+60 {
			t.Errorf("%q", got)
		}
	}
	// A started agent carries the label.
	b := NewBackground()
	it := b.StartAgentWith(AgentStart{Role: "builder", Task: builder, Phase: "build"}, func(ctx context.Context, p Progress) (string, error) { return "", nil })
	if it.Label != "builder · Build step" {
		t.Fatalf("label %q", it.Label)
	}
}
