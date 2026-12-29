//go:build desktop

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/product"
)

// deskSharing is Kyro Desktop sharing Kyro Code's imports and memory, as
// the installed app does: two homes, Kyro Desktop's the app's own.
func deskSharing(t *testing.T) (code, desk string) {
	t.Helper()
	code, desk = t.TempDir(), t.TempDir()
	writeTestFile(t, filepath.Join(code, "settings.json"), "{}") // Kyro Code is on this computer
	t.Setenv("KYRO_HOME", code)
	t.Setenv("KYRO_DESKTOP_HOME", desk)
	was := product.Get()
	product.Set(product.KyroDesktop)
	t.Cleanup(func() { product.Set(was) })
	return code, desk
}

// deskAdd installs src from the window: the question, then its yes with
// the answer given (0: the first option).
func deskAdd(t *testing.T, src, folder string, answer int, extra map[string]any) map[string]any {
	t.Helper()
	out := deskSkillOp(t, src, folder, extra)
	id, _, _, _ := askOf(t, out)
	more := map[string]any{"yes": true, "answers": []int{answer}, "asked": []string{id}}
	for k, v := range extra {
		more[k] = v
	}
	out = deskSkillOp(t, src, folder, more)
	if out["done"] != true {
		t.Fatalf("not installed: %v", out)
	}
	return out
}

// deskAnswered sends a skill request, and its yes to the question it asks.
func deskAnswered(t *testing.T, req map[string]any) map[string]any {
	t.Helper()
	out, err := deskOp(t, req)
	if err != nil {
		t.Fatalf("%v: %v", req, err)
	}
	if a, ok := out["ask"].(map[string]any); ok {
		yes := map[string]any{"yes": true, "answers": []int{0}, "asked": []string{a["id"].(string)}}
		for k, v := range req {
			yes[k] = v
		}
		if out, err = deskOp(t, yes); err != nil {
			t.Fatalf("%v: %v", req, err)
		}
	}
	return out
}

// Remove (and the other bundle actions) act on the row's own copy: with
// Kyro Desktop's own copy of an import beside Kyro Code's shared one,
// scope user removes Kyro Desktop's and leaves Kyro Code's, scope shared
// removes Kyro Code's, whose question names Kyro Code's folder.
func TestDeskRemoveTheRowsOwnCopy(t *testing.T) {
	code, desk := deskSharing(t)
	folder := t.TempDir()
	src := hookPlugin(t, filepath.Join(t.TempDir(), "hookdemo"), "hookdemo", "echo hi")
	deskAdd(t, src, folder, 0, nil)
	shared, own := filepath.Join(code, "plugins", "hookdemo"), filepath.Join(desk, "plugins", "hookdemo")
	if _, err := os.Stat(shared); err != nil {
		t.Fatal("not in Kyro Code's folder")
	}
	// Kyro Desktop's own copy of it (an earlier first run's import made one)
	if err := os.CopyFS(own, os.DirFS(shared)); err != nil {
		t.Fatal(err)
	}
	q, err := deskOp(t, map[string]any{"op": "skill", "action": "remove", "name": "hookdemo", "scope": "user", "folder": folder})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, detail, _ := askOf(t, q); !strings.Contains(detail, ext.ShortPath(own)) {
		t.Fatalf("the question names %q, not Kyro Desktop's own copy", detail)
	}
	deskAnswered(t, map[string]any{"op": "skill", "action": "remove", "name": "hookdemo", "scope": "user", "folder": folder})
	if _, err := os.Stat(own); err == nil {
		t.Fatal("Kyro Desktop's own copy is still there")
	}
	if _, err := os.Stat(shared); err != nil {
		t.Fatal("Kyro Code's copy was removed for the row of Kyro Desktop's own")
	}
	q, _ = deskOp(t, map[string]any{"op": "skill", "action": "remove", "name": "hookdemo", "scope": "shared", "folder": folder})
	if _, _, detail, _ := askOf(t, q); !strings.Contains(detail, ext.ShortPath(shared)) {
		t.Fatalf("the shared copy's question names %q", detail)
	}
	deskAnswered(t, map[string]any{"op": "skill", "action": "remove", "name": "hookdemo", "scope": "shared", "folder": folder})
	if _, err := os.Stat(shared); err == nil {
		t.Fatal("the shared copy is still there")
	}
	if _, err := deskOp(t, map[string]any{"op": "skill", "action": "remove", "name": "x", "scope": "../.."}); err == nil {
		t.Fatal("an unknown scope")
	}
}

