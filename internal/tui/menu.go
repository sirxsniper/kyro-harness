package tui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/commands"
)

// menuAliases are names from other tools for commands here.
var menuAliases = [][2]string{
	{"clear", "new"}, {"quit", "exit"}, {"config", "settings"}, {"permissions", "settings"}, {"sessions", "resume"},
	{"status", "context"}, {"cost", "context"}, {"keys", "hotkeys"}, {"history", "resume"}, {"rc", "remote-control"},
}

// menuItems lists commands matching what is typed after "/".
type menuItem struct{ Name, Desc, Group string }

// sessionCommands are the screen's own commands, each group together:
// the session, the project, then the settings.
var sessionCommands = []menuItem{
	{"context", "What fills the context", "SESSION"}, {"compact", "Summarise older turns now", "SESSION"},
	{"checklist", "The locked checklist of a big task: each item and how it is proven; /checklist off drops it", "SESSION"},
	{"reload", "Load skills, plugins, commands, MCP servers and notes again", "SESSION"},
	{"diff", "What changed, file by file: this turn, an earlier one, the session or uncommitted", "SESSION"},
	{"undo", "Restore the last turn's files", "SESSION"}, {"redo", "Take back the last undo", "SESSION"}, {"rewind", "Go back to before an earlier message", "SESSION"},
	{"fork", "A new session from an earlier message; this one is kept", "SESSION"},
	{"name", "Name this session, for /resume", "SESSION"},
	{"host", "Work on another machine over ssh: /host user@host[:/path], /host off; /host alone offers the machines Kyro worked on", "SESSION"},
	{"copy", "Copy the last reply; /copy 2 the one before, /copy code its code blocks", "SESSION"},
	{"btw", "A side question about the conversation; not kept in it", "SESSION"},
	{"search", "Find words in this conversation", "SESSION"},
	{"remote-control", "Share this session with your Kyro console: watch and drive it from a phone; /remote-control off", "SESSION"},
	{"resume", "Open an earlier session", "SESSION"},
	{"new", "Start a clean session", "SESSION"}, {"export", "Save as Markdown", "SESSION"},
	{"memory", "What Kyro remembers between conversations: notes, machines, search, on or off", "PROJECT"},
	{"instructions", "Your instructions and the project's (KYRO.md): add, edit, show", "PROJECT"}, {"jobs", "Background jobs and agents", "PROJECT"},
	{"repomap", "The project's code: the most used files and what they define", "PROJECT"},
	{"worktree", "A session in a git worktree of its own: new, list, merge or remove", "PROJECT"},
	{"bench", "Test Kyro on a task; /bench rate: your own score", "PROJECT"},
	{"mcp", "MCP servers: on, off, reconnect, sign in, errors", "PROJECT"}, {"skills", "Skills: turn on or off, add from a link (/skills add <link>)", "PROJECT"}, {"hooks", "Hooks", "PROJECT"},
	{"plugins", "Plugins and what each adds", "PROJECT"},
	{"debug", "Save the screen, terminal and conversation for a bug report", "PROJECT"},
	{"help", "Keys and commands", "PROJECT"},
	{"exit", "Quit Kyro (or /quit)", "PROJECT"},
	{"settings", "All settings, changed right here", "SETTINGS"},
	{"model", "Switch model, or set the subagent or vision model", "SETTINGS"}, {"mode", "Ask, Auto or Bypass", "SETTINGS"},
	{"effort", "Reasoning level, from the model's own list", "SETTINGS"}, {"agents", "How many subagents may run at once", "SETTINGS"},
	{"ultracode", "Extra passes, slower and smarter: on or off", "SETTINGS"},
	{"filter", "The model's filter, off for uncensored: on or off", "SETTINGS"},
	{"connect", "Servers, tools, keys", "SETTINGS"},
	{"hotkeys", "Every key, and how to change it", "SETTINGS"},
	{"terminal-setup", "How to make Shift+Enter a new line in this terminal", "SETTINGS"},
}

