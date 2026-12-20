package tui

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
)

// useConsoleModel makes the console's model id the one in use.
func useConsoleModel(t *testing.T, m *model, id string) {
	t.Helper()
	c := m.a.Model().Client
	ms, err := c.Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, mi := range ms {
		if mi.ID == id {
			m.a.SetModel(agent.Model{Provider: "kyro", Client: c, Info: mi})
			return
		}
	}
	t.Fatalf("no %s", id)
}

// On the console /agents says the console's number and where it comes
// from; a number given is refused and nothing is saved; /settings shows
// it with no picker.
func TestAgentsOnConsole(t *testing.T) {
	m := rowsScreen(t, 120, 40)
	saved := 0
	m.o.SaveAgents = func(int) { saved++ }
	m.cmdAgents("")
	said := strings.Join(strings.Fields(strings.Join(printedText(m), " ")), " ")
	if !strings.Contains(said, "Subagents: 3 at once. Velo runs 4 chats on the Kyro console: 1 for this conversation, 3 for subagents. It follows the model (/model).") {
		t.Fatalf("/agents:\n%s", said)
	}
	for _, arg := range []string{"2", "auto", "0"} {
		m.cmdAgents(arg)
	}
	said = strings.Join(strings.Fields(strings.Join(printedText(m), " ")), " ")
	if strings.Count(said, "The Kyro console sets the subagents here (Velo runs 4 chats on the Kyro console: 1 for this conversation, 3 for subagents); /agents applies on other servers.") != 3 {
		t.Fatalf("refusals:\n%s", said)
	}
	if saved != 0 || m.a.Subagents() != -1 || m.a.HelpersAtOnce() != 3 {
		t.Fatalf("saved %d, limit %d, at once %d", saved, m.a.Subagents(), m.a.HelpersAtOnce())
	}
	if row := m.agentsRow(); row != "3 at once · set by the Kyro console" {
		t.Fatalf("settings row %q", row)
	}
	m.configItem("agents")
	if m.pick != nil {
		t.Fatalf("a picker opened: %s", m.pick.title)
	}

	useConsoleModel(t, m, "nova")
	m.cmdAgents("")
	said = strings.Join(strings.Fields(strings.Join(printedText(m), " ")), " ")
	if !strings.Contains(said, "No subagents. Nova runs one chat at a time on the Kyro console, and this conversation uses it: the main agent does all the work itself and keeps its steps in a to-do list.") {
		t.Fatalf("one chat:\n%s", said)
	}
	if row := m.agentsRow(); row != "none · set by the Kyro console" {
		t.Fatalf("settings row %q", row)
	}
	if line := m.subagentsLine(true); line != "none · Nova runs one chat" {
		t.Fatalf("sidebar %q", line)
	}
	if line := m.subagentsLine(false); line != "None. Nova runs one chat at a time on the Kyro console, and this conversation uses it: the main agent does the work itself." {
		t.Fatalf("/context %q", line)
	}
	if view := ansi.Strip(m.contextView()); !strings.Contains(view, "Subagents None.") || !strings.Contains(view, "Model Nova · 1M context · tools") {
		t.Fatalf("/context:\n%s", view)
	}
}

// The status bar shows no subagents chip on the console: the number is
// not a choice there.
func TestNoSubagentChipOnConsole(t *testing.T) {
	m := rowsScreen(t, 120, 40)
	m.a.SetSubagents(0)
	if bar := ansi.Strip(m.statusBar()); strings.Contains(bar, "subagents") {
		t.Fatalf("bar: %q", bar)
	}
	f := frameScene(t, 160, 45, t.TempDir())
	f.a.SetSubagents(0)
	if side := ansi.Strip(strings.Join(f.sideSession(41), "\n")); !strings.Contains(side, "Subagents off") {
		t.Fatalf("elsewhere the sidebar says off:\n%s", side)
	}
	if bar := ansi.Strip(f.statusBar()); strings.Contains(bar, "subagents off") {
		t.Fatalf("elsewhere beside the sidebar: %q", bar)
	}
}

// A page's control shows the console's number with the others turned
// off, and a change from the page is refused.
func TestRemoteAgentsControlFixed(t *testing.T) {
	m := rowsScreen(t, 120, 40)
	var control map[string]any
	for _, c := range m.rcControls() {
		if c := c.(map[string]any); c["name"] == "agents" {
			control = c
		}
	}
	if control["value"] != "3" || control["help"] != "Velo runs 4 chats on the Kyro console: 1 for this conversation, 3 for subagents." {
		t.Fatalf("control: %v", control)
	}
	for _, o := range control["options"].([]any) {
		opt := o.(map[string]any)
		if (opt["value"] == "3") == (opt["disabled"] == true) {
			t.Fatalf("option %v", opt)
		}
		if opt["disabled"] == true && opt["description"] != "set by the Kyro console" {
			t.Fatalf("option %v", opt)
		}
	}
	res := &rcResult{}
	m.rcSet(rcCmdMsg{Name: "agents", Value: json.RawMessage(`"2"`)}, res)
	if !res.refused || res.message != "The Kyro console sets the subagents here (Velo runs 4 chats on the Kyro console: 1 for this conversation, 3 for subagents)." {
		t.Fatalf("result: %+v", res)
	}
	if m.a.Subagents() != -1 {
		t.Fatal("changed")
	}
}