// Kyro Desktop's programs switch for an import it shares with Kyro Code
// writes only its own settings: Kyro Code's plugin.json (whose MCP servers'
// on and off are Kyro Code's) is never rewritten, so Kyro Code's servers
// and its kyro mcp list stay as Kyro Code has them. Kyro Desktop's own
// sessions run them on its own yes.
func TestDeskProgramsLeaveKyroCodesManifest(t *testing.T) {
	code, _ := deskSharing(t)
	folder := t.TempDir()
	src := hookPlugin(t, filepath.Join(t.TempDir(), "hookdemo"), "hookdemo", "echo hi")
	writeTestFile(t, filepath.Join(src, ".mcp.json"), `{"mcpServers":{"demo":{"command":"demo-server"}}}`)
	deskAdd(t, src, folder, 0, nil)
	manifest := filepath.Join(code, "plugins", "hookdemo", "plugin.json")
	before, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	// Kyro Code has its programs on: its plugin.json says the server is on.
	writeTestFile(t, manifest, strings.ReplaceAll(string(before), `"enabled": false`, `"enabled": true`))
	theirs, _ := os.ReadFile(manifest)
	deskAnswered(t, map[string]any{"op": "skill", "action": "programs_on", "name": "hookdemo", "folder": folder})
	s, _ := config.Load()
	if !s.ProgramsOn("hookdemo") {
		t.Fatal("Kyro Desktop's own switch is not on")
	}
	list, _ := deskOp(t, map[string]any{"op": "skill", "action": "list", "folder": folder})
	if !strings.Contains(fmt.Sprint(list["bundles"]), "programsOn:true") {
		t.Fatalf("listed off: %v", list["bundles"])
	}
	if _, err := deskOp(t, map[string]any{"op": "skill", "action": "programs_off", "name": "hookdemo", "folder": folder}); err != nil {
		t.Fatal(err)
	}
	if now, _ := os.ReadFile(manifest); string(now) != string(theirs) {
		t.Fatalf("Kyro Code's plugin.json was rewritten:\n%s", now)
	}
	if s, _ := config.Load(); s.ProgramsOn("hookdemo") {
		t.Fatal("still on in Kyro Desktop")
	}
}

// The programs of a This project only import turn on in the window too:
// the request names the project, as its row's scope says.
func TestDeskProgramsOfAProjectImport(t *testing.T) {
	deskHome(t)
	folder := t.TempDir()
	if err := config.Trust(folder); err != nil {
		t.Fatal(err)
	}
	src := hookPlugin(t, filepath.Join(t.TempDir(), "kd-guard"), "kd-guard", "echo guard")
	deskAdd(t, src, folder, 0, map[string]any{"project": true})
	out, err := deskOp(t, map[string]any{"op": "skill", "action": "programs_on", "name": "kd-guard", "folder": folder, "scope": "project"})
	if err != nil {
		t.Fatalf("a project import's Turn on…: %v", err)
	}
	if _, _, detail, _ := askOf(t, out); !strings.Contains(detail, "echo guard") {
		t.Fatalf("the question: %q", detail)
	}
	deskAnswered(t, map[string]any{"op": "skill", "action": "programs_on", "name": "kd-guard", "folder": folder, "scope": "project"})
	if s, _ := config.Load(); !s.ProgramsOn("kd-guard") {
		t.Fatal("not on")
	}
	// A plugin of the user's own (format ""): what the core says names the
	// window's place for it, never the command line.
	writeTestFile(t, filepath.Join(config.PluginsDir(), "myplug", "plugin.json"), `{"name":"myplug","mcp_servers":{"demo":{"command":"demo-server"}}}`)
	writeTestFile(t, filepath.Join(config.PluginsDir(), "myplug", "skills", "mysk", "SKILL.md"), "---\nname: mysk\ndescription: Mine.\n---\nB\n")
	for _, action := range []string{"remove", "programs_off"} {
		_, err := deskOp(t, map[string]any{"op": "skill", "action": action, "name": "myplug", "folder": folder})
		if err == nil || strings.Contains(err.Error(), "kyro ") {
			t.Fatalf("%s of a Kyro plugin: %v", action, err)
		}
	}
}

