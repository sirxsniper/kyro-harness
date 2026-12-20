package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// Every place a model is listed or named shows it the same way: its name
// as the server shows it (Velo), whether it is loaded, its context size,
// whether it calls tools natively, how many subagents run beside it, and
// the server's short description of what it is good for. Nothing else: no
// reasoning levels, no output size, no server name on every row. Ids stay
// in logs, settings, -p output and error lines.

// Columns of a model row.
const (
	colContext = iota
	colTools
	colSubagents
)

// modelColDrop is the order a model row's columns go in when the row has
// no room for them: tools, then the subagents, then the context.
var modelColDrop = []int{colTools, colSubagents, colContext}

// subagentWords says a number of subagents: "no subagents", "1 subagent",
// "3 subagents".
func subagentWords(n int) string {
	switch n {
	case 0:
		return "no subagents"
	case 1:
		return "1 subagent"
	}
	return fmt.Sprintf("%d subagents", n)
}

// rowSubagents is how many subagents would run beside the main
// conversation once c is picked: as the main model (/model), or, asSub, as
// the model helpers start on (the subagent model's list). For /model: the
// model in use says what /agents says (the console's number now, a shared
// pool that filled counted), and with helpers on a model of their own the
// number is theirs whatever the main one; else the console's number on a
// Kyro console (agent.SubagentsFor), elsewhere the user's limit held to
// the model's chats. known is false when there is no figure.
func (m *model) rowSubagents(c ModelChoice, asSub bool) (int, bool) {
	limit := -1
	if m.a != nil {
		limit = m.a.Subagents()
	}
	if asSub {
		if c.Console {
			return agent.SubagentsFor(true, c.Member, c.Info.Chats, limit)
		}
		if s := m.o.Settings; s != nil && s.SubagentModel.Model != "" && m.a != nil && m.a.HasModel() {
			return m.a.HelpersAtOnce(), true
		}
		return agent.SubagentsFor(false, false, c.Info.Chats, limit)
	}
	if m.a != nil && m.a.HasModel() {
		cur := m.a.Model()
		if c.Provider == cur.Provider && c.Info.ID == cur.Info.ID {
			if n, _, ok := m.a.SubagentsFixed(); ok {
				return n, true
			}
		}
		if ref := m.a.SubagentRef(); ref != "" && ref != c.Provider+"/"+c.Info.ID && ref != c.Info.ID {
			return m.a.HelpersAtOnce(), true
		}
	}
	if c.Console {
		return agent.SubagentsFor(true, c.Member, c.Info.Chats, limit)
	}
	return agent.SubagentsFor(false, false, c.Info.Chats, limit)
}

// modelFigures are c's figure cells: its context size, "tools" when it
// calls tools natively, and its subagents ("" for what is not known), as
// the main model or, asSub, as the subagent model (rowSubagents).
func (m *model) modelFigures(c ModelChoice, asSub bool) []string {
	cols := []string{provider.ContextSize(c.Info.Context), "", ""}
	if c.Info.ToolsNative {
		cols[colTools] = "tools"
	}
	if n, ok := m.rowSubagents(c, asSub); ok {
		cols[colSubagents] = subagentWords(n)
	}
	return cols
}

// servers is how many servers the choices come from.
func servers(choices []ModelChoice) int {
	seen := map[string]bool{}
	for _, c := range choices {
		seen[c.Provider] = true
	}
	return len(seen)
}

