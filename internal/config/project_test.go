package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeProject(t *testing.T, root, name, text string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, ".kyro"), 0o755); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(root, ".kyro", name)
	if err := os.WriteFile(f, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return f
}

// One stray comma in .kyro/settings.local.json: an "always allow" answer
// leaves the file as it is and says why, and the readers name the file
// instead of skipping it without a word.
func TestBrokenProjectSettingsAreKept(t *testing.T) {
	root := t.TempDir()
	orig := "{\"mcp_servers\": {\"db\": {\"command\": \"pg-mcp\"}},\n \"hooks\": {\"pre_tool\": [{\"command\": \"./guard.sh\"}]},}"
	f := writeProject(t, root, "settings.local.json", orig)
	writeProject(t, root, "settings.json", `{"permissions": {"allow": ["glob"]}, "hooks": {"stop": [{"command": "true"}]}}`)

	err := AddProjectAllow(root, "run_shell_command(go test*)")
	if err == nil || !strings.Contains(err.Error(), "settings.local.json is not valid JSON (line 2") {
		t.Fatalf("AddProjectAllow on a broken file: %v", err)
	}
	if b, _ := os.ReadFile(f); string(b) != orig {
		t.Fatalf("the broken file was changed:\n%s", b)
	}

	rules, err := ReadProjectRules(root)
	if err == nil || !strings.Contains(err.Error(), "settings.local.json") || len(rules.Allow) != 1 {
		t.Fatalf("ReadProjectRules = %+v, %v", rules, err)
	}
	if r := ProjectRules(root); len(r.Allow) != 1 || r.Allow[0] != "glob" {
		t.Fatalf("the readable file still counts: %+v", r)
	}
	servers, hooks, err := ProjectExtensions(root)
	if err == nil || !strings.Contains(err.Error(), "settings.local.json") || len(servers) != 0 || hooks.Count() != 1 {
		t.Fatalf("ProjectExtensions = %v %+v, %v", servers, hooks, err)
	}

	// Once fixed, the rule is added and nothing else is lost.
	os.WriteFile(f, []byte(strings.Replace(orig, "]},}", "]}}", 1)), 0o644)
	if err := AddProjectAllow(root, "run_shell_command(go test*)"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(f)
	if !strings.Contains(string(b), "pg-mcp") || !strings.Contains(string(b), "guard.sh") || !strings.Contains(string(b), "go test*") {
		t.Fatalf("after the fix: %s", b)
	}
	if _, _, err := ProjectExtensions(root); err != nil {
		t.Fatal(err)
	}
}

// A rule added from the desktop's Settings: shared in settings.json (git
// told nothing) or only here in settings.local.json, with its effect.
func TestAddProjectRuleSharedOrHere(t *testing.T) {
	root := t.TempDir()
	os.Mkdir(filepath.Join(root, ".git"), 0o755)
	if err := AddProjectRule(root, true, "deny", "run_shell_command(git push*)"); err != nil {
		t.Fatal(err)
	}
	if err := AddProjectRule(root, false, "ask", "edit(.env*)"); err != nil {
		t.Fatal(err)
	}
	if err := AddProjectRule(root, false, "never", "glob"); err == nil {
		t.Fatal("an effect that is not allow, ask or deny was taken")
	}
	r := ProjectRules(root)
	if len(r.Deny) != 1 || r.Deny[0] != "run_shell_command(git push*)" || len(r.Ask) != 1 || r.Ask[0] != "edit(.env*)" || len(r.Allow) != 0 {
		t.Fatalf("rules = %+v", r)
	}
	if b, _ := os.ReadFile(filepath.Join(root, ".kyro", "settings.json")); !strings.Contains(string(b), "git push*") {
		t.Fatalf("settings.json = %s", b)
	}
	if b, _ := os.ReadFile(filepath.Join(root, ".gitignore")); !strings.Contains(string(b), ".kyro/settings.local.json") || strings.Contains(string(b), ".kyro/settings.json\n") {
		t.Fatalf(".gitignore = %q", b)
	}
}

// A missing or empty settings.local.json is simply created or filled.
func TestAddProjectAllowNewFile(t *testing.T) {
	root := t.TempDir()
	os.Mkdir(filepath.Join(root, ".git"), 0o755)
	if err := AddProjectAllow(root, "glob"); err != nil {
		t.Fatal(err)
	}
	if err := AddProjectAllow(root, "glob"); err != nil { // the same rule once
		t.Fatal(err)
	}
	if r := ProjectRules(root); len(r.Allow) != 1 || r.Allow[0] != "glob" {
		t.Fatalf("rules = %+v", r)
	}
	if b, _ := os.ReadFile(filepath.Join(root, ".gitignore")); !strings.Contains(string(b), ".kyro/settings.local.json") {
		t.Fatalf(".gitignore = %q", b)
	}
	empty := t.TempDir()
	writeProject(t, empty, "settings.local.json", "\n")
	if err := AddProjectAllow(empty, "glob"); err != nil {
		t.Fatal(err)
	}
	if r, err := ReadProjectRules(empty); err != nil || len(r.Allow) != 1 {
		t.Fatalf("rules = %+v, %v", r, err)
	}
	// "permissions" that is not an object is not replaced.
	odd := t.TempDir()
	f := writeProject(t, odd, "settings.local.json", `{"permissions": "ask me"}`)
	if err := AddProjectAllow(odd, "glob"); err == nil {
		t.Fatal("no error for permissions that are not an object")
	}
	if b, _ := os.ReadFile(f); string(b) != `{"permissions": "ask me"}` {
		t.Fatalf("changed: %s", b)
	}
}