// Check for updates with two imports changed: one pick list whose button
// says Update (not Install), with what each update changes above its rows
// (the files, not "? → ?"); the ticked are updated. With nothing new it is
// done with no reload for an open session.
func TestDeskUpdatePickSaysWhatChanges(t *testing.T) {
	deskHome(t)
	folder := t.TempDir()
	var dirs []string
	for _, n := range []string{"r1-sk", "r2-sk"} {
		d := filepath.Join(t.TempDir(), n)
		writeTestFile(t, filepath.Join(d, "SKILL.md"), "---\nname: "+n+"\ndescription: The "+n+" skill.\n---\nBody.\n")
		deskAdd(t, d, folder, 0, nil)
		dirs = append(dirs, d)
	}
	r, err := deskTool(t, map[string]any{"op": "skill", "action": "update", "folder": folder})
	if err != nil || !r.Done || r.Reload {
		t.Fatalf("up to date: %+v %v", r, err)
	}
	if r.Ask != nil {
		t.Fatalf("asked with nothing new: %+v", r.Ask)
	}
	for _, d := range dirs {
		writeTestFile(t, filepath.Join(d, "SKILL.md"), "---\nname: "+filepath.Base(d)+"\ndescription: The changed skill.\n---\nBody 2.\n")
	}
	r, err = deskTool(t, map[string]any{"op": "skill", "action": "update", "folder": folder})
	if err != nil || r.Ask == nil || !r.Ask.Multi {
		t.Fatalf("update: %+v %v", r, err)
	}
	if strings.Join(r.Ask.Options, "|") != "Update|No" {
		t.Fatalf("its buttons: %v", r.Ask.Options)
	}
	if !strings.Contains(r.Ask.Detail, "SKILL.md") || !strings.Contains(r.Ask.Detail, "r2-sk") {
		t.Fatalf("what changes is not shown: %q", r.Ask.Detail)
	}
	for _, it := range r.Ask.Items {
		if strings.Contains(it.Detail, "?") {
			t.Fatalf("row %+v", it)
		}
	}
	r, err = deskTool(t, map[string]any{"op": "skill", "action": "update", "folder": folder, "yes": true, "picks": []int{0, 1}, "picksFor": r.Ask.ID})
	if err != nil || !r.Done || !r.Reload || strings.Contains(joinLines(r.Lines), "?") {
		t.Fatalf("updated: %+v %v", r, err)
	}
}

// A collection's pick list is the install question for the skills ticked:
// it says where they are from and where they go, that they are installed
// at once, and a row says what its skill carries (scripts).
func TestDeskPickListSaysWhatItInstalls(t *testing.T) {
	deskHome(t)
	src := t.TempDir()
	deskSkillDir(t, filepath.Join(src, "skills"), "alpha", "beta")
	writeTestFile(t, filepath.Join(src, "skills", "alpha", "scripts", "x.py"), "print(1)\n")
	r, err := deskTool(t, map[string]any{"op": "skill", "action": "add", "source": src, "folder": t.TempDir()})
	if err != nil || r.Ask == nil || !r.Ask.Multi {
		t.Fatalf("%+v %v", r, err)
	}
	if !strings.Contains(r.Ask.Detail, "From ") || !strings.Contains(r.Ask.Detail, "Into ") || !strings.Contains(r.Ask.Detail, "installed at once") {
		t.Fatalf("its head: %q", r.Ask.Detail)
	}
	if !strings.Contains(r.Ask.Items[0].Detail, "has scripts/ (1 file)") || strings.Contains(r.Ask.Items[1].Detail, "scripts") {
		t.Fatalf("rows: %+v", r.Ask.Items)
	}
	if strings.Join(r.Ask.Options, "|") != "Install|No" {
		t.Fatalf("buttons %v", r.Ask.Options)
	}
}

