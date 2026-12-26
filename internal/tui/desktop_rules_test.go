package tui

import (
	"reflect"
	"testing"
)

// What Settings' Add a rule takes: a command's start, a tool, a file
// pattern, or a rule as the settings file writes it.
func TestDeskRuleText(t *testing.T) {
	for _, c := range []struct {
		in   string
		want []string
	}{
		{"git push", []string{"run_shell_command(git push*)"}},
		{"docker compose up*", []string{"run_shell_command(docker compose up*)"}},
		{"npm", []string{"run_shell_command(npm*)"}},
		{"github__create_issue", []string{"github__create_issue"}},
		{"edit", []string{"edit"}},
		{"run_shell_command(go test*)", []string{"run_shell_command(go test*)"}},
		{".env*", []string{"read_file(.env*)", "write_file(.env*)", "edit(.env*)"}},
		{"Kind(web)", []string{"Kind(web)"}},
		{"edit(", []string{"edit("}},
		{"  ", nil},
	} {
		if got := deskRuleText(c.in); !reflect.DeepEqual(got, c.want) {
			t.Errorf("deskRuleText(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