// screenCommands are the screen's own commands the model allows now:
// /ultracode and /filter only while the model offers them.
func (m *model) screenCommands() []menuItem {
	out := make([]menuItem, 0, len(sessionCommands))
	for _, c := range sessionCommands {
		if control, ok := switchControls[c.Name]; ok && !m.offers(control) {
			continue
		}
		out = append(out, c)
	}
	return out
}

// screenHints say what to type after a screen command, under the menu.
var screenHints = map[string]string{
	"diff":      "/diff [turn|earlier|session|uncommitted] · empty: this turn",
	"repomap":   "/repomap [path, word or symbol] · empty: the whole project",
	"worktree":  "/worktree new [name] · list · merge [name] · remove <name>",
	"bench":     "/bench [prompt] · empty: pick a test · /bench rate <1-10> [note]",
	"mcp":       mcpUsage,
	"checklist": "/checklist · /checklist off drops the list",
}

// menuGroups names the menu's groups, for its headings.
var menuGroups = map[string]string{"WORK": "Work", "YOURS": "Your commands", "SESSION": "Session", "PROJECT": "Project", "SETTINGS": "Settings", "SKILL": "Skills"}

// menuNameWidth is the width of the name column: the longest name listed
// and two spaces, at most 24, so every description starts in one column
// and none runs into its name.
func menuNameWidth(items []menuItem) int {
	w := 0
	for _, it := range items {
		w = max(w, cellWidth("/"+drawableLine(it.Name))+2)
	}
	return min(w, 24)
}

// menuName is "/name" padded (or cut) to w cells, two spaces at least
// before what comes after it. A name is a file's name, of a command or a
// skill, and is made safe to draw.
func menuName(name string, w int) string {
	n := "/" + drawableLine(name)
	if cellWidth(n) > w-2 {
		n = cutTo(n, w-2, "…")
	}
	return n + strings.Repeat(" ", max(w-cellWidth(n), 2))
}

func (m *model) menuItems() []menuItem {
	v := m.ta.Value()
	if !strings.HasPrefix(v, "/") || strings.Contains(v, " ") || strings.Contains(v, "\n") {
		return nil
	}
	q := strings.TrimPrefix(v, "/")
	if q != m.menuFor {
		m.menuFor, m.menuSel = q, 0 // the text changed: start from the top
	}
	var out []menuItem
	// Kyro's own work commands, then the user's, the project's and the
	// plugins'.
	for _, own := range []bool{true, false} {
		for _, c := range commands.Sorted(m.o.Commands) {
			if strings.HasPrefix(c.Name, q) && !hidesScreenCommand(c) && (c.Source == "built-in") == own {
				group := "WORK"
				if !own {
					group = "YOURS"
				}
				out = append(out, menuItem{c.Name, drawableLine(c.Description), group})
			}
		}
	}
	shown := m.screenCommands()
	for _, s := range shown {
		if strings.HasPrefix(s.Name, q) {
			out = append(out, s)
		}
	}
	if len(q) >= 2 && strings.HasPrefix("skill:", q) || strings.HasPrefix(q, "skill:") {
		if m.o.Ext != nil {
			for _, sk := range m.o.Ext.Skills.List() {
				if name := "skill:" + sk.Name; strings.HasPrefix(name, q) {
					out = append(out, menuItem{name, drawableLine(sk.Description), "SKILL"})
				}
			}
		}
	}
	// The commands people reach for most come first among the matches:
	// /e shows /exit on top, /q /quit, /s /settings. Tab and Enter take the
	// one on top.
	first := map[string]int{"exit": 1, "quit": 1, "settings": 2, "help": 3, "model": 4}
	sort.SliceStable(out, func(i, j int) bool {
		if q == "" {
			return false // the whole menu keeps its own order
		}
		pi, pj := first[out[i].Name], first[out[j].Name]
		if pi == 0 {
			pi = 99
		}
		if pj == 0 {
			pj = 99
		}
		return pi < pj
	})
	// The name typed in full comes first, so Enter runs it: /mode is not
	// /model.
	for i, it := range out {
		if it.Name == q && i > 0 {
			out = append([]menuItem{it}, append(out[:i:i], out[i+1:]...)...)
			break
		}
	}
	// After those, commands whose name or description holds what was typed, and
	// the names people know from other tools.
	if len(q) >= 2 {
		have := map[string]bool{}
		for _, it := range out {
			have[it.Name] = true
		}
		lq := strings.ToLower(q)
		for _, alias := range menuAliases {
			if strings.HasPrefix(alias[0], lq) && !have[alias[1]] {
				for _, s := range shown {
					if s.Name == alias[1] {
						out = append(out, s)
						have[s.Name] = true
					}
				}
			}
		}
		for _, s := range shown {
			if !have[s.Name] && (strings.Contains(s.Name, lq) || strings.Contains(strings.ToLower(s.Desc), lq)) {
				out = append(out, s)
				have[s.Name] = true
			}
		}
	}
	return out
}