// What the core says reaches the window in its words: no terminal command
// for a control the window has, and "Kyro Code" kept where it names the
// other app (a skill's own words, sharing).
func TestDeskSkillWordsForTheWindow(t *testing.T) {
	code, _ := deskSharing(t)
	folder := t.TempDir()
	d := filepath.Join(t.TempDir(), "kd-alpha")
	writeTestFile(t, filepath.Join(d, "SKILL.md"), "---\nname: kd-alpha\ndescription: Alpha.\n---\nBody.\n")
	deskAdd(t, d, folder, 0, nil)
	r, err := deskTool(t, map[string]any{"op": "skill", "action": "off", "name": "kd-alpha", "folder": folder})
	if err != nil || strings.Contains(joinLines(r.Lines), "/reload") || strings.Contains(joinLines(r.Lines), "/skills") {
		t.Fatalf("off: %s %v", joinLines(r.Lines), err)
	}
	if _, err := deskOp(t, map[string]any{"op": "skill", "action": "add", "source": d, "folder": t.TempDir(), "project": true}); err == nil ||
		strings.Contains(err.Error(), "--project") || !strings.Contains(err.Error(), "This project only") {
		t.Fatalf("untrusted: %v", err)
	}
	if _, err := deskOp(t, map[string]any{"op": "skill", "action": "remove", "name": "no-such", "folder": folder}); err == nil || strings.Contains(err.Error(), "kyro skill") {
		t.Fatalf("no such: %v", err)
	}
	// a skill of Kyro Code's own whose words name Kyro Code
	writeTestFile(t, filepath.Join(code, "skills", "kc-two", "SKILL.md"), "---\nname: kc-two\ndescription: kc-two from Kyro Code.\n---\nB\n")
	out := deskSkillOp(t, "kyro:kc-two", folder, nil)
	if _, _, detail, _ := askOf(t, out); !strings.Contains(detail, "kc-two from Kyro Code.") {
		t.Fatalf("its own words changed: %q", detail)
	}
	if _, err := deskOp(t, map[string]any{"op": "skill", "action": "add", "source": "kyro:no-such", "folder": folder}); err == nil ||
		!strings.Contains(err.Error(), "Kyro Code has no skill") || strings.Contains(err.Error(), "kyro skill") {
		t.Fatalf("kyro:no-such: %v", err)
	}
	m, err := deskOp(t, map[string]any{"op": "memory", "action": "set_settings", "value": map[string]any{"shared": false, "auto": false}, "folder": folder})
	if err != nil {
		t.Fatal(err)
	}
	if line := m["line"].(string); !strings.Contains(line, "Sharing with Kyro Code") || strings.Contains(line, "Kyro Desktop") || strings.Contains(line, "start of the prompt") {
		t.Fatalf("memory's line: %q", line)
	}
}

// With sharing, a skill of Kyro Code's own imported from Found on this
// computer goes into Kyro Desktop's own folder: Kyro Code's folder is not
// written (it would hold that skill twice).
func TestDeskKyroCodesSkillImportsIntoOwnFolder(t *testing.T) {
	code, desk := deskSharing(t)
	writeTestFile(t, filepath.Join(code, "skills", "kc-one", "SKILL.md"), "---\nname: kc-one\ndescription: One.\n---\nB\n")
	deskAdd(t, "kyro:kc-one", t.TempDir(), 0, nil)
	if _, err := os.Stat(filepath.Join(code, "plugins")); err == nil {
		t.Fatal("written into Kyro Code's folder")
	}
	if _, err := os.Stat(filepath.Join(desk, "plugins", "kyro-kc-one", "skills", "kc-one", "SKILL.md")); err != nil {
		t.Fatal("not in Kyro Desktop's own folder")
	}
	// Check for updates finds it there too (nothing new among the shared ones)
	writeTestFile(t, filepath.Join(code, "skills", "kc-one", "SKILL.md"), "---\nname: kc-one\ndescription: One, changed.\n---\nB2\n")
	out := deskAnswered(t, map[string]any{"op": "skill", "action": "update", "folder": t.TempDir()})
	if !strings.Contains(fmt.Sprint(out["lines"]), "Updated kyro-kc-one") {
		t.Fatalf("Check for updates: %v", out)
	}
}