// modelItems are the rows of a model picker: one per choice, the servers'
// names as headings only when the list has models of more than one, and
// the faint note on what picking a model loads, for a server that says
// which model it has loaded. cur marks the model in use; asSub: the rows
// offer the subagent model (modelFigures).
func (m *model) modelItems(choices []ModelChoice, cur func(ModelChoice) bool, asSub bool) (items []pickItem, cells []pickCells, groups map[int]string, note string) {
	// Each server's models together, in the order the servers first come.
	var order []string
	by := map[string][]ModelChoice{}
	for _, c := range choices {
		if _, ok := by[c.Provider]; !ok {
			order = append(order, c.Provider)
		}
		by[c.Provider] = append(by[c.Provider], c)
	}
	marks := false
	for _, c := range choices {
		marks = marks || c.Info.LoadReported
	}
	if len(order) > 1 {
		groups = map[int]string{}
	}
	var loaded, curName string
	curLoaded, anyLoaded := false, false
	for _, server := range order {
		if groups != nil {
			groups[len(items)] = server
		}
		for _, c := range by[server] {
			cell := pickCells{Cols: m.modelFigures(c, asSub)}
			if marks {
				cell.Mark = " "
				if c.Info.LoadReported && c.Info.Loaded {
					cell.Mark = sOK.Render("●")
				}
			}
			if c.Info.LoadReported && c.Info.Loaded {
				anyLoaded = true
				if loaded == "" || cur != nil && cur(c) {
					loaded = c.Info.Shown()
				}
			}
			if cur != nil && cur(c) {
				curName = c.Info.Shown()
				curLoaded = c.Info.LoadReported && c.Info.Loaded
			}
			items = append(items, pickItem{Label: c.Info.Shown(), Detail: c.Info.Description, Value: c})
			cells = append(cells, cell)
		}
	}
	switch {
	case !marks:
	case !anyLoaded:
		note = "Nothing is loaded · picking a model loads it"
	case curLoaded:
		note = "● loaded · picking another model unloads " + curName
	default:
		note = "● loaded · picking one not loaded unloads " + loaded
	}
	return items, cells, groups, note
}

// modelPick is a picker of model rows, titled title, with the item in use
// marked "current".
func (m *model) modelPick(title string, choices []ModelChoice, cur func(ModelChoice) bool) *picker {
	items, cells, groups, note := m.modelItems(choices, cur, false)
	p := &picker{title: title, items: items, cells: cells, groups: groups, note: note,
		colRight: []bool{true}, colDrop: modelColDrop, curMark: "  current", stack: true}
	if cur != nil {
		p.markCurrent(func(it pickItem) bool {
			c, ok := it.Value.(ModelChoice)
			return ok && cur(c)
		})
	}
	return p
}

// modelName names c as the screen does: "Velo", "Velo on kyro" when the
// list has models of more than one server.
func modelName(c ModelChoice, choices []ModelChoice) string {
	name := c.Info.Shown()
	if servers(choices) > 1 && c.Provider != "" {
		name += " on " + c.Provider
	}
	return name
}

// modelSaid is the line that says the model now in use: "Velo · 1M
// context · tools · 3 subagents". With no list to go by, the server is
// named when more than one is set up.
func (m *model) modelSaid(c ModelChoice, choices []ModelChoice) string {
	name := modelName(c, choices)
	if choices == nil && m.o.Settings != nil && len(m.o.Settings.Providers) > 1 && c.Provider != "" {
		name += " on " + c.Provider
	}
	parts := append([]string{name}, c.Info.Figures()...)
	if n, ok := m.rowSubagents(c, false); ok {
		parts = append(parts, subagentWords(n))
	}
	return strings.Join(parts, " · ")
}

// choiceOf is the model in use as a choice of /model, for its lines.
func (m *model) choiceOf(mm agent.Model) ModelChoice {
	c := ModelChoice{Provider: mm.Provider, Info: mm.Info}
	if mm.Client != nil {
		c.Console = mm.Client.ConsolePreset()
		c.Member = mm.Client.Role() == provider.RoleMember
	}
	return c
}

// rcFigures is a model row as a page's option describes it: its figures,
// "loaded" for the one loaded, then its description: "1M · tools · 3
// subagents · loaded. Quickest for everyday questions."
func rcFigures(it pickItem, cell pickCells) string {
	var parts []string
	for _, c := range cell.Cols {
		if c != "" {
			parts = append(parts, c)
		}
	}
	if strings.TrimSpace(ansi.Strip(cell.Mark)) != "" {
		parts = append(parts, "loaded")
	}
	out := strings.Join(parts, " · ")
	if it.Detail != "" {
		if out != "" {
			out += ". "
		}
		out += it.Detail
	}
	return out
}
