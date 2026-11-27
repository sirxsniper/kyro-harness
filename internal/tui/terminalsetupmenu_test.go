package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// /terminal-setup only says how: the menu and /help do not offer it as if
// running it changed the terminal.
func TestTerminalSetupIsDescribedAsHow(t *testing.T) {
	m := fullModel(t, 120, 40)
	var desc string
	for _, c := range sessionCommands {
		if c.Name == "terminal-setup" {
			desc = c.Desc
		}
	}
	if !strings.HasPrefix(desc, "How to ") {
		t.Fatalf("the menu says %q", desc)
	}
	m.ta.SetValue("/terminal")
	if menu := ansi.Strip(m.viewMenu(m.menuItems())); !strings.Contains(menu, desc) {
		t.Errorf("the menu:\n%s", menu)
	}
	for _, row := range strings.Split(ansi.Strip(m.helpBlock()(160)), "\n") {
		if strings.Contains(row, "/terminal-setup") && !strings.Contains(row, desc) {
			t.Errorf("/help: %q", row)
		}
	}
}