// The list says who replaced a bundle, counts a folder's skills also when
// a skill of the same name hides them, and says when Kyro Code is not on
// this computer (nothing to share yet).
func TestDeskListWords(t *testing.T) {
	code, desk := deskSharing(t)
	folder := t.TempDir()
	d := filepath.Join(t.TempDir(), "kd-beta")
	writeTestFile(t, filepath.Join(d, "SKILL.md"), "---\nname: kd-beta\ndescription: Beta.\n---\nBody.\n")
	deskAdd(t, d, folder, 0, nil)
	if err := os.CopyFS(filepath.Join(desk, "plugins", "kd-beta"), os.DirFS(filepath.Join(code, "plugins", "kd-beta"))); err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	writeTestFile(t, filepath.Join(other, "kd-beta", "SKILL.md"), "---\nname: kd-beta\ndescription: Hidden.\n---\nB\n")
	writeTestFile(t, filepath.Join(desk, "settings.json"), `{"other_skills": [`+jsonString(other)+`]}`)
	list, err := deskOp(t, map[string]any{"op": "skill", "action": "list", "folder": folder})
	if err != nil {
		t.Fatal(err)
	}
	b := fmt.Sprint(list["bundles"])
	if !strings.Contains(b, "replacedBy:Kyro Desktop's own") {
		t.Fatalf("bundles %s", b)
	}
	if f := fmt.Sprint(list["folders"]); !strings.Contains(f, "hidden:1") || !strings.Contains(f, "count:1") {
		t.Fatalf("folders %s %v", f, list["folders"])
	}
	t.Setenv("KYRO_HOME", filepath.Join(t.TempDir(), "not-there"))
	m, _ := deskOp(t, map[string]any{"op": "memory", "action": "get_settings", "folder": folder})
	if set := m["settings"].(map[string]any); set["sharedAvailable"] != false {
		t.Fatalf("Kyro Code not here: %v", set)
	}
}

func jsonString(s string) string { return `"` + strings.ReplaceAll(s, `\`, `\\`) + `"` }

// Turning sharing off is asked first in the window, with what stays with
// Kyro Code: the memory section's settings count Kyro Code's notes (yours
// and every project's, by their files' names) and its imports (a plugin
// added the old way is not one), and while sharing is off the skill list
// says how many of Kyro Code's imports it leaves out.
func TestDeskSharingOffSaysWhatStays(t *testing.T) {
	code, _ := deskSharing(t)
	for _, f := range []string{"memory/user/20261201-100000.md", "memory/user/20261202-100000.md", "memory/shop-1a2b3c4d/20261203-100000.md"} {
		writeTestFile(t, filepath.Join(code, f), "---\nkind: note\n---\nA fact.\n")
	}
	for name, format := range map[string]string{"pdf": "skill", "hookify": "claude-plugin", "old": ""} {
		writeTestFile(t, filepath.Join(code, "plugins", name, ".kyro-source.json"), fmt.Sprintf(`{"kind":"git","source":"https://example.com/%s","format":%q}`, name, format))
	}
	folder := t.TempDir()
	mem := func(req map[string]any) map[string]any {
		t.Helper()
		req["op"], req["folder"] = "memory", folder
		out, err := deskOp(t, req)
		if err != nil {
			t.Fatal(err)
		}
		return out["settings"].(map[string]any)
	}
	set := mem(map[string]any{"action": "list"})
	if set["shared"] != true || set["codeNotes"] != float64(3) || set["codeImports"] != float64(2) {
		t.Fatalf("what sharing brings: %v", set)
	}
	unshared := func() any {
		t.Helper()
		list, err := deskOp(t, map[string]any{"op": "skill", "action": "list", "folder": folder})
		if err != nil {
			t.Fatal(err)
		}
		return list["unshared"]
	}
	if u := unshared(); u != nil {
		t.Fatalf("sharing on leaves nothing out: %v", u)
	}
	mem(map[string]any{"action": "set_settings", "value": map[string]any{"shared": false}})
	if u := unshared(); u != float64(2) {
		t.Fatalf("sharing off: Kyro Code's imports left out: %v", u)
	}
	mem(map[string]any{"action": "set_settings", "value": map[string]any{"shared": true}})
	if u := unshared(); u != nil {
		t.Fatalf("sharing on again: %v", u)
	}
}
