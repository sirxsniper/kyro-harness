package tui

import (
	"encoding/json"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// desktop.rule: Settings › Permissions and safety › Add a rule in the
// desktop's window. args is what the user wrote (a command's start, a
// tool, a file pattern, or a rule as the settings file writes it), name the
// scope (yours, project: shared in .kyro/settings.json, local: this project
// only on this computer), value {effect: allow, ask or deny}. The rule is
// checked as kyro -p --allow and --deny check theirs, saved where its
// scope says, and the running checker takes it at once. The terminal's
// /settings rules list only removes rules: the window adds them here.

// deskRuleText turns the words written in Add a rule into the checker's
// rules: a rule as written (tool, tool(arg), Kind(...), @host …) or a
// tool's name as it is; a file pattern (.env*, src/*.go) for reading,
// writing and editing it; else a command's start (git push is
// run_shell_command(git push*)).
func deskRuleText(words string) []string {
	w := strings.TrimSpace(words)
	if w == "" {
		return nil
	}
	if strings.HasPrefix(w, "Kind(") || strings.HasPrefix(w, "@") {
		return []string{w}
	}
	if i := strings.IndexByte(w, '('); i > 0 && strings.HasSuffix(w, ")") && !strings.ContainsAny(w[:i], " \t") {
		return []string{w}
	}
	if !strings.ContainsAny(w, " \t") {
		// a tool's name, or a rule half written ("edit("): the checker reads it, and says what is wrong
		if _, ok := agent.ToolNamed(w); ok || strings.Contains(w, "__") || strings.ContainsAny(w, "()") {
			return []string{w}
		}
		if strings.HasPrefix(w, ".") || strings.ContainsAny(w, `/\*`) {
			return []string{"read_file(" + w + ")", "write_file(" + w + ")", "edit(" + w + ")"}
		}
	}
	if !strings.HasSuffix(w, "*") {
		w += "*"
	}
	return []string{"run_shell_command(" + w + ")"}
}

// deskRule is desktop.rule.
func (m *model) deskRule(c rcCmdMsg, res *rcResult) tea.Cmd {
	var v struct {
		Effect string `json:"effect"`
	}
	json.Unmarshal(c.Value, &v)
	effect := strings.ToLower(strings.TrimSpace(v.Effect))
	if effect == "" {
		effect = "ask"
	}
	if effect != "allow" && effect != "ask" && effect != "deny" {
		return res.refuse("A rule allows, asks or denies.")
	}
	scope := strings.TrimSpace(c.Name)
	if scope == "" {
		scope = "yours"
	}
	if scope != "yours" && scope != "project" && scope != "local" {
		return res.refuse("A rule is yours, this project's (shared) or this project's on this computer.")
	}
	host := ""
	if h := m.a.Host(); h != nil {
		host = h.Target
	}
	var rules []string
	for _, r := range deskRuleText(c.Args) {
		checked, err := permission.CheckRule(r, effect == "allow", host, agent.ToolNames(), agent.ToolNamed)
		if err != nil {
			return res.refuse("That rule cannot be saved: " + err.Error() + ".")
		}
		rules = append(rules, checked)
	}
	if len(rules) == 0 {
		return res.refuse("Write a command's start (git push), a tool (github__create_issue) or a file pattern (.env*).")
	}
	for _, r := range rules {
		var err error
		switch scope {
		case "yours":
			s := m.o.Settings
			if s == nil {
				return res.refuse("This session has no settings to save the rule in.")
			}
			list := &s.Permissions.Ask
			switch effect {
			case "allow":
				list = &s.Permissions.Allow
			case "deny":
				list = &s.Permissions.Deny
			}
			has := false
			for _, x := range *list {
				has = has || x == r
			}
			if !has {
				*list = append(*list, r)
			}
			err = s.Save()
		default:
			err = config.AddProjectRule(m.o.Root, scope == "project", effect, r)
		}
		if err != nil {
			return res.refuse("Could not save the rule: " + err.Error())
		}
		m.a.AddRule(effect, r)
	}
	where := map[string]string{"yours": "yours", "project": "this project", "local": "this project, only here"}[scope]
	res.result = map[string]any{"rules": anyStrings(rules), "effect": effect, "scope": scope}
	return m.say("Added the rule: "+effect+" "+permission.Describe(rules[0])+" · "+where+".", "ok")
}
