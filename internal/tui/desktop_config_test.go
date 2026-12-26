package tui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/remote"
)

// The settings with no /settings row of their own are read, set, saved
// and used at once where the session can; a bad value is refused.
func TestDesktopConfigSetsWhatOnlyTheFileSet(t *testing.T) {
	m, v := deskModel(t)
	set := func(id, name, value string) map[string]any {
		return deskRun(t, m, v, remote.Command{Type: "desktop.config", ID: id, Args: "set", Name: name, Value: json.RawMessage(value)})
	}
	now := asJSON(deskRun(t, m, v, remote.Command{Type: "desktop.config", ID: "c0", Args: "get"})["result"])
	if now["goal_turns"] != float64(20) || now["mcp_tools"] != "auto" || now["codemode"] != false || now["idle_compact_minutes"] != float64(10) || now["device"] == "" {
		t.Fatalf("defaults: %v", now)
	}
	// This device's name, as Settings gives it to the session.
	t.Setenv("KYRO_DEVICE_NAME", "Lab PC, Kyro Desktop")
	if n := asJSON(deskRun(t, m, v, remote.Command{Type: "desktop.config", ID: "c00", Args: "get"})["result"])["device"]; n != "Lab PC, Kyro Desktop" {
		t.Fatalf("device name: %v", n)
	}

	if ack := set("c1", "goal_turns", "7"); ack["status"] == remote.Refused || m.a.GoalTurns() != 7 || *m.o.Settings.GoalTurns != 7 {
		t.Fatalf("goal turns: %v, agent %d", ack, m.a.GoalTurns())
	}
	if ack := set("c2", "goal_turns", "-1"); ack["status"] != remote.Refused {
		t.Fatalf("a negative goal turn limit was taken: %v", ack)
	}
	if set("c3", "codemode", "true"); !m.a.Codemode() || !m.o.Settings.Codemode {
		t.Fatal("codemode not turned on")
	}
	if ack := set("c4", "formatters", `{".PY":"black -q {file}"}`); ack["status"] == remote.Refused || m.o.Settings.Formatters[".py"] != "black -q {file}" {
		t.Fatalf("formatters: %v %v", ack, m.o.Settings.Formatters)
	}
	if ack := set("c5", "formatters", `{"py":"black"}`); ack["status"] != remote.Refused {
		t.Fatalf("a file ending without its dot was taken: %v", ack)
	}
	if set("c6", "mcp_tools", `"on_demand"`); m.o.Settings.MCPTools != "on_demand" {
		t.Fatal("mcp tools not set")
	}
	if set("c7", "other_skills", `["~/.claude/skills"," ","~/.claude/skills"]`); len(m.o.Settings.OtherSkills) != 1 {
		t.Fatalf("other skills: %v", m.o.Settings.OtherSkills)
	}
	if ack := set("c8", "hook_add", `{"event":"post_tool","match":"edit|write_file","command":"gofmt -w"}`); ack["status"] == remote.Refused || len(m.o.Settings.Hooks.PostTool) != 1 {
		t.Fatalf("hook add: %v", ack)
	}
	if ack := set("c9", "hook_add", `{"event":"stop","match":"edit","command":"x"}`); ack["status"] != remote.Refused {
		t.Fatalf("a match on a turn's end was taken: %v", ack)
	}
	got := asJSON(deskRun(t, m, v, remote.Command{Type: "desktop.config", ID: "c10", Args: "get"})["result"])
	if hs, _ := got["hooks"].([]any); len(hs) != 1 {
		t.Fatalf("hooks read back: %v", got["hooks"])
	}
	if set("c11", "hook_remove", `{"event":"post_tool","index":0}`); len(m.o.Settings.Hooks.PostTool) != 0 {
		t.Fatal("hook not removed")
	}
	if ack := set("c12", "rule_add", `{"pattern":"Bash(git push:*)","effect":"ask","scope":"yours"}`); ack["status"] == remote.Refused || len(m.o.Settings.Permissions.Ask) != 1 {
		t.Fatalf("rule add: %v", ack)
	}
	if ack := set("c13", "rule_add", `{"pattern":"Edit(src/**)","effect":"deny","scope":"project"}`); ack["status"] == remote.Refused {
		t.Fatalf("project rule: %v", ack)
	}
	if r := config.ProjectRules(m.o.Root); len(r.Deny) != 1 || r.Deny[0] != "Edit(src/**)" {
		t.Fatalf("project rules: %+v", r)
	}
	reads := asJSON(deskRun(t, m, v, remote.Command{Type: "desktop.config", ID: "c14", Args: "describe", Value: json.RawMessage(`"Bash(git push:*)"`)})["result"])
	if s, _ := reads["reads"].(string); !strings.Contains(s, "git push") {
		t.Fatalf("reads as: %v", reads)
	}
	if ack := set("c15", "theme", `"x"`); ack["status"] != remote.Refused {
		t.Fatalf("an unknown setting was taken: %v", ack)
	}

	// All of it is in the file, merged as /settings saves.
	b, err := os.ReadFile(filepath.Join(os.Getenv("KYRO_HOME"), "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"goal_turns": 7`, `"codemode": true`, `"mcp_tools": "on_demand"`, `"other_skills"`, `"black -q {file}"`, `Bash(git push:*)`} {
		if !strings.Contains(string(b), want) {
			t.Fatalf("settings.json lacks %s:\n%s", want, b)
		}
	}
}