// viewMenu draws the commands matching what is typed, twelve rows at most,
// under the input box: each "/" in the column of the text typed, the
// descriptions in one column, the selection across the box's inside, and
// with nothing typed after "/", a heading over each group.
func (m *model) viewMenu(items []menuItem) string {
	sel := clampSel(m.menuSel, len(items))
	q := strings.TrimPrefix(m.ta.Value(), "/")
	// The rows: a heading where the group changes (when the whole menu
	// shows), else an item (its index).
	type row struct {
		head string
		item int
	}
	var rows []row
	selRow := 0
	for i, it := range items {
		if q == "" && (i == 0 || items[i-1].Group != it.Group) {
			rows = append(rows, row{head: menuGroups[it.Group], item: -1})
		}
		if i == sel {
			selRow = len(rows)
		}
		rows = append(rows, row{item: i})
	}
	const window = 12
	start := 0
	if selRow >= window {
		start = selRow - window + 1
	}
	end := min(start+window, len(rows))
	countItems := func(rs []row) int {
		n := 0
		for _, r := range rs {
			if r.item >= 0 {
				n++
			}
		}
		return n
	}
	band := max(m.width-4, 20) // the input box's inside, columns 2 to width-3
	pad := "  "                // to column 2
	lead := "   "              // then to the column of the typed text
	nameW := menuNameWidth(items)
	descW := max(band-len(lead)-nameW-1, 8)
	var b strings.Builder
	if n := countItems(rows[:start]); n > 0 {
		b.WriteString(pad + lead + sDim.Render(fmt.Sprintf("↑ %d more", n)) + "\n")
	}
	for _, r := range rows[start:end] {
		if r.item < 0 {
			b.WriteString(pad + lead + sFaint.Render(r.head) + "\n")
			continue
		}
		it := items[r.item]
		desc := truncate(it.Desc, descW)
		if r.item == sel {
			b.WriteString(pad + withBG(lead+sAccent.Bold(true).Render(menuName(it.Name, nameW))+desc, cSelBG, band) + "\n")
		} else {
			b.WriteString(pad + lead + menuName(it.Name, nameW) + sDim.Render(desc) + "\n")
		}
	}
	if n := countItems(rows[end:]); n > 0 {
		b.WriteString(pad + lead + sDim.Render(fmt.Sprintf("↓ %d more", n)) + "\n")
	}
	hint := "enter runs · tab completes · ↑↓"
	if h, ok := screenHints[items[sel].Name]; ok {
		hint = h
	}
	if c, ok := m.o.Commands[items[sel].Name]; ok {
		hint = "enter runs it"
		switch {
		case c.Usage != "":
			hint = "/" + c.Name + " " + c.Usage
		case strings.Contains(c.Body, "$ARGUMENTS") || strings.Contains(c.Body, "$TARGET"):
			hint = "/" + c.Name + " [what for] · empty: the conversation so far"
		}
		if c.Agent != "" {
			hint += " · a " + c.Agent + " with a fresh context"
		}
	}
	b.WriteString(pad + lead + sDim.Render(truncate(drawableLine(hint), band-len(lead)))) // a command's usage and agent come from its file
	return b.String()
}
