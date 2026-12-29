//go:build desktop

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/desktop/tool"
	"github.com/sirxsniper/kyro-harness/internal/product"
)

// deskAsk runs one of the window's requests as --desktop-tool does.
func deskTool(t *testing.T, req map[string]any) (deskSetup, error) {
	t.Helper()
	raw, _ := json.Marshal(req)
	res, err := tool.More[req["op"].(string)](raw)
	if err != nil {
		return deskSetup{}, err
	}
	b, _ := json.Marshal(res)
	var out deskSetup
	json.Unmarshal(b, &out)
	return out, nil
}

func deskHome(t *testing.T) string {
	home := t.TempDir()
	t.Setenv("KYRO_DESKTOP_HOME", home)
	t.Setenv("KYRO_HOME", home)
	return home
}

// A plugin from the window: added after the question the terminal asks
// (what it adds, shown first), turned off and on, removed.
func TestDesktopPluginFlow(t *testing.T) {
	deskHome(t)
	src := samplePlugin(t, filepath.Join(t.TempDir(), "changelog"))
	folder := t.TempDir()
	r, err := deskTool(t, map[string]any{"op": "plugin", "action": "add", "source": src, "folder": folder})
	if err != nil || r.Done || r.Ask == nil || !strings.Contains(r.Ask.Title, "changelog") {
		t.Fatalf("add without an answer: %+v %v", r, err)
	}
	if text := joinLines(r.Lines); !strings.Contains(text, "changelog-entry") || strings.Contains(text, "\x1b[") {
		t.Fatalf("what it adds: %q", text)
	}
	if _, err := os.Stat(filepath.Join(config.PluginsDir(), "changelog")); err == nil {
		t.Fatal("installed before the answer")
	}
	r, err = deskTool(t, map[string]any{"op": "plugin", "action": "add", "source": src, "folder": folder, "yes": true})
	if err != nil || !r.Done || !r.Reload {
		t.Fatalf("add: %+v %v", r, err)
	}
	if _, err := os.Stat(filepath.Join(config.PluginsDir(), "changelog", "plugin.json")); err != nil {
		t.Fatalf("not installed: %v", err)
	}
	if strings.Contains(joinLines(r.Lines), "kyro plugin") {
		t.Fatalf("the command line's words: %q", joinLines(r.Lines))
	}
	if r, err = deskTool(t, map[string]any{"op": "plugin", "action": "disable", "name": "changelog"}); err != nil || !r.Done {
		t.Fatalf("disable: %+v %v", r, err)
	}
	if s, _ := config.Load(); !s.PluginDisabled("changelog") {
		t.Fatal("not turned off")
	}
	if r, err = deskTool(t, map[string]any{"op": "plugin", "action": "remove", "name": "changelog", "yes": true}); err != nil || !r.Done {
		t.Fatalf("remove: %+v %v", r, err)
	}
	if _, err := os.Stat(filepath.Join(config.PluginsDir(), "changelog")); err == nil {
		t.Fatal("still there")
	}
	if _, err := deskTool(t, map[string]any{"op": "plugin", "action": "remove", "name": "nothing", "yes": true}); err == nil || strings.Contains(err.Error(), "kyro plugin") {
		t.Fatalf("removing what is not there: %v", err)
	}
}

// An MCP server from the window: the key written out is offered as
// ${NAME}, as the terminal offers it; removed.
func TestDesktopMCPFlow(t *testing.T) {
	deskHome(t)
	folder := t.TempDir()
	add := map[string]any{"op": "mcp", "action": "add", "name": "docs", "folder": folder, "command": "npx", "args": []string{"-y", "docs-mcp"},
		"env": map[string]string{"DOCS_API_KEY": "sk-abcdefghijklmnopqrstuvwxyz123456"}}
	r, err := deskTool(t, add)
	if err != nil || r.Done || r.Ask == nil || len(r.Ask.Options) != 3 {
		t.Fatalf("add without an answer: %+v %v", r, err)
	}
	add["yes"], add["answer"] = true, 0
	if r, err = deskTool(t, add); err != nil || !r.Done {
		t.Fatalf("add: %+v %v", r, err)
	}
	s, _ := config.Load()
	if got := s.MCPServers["docs"]; got.Command != "npx" || got.Env["DOCS_API_KEY"] != "${DOCS_API_KEY}" {
		t.Fatalf("saved %+v", got)
	}
	if r, err = deskTool(t, map[string]any{"op": "mcp", "action": "remove", "name": "docs", "folder": folder, "yes": true}); err != nil || !r.Done {
		t.Fatalf("remove: %+v %v", r, err)
	}
	if s, _ := config.Load(); s.MCPServers["docs"].Command != "" {
		t.Fatal("still saved")
	}
	if r, err = deskTool(t, map[string]any{"op": "mcp", "action": "doctor", "folder": folder}); err != nil || !r.Done || len(r.Servers) != 0 {
		t.Fatalf("doctor with none: %+v %v", r, err)
	}
}

func TestDesktopPortsDoctorAndFiles(t *testing.T) {
	home := deskHome(t)
	set := func(ports ...string) ([]string, error) {
		raw, _ := json.Marshal(map[string]any{"op": "ports", "set": true, "ports": ports})
		res, err := tool.More["ports"](raw)
		if err != nil {
			return nil, err
		}
		return res.([]string), nil
	}
	if _, err := set("8080", "nine"); err == nil {
		t.Fatal("a port that is no port was saved")
	}
	if got, err := set("8080", " 8090-8092 ", "8080"); err != nil || strings.Join(got, ",") != "8080,8090-8092" {
		t.Fatalf("ports %v %v", got, err)
	}
	if s, _ := config.Load(); !s.ReservedPorts.Has(8091) {
		t.Fatal("not saved")
	}

	raw, _ := json.Marshal(map[string]any{"op": "doctor", "folder": t.TempDir()})
	res, err := tool.More["doctor"](raw)
	if err != nil {
		t.Fatal(err)
	}
	rows := res.(map[string]any)["lines"].([]deskDoctorRow)
	if len(rows) == 0 || !strings.HasPrefix(rows[0].Label, "Engine ") {
		t.Fatalf("rows %+v", rows)
	}
	for _, r := range rows {
		if strings.Contains(r.Label+r.Detail, "terminal") || strings.Contains(r.Label+r.Detail, "PATH") {
			t.Fatalf("a terminal's row: %+v", r)
		}
	}

	project := t.TempDir()
	for which, want := range map[string]string{"instructions": filepath.Join(home, "KYRO.md"), "project_instructions": filepath.Join(project, "KYRO.md"),
		"settings": filepath.Join(home, "settings.json"), "project_settings": filepath.Join(project, ".kyro", "settings.json")} {
		raw, _ := json.Marshal(map[string]any{"op": "engine_file", "which": which, "folder": project})
		res, err := tool.More["engine_file"](raw)
		if err != nil {
			t.Fatalf("%s: %v", which, err)
		}
		if p := res.(map[string]any)["path"]; p != want {
			t.Fatalf("%s at %v, want %s", which, p, want)
		}
		if _, err := os.Stat(want); err != nil {
			t.Fatalf("%s not made: %v", which, err)
		}
	}
}

func joinLines(ls []deskLine) string {
	var b strings.Builder
	for _, l := range ls {
		b.WriteString(l.Level + ": " + l.Text + "\n")
	}
	return b.String()
}

// deskOp runs one of the window's requests and gives its answer as JSON.
func deskOp(t *testing.T, req map[string]any) (map[string]any, error) {
	t.Helper()
	raw, _ := json.Marshal(req)
	res, err := tool.More[req["op"].(string)](raw)
	if err != nil {
		return nil, err
	}
	b, _ := json.Marshal(res)
	var out map[string]any
	json.Unmarshal(b, &out)
	return out, nil
}

// deskSkillDir is a folder holding one skill folder per name.
func deskSkillDir(t *testing.T, root string, names ...string) string {
	t.Helper()
	for _, n := range names {
		writeTestFile(t, filepath.Join(root, n, "SKILL.md"), "---\nname: "+n+"\ndescription: The "+n+" skill. Use when "+n+" is asked for.\n---\nDo "+n+".\n")
	}
	return root
}

// A skill from the window: the first call shows what it adds and asks;
// the second, with the answer, installs it; it is listed, turned off,
// and removed.
func TestDeskSkillAskThenYes(t *testing.T) {
	deskHome(t)
	src := deskSkillDir(t, t.TempDir(), "pdf")
	src = filepath.Join(src, "pdf")
	folder := t.TempDir()
	r, err := deskTool(t, map[string]any{"op": "skill", "action": "add", "source": src, "folder": folder})
	if err != nil || r.Done || r.Ask == nil || strings.Join(r.Ask.Options, "|") != "Install|No" || r.Ask.Multi {
		t.Fatalf("add without an answer: %+v %v", r, err)
	}
	if !strings.Contains(r.Ask.Detail, "Skill pdf") || !strings.Contains(r.Ask.Detail, "nothing in it runs by itself") {
		t.Fatalf("the preview: %q", r.Ask.Detail)
	}
	s, _ := config.Load()
	dest := filepath.Join(config.ImportsDir(s), "pdf")
	if _, err := os.Stat(dest); err == nil {
		t.Fatal("installed before the answer")
	}
	r, err = deskTool(t, map[string]any{"op": "skill", "action": "add", "source": src, "folder": folder, "yes": true, "answer": 0, "asked": []string{r.Ask.ID}})
	if err != nil || !r.Done || !r.Reload || !strings.Contains(joinLines(r.Lines), "Installed pdf") {
		t.Fatalf("add: %+v %v", r, err)
	}
	if _, err := os.Stat(filepath.Join(dest, "skills", "pdf", "SKILL.md")); err != nil {
		t.Fatal("not installed")
	}
	list, err := deskOp(t, map[string]any{"op": "skill", "action": "list", "folder": folder})
	if err != nil {
		t.Fatal(err)
	}
	state := func(list map[string]any) string {
		for _, x := range list["skills"].([]any) {
			if row := x.(map[string]any); row["name"] == "pdf" {
				return row["state"].(string) + " " + row["bundle"].(string)
			}
		}
		return ""
	}
	if got := state(list); got != "on pdf" {
		t.Fatalf("listed %q: %v", got, list["skills"])
	}
	bundles := fmt.Sprint(list["bundles"])
	if !strings.Contains(bundles, "format:skill") || list["promptBudget"] != float64(32<<10) || list["promptBytes"].(float64) <= 0 {
		t.Fatalf("bundles %s, budget %v %v", bundles, list["promptBudget"], list["promptBytes"])
	}
	if r, err = deskTool(t, map[string]any{"op": "skill", "action": "off", "name": "pdf", "folder": folder}); err != nil || !r.Done {
		t.Fatalf("off: %+v %v", r, err)
	}
	if list, _ = deskOp(t, map[string]any{"op": "skill", "action": "list", "folder": folder}); state(list) != "off pdf" {
		t.Fatalf("after off: %q", state(list))
	}
	if s, _ := config.Load(); !s.SkillDisabled("pdf") {
		t.Fatal("not saved")
	}
	r, err = deskTool(t, map[string]any{"op": "skill", "action": "remove", "name": "pdf", "folder": folder})
	if err == nil && r.Ask != nil {
		r, err = deskTool(t, map[string]any{"op": "skill", "action": "remove", "name": "pdf", "folder": folder, "yes": true, "answer": 0, "asked": []string{r.Ask.ID}})
	}
	if err != nil || !r.Done {
		t.Fatalf("remove: %+v %v", r, err)
	}
	if _, err := os.Stat(dest); err == nil {
		t.Fatal("still there")
	}
	if _, err := deskTool(t, map[string]any{"op": "skill", "action": "shout"}); err == nil {
		t.Fatal("an unknown action")
	}
}

// A collection from the window: its pick list comes back as one ask with
// a row per skill; the rows ticked are installed, nothing else.
func TestDeskSkillMultiPick(t *testing.T) {
	deskHome(t)
	src := t.TempDir()
	deskSkillDir(t, filepath.Join(src, "skills"), "alpha", "beta", "gamma")
	folder := t.TempDir()
	r, err := deskTool(t, map[string]any{"op": "skill", "action": "add", "source": src, "folder": folder})
	if err != nil || r.Done || r.Ask == nil || !r.Ask.Multi || len(r.Ask.Items) != 3 {
		t.Fatalf("a pick list: %+v %v", r.Ask, err)
	}
	if r.Ask.Items[0].Label != "alpha" || !strings.Contains(r.Ask.Items[1].Detail, "The beta skill") {
		t.Fatalf("rows %+v", r.Ask.Items)
	}
	r, err = deskTool(t, map[string]any{"op": "skill", "action": "add", "source": src, "folder": folder, "yes": true, "picks": []int{0, 2}, "picksFor": r.Ask.ID})
	if err != nil || !r.Done {
		t.Fatalf("add the ticked: %+v %v", r, err)
	}
	s, _ := config.Load()
	var got []string
	entries, _ := os.ReadDir(config.ImportsDir(s))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		skills, _ := os.ReadDir(filepath.Join(config.ImportsDir(s), e.Name(), "skills"))
		for _, sk := range skills {
			got = append(got, sk.Name())
		}
	}
	if strings.Join(got, ",") != "alpha,gamma" {
		t.Fatalf("installed %v", got)
	}
}

// Memory from the window, with no session: notes added (yours, this
// project's), changed, moved, undone, searched, deleted; machines listed;
// the switches read and saved.
func TestDeskMemoryOps(t *testing.T) {
	deskHome(t)
	folder := t.TempDir()
	op := func(req map[string]any) map[string]any {
		t.Helper()
		req["op"], req["folder"] = "memory", folder
		out, err := deskOp(t, req)
		if err != nil {
			t.Fatalf("%v: %v", req, err)
		}
		return out
	}
	got := op(map[string]any{"action": "list"})
	set := got["settings"].(map[string]any)
	if set["on"] != true || set["auto"] != true || len(got["notes"].([]any)) != 0 {
		t.Fatalf("an empty memory: %v", got)
	}
	s, _ := config.Load()
	if set["where"] != config.MemoryRoot(s) {
		t.Fatalf("where %v, want %s", set["where"], config.MemoryRoot(s))
	}
	got = op(map[string]any{"action": "add", "text": "I use a Pixel 9 for testing.", "scope": "user"})
	notes := got["notes"].([]any)
	if len(notes) != 1 || !strings.HasPrefix(notes[0].(map[string]any)["id"].(string), "u-") || notes[0].(map[string]any)["kind"] != "user" {
		t.Fatalf("added yours: %v", notes)
	}
	got = op(map[string]any{"action": "add", "text": "The site deploys with make ship.", "subject": "deploy steps", "kind": "project"})
	var proj map[string]any
	for _, n := range got["notes"].([]any) {
		if n.(map[string]any)["scope"] == "project" {
			proj = n.(map[string]any)
		}
	}
	if proj == nil || !strings.HasPrefix(proj["id"].(string), "p-") || proj["subject"] != "deploy steps" {
		t.Fatalf("added this project's: %v", got["notes"])
	}
	if c := got["counts"].(map[string]any); c["yours"] != float64(1) || c["project"] != float64(1) {
		t.Fatalf("counts %v", c)
	}
	id := proj["id"].(string)
	op(map[string]any{"action": "change", "id": id, "text": "The site deploys with make release."})
	got = op(map[string]any{"action": "undo", "id": id})
	if !strings.Contains(got["line"].(string), "make ship") {
		t.Fatalf("undo: %v", got["line"])
	}
	got = op(map[string]any{"action": "move", "id": id, "scope": "user"})
	if c := got["counts"].(map[string]any); c["yours"] != float64(2) || c["project"] != float64(0) {
		t.Fatalf("moved: %v", c)
	}
	// And a note of yours to this project, which failed with no project
	// for memory notes ("").
	var mine string
	for _, n := range got["notes"].([]any) {
		if strings.Contains(n.(map[string]any)["text"].(string), "make ship") {
			mine = n.(map[string]any)["id"].(string)
		}
	}
	if out, err := deskOp(t, map[string]any{"op": "memory", "folder": folder, "action": "move", "id": mine, "scope": "project"}); err != nil || !strings.HasPrefix(out["line"].(string), "Memory moved to this project's: ") {
		t.Fatalf("a note of yours (%s) moved to the project: %v %v", mine, out, err)
	}
	moved := op(map[string]any{"action": "list", "scope": "project"})["notes"].([]any)
	if len(moved) != 1 || !strings.HasPrefix(moved[0].(map[string]any)["id"].(string), "p-") {
		t.Fatalf("this project's after the move: %v", moved)
	}
	got = op(map[string]any{"action": "move", "id": moved[0].(map[string]any)["id"], "scope": "user"})
	if c := got["counts"].(map[string]any); c["yours"] != float64(2) || c["project"] != float64(0) {
		t.Fatalf("moved back: %v", c)
	}
	got = op(map[string]any{"action": "search", "query": "pixel"})
	if n := got["notes"].([]any); len(n) != 1 || !strings.Contains(n[0].(map[string]any)["text"].(string), "Pixel 9") {
		t.Fatalf("search: %v", got["notes"])
	}
	if _, err := deskOp(t, map[string]any{"op": "memory", "action": "add", "text": "The docs key is sk-abcdefghijklmnopqrstuvwxyz123456.", "folder": folder}); err == nil || !strings.Contains(err.Error(), "never keeps those") {
		t.Fatalf("a key was kept: %v", err)
	}
	got = op(map[string]any{"action": "set_settings", "value": map[string]any{"on": false, "auto": false}})
	if set := got["settings"].(map[string]any); set["on"] != false || set["auto"] != false {
		t.Fatalf("switches: %v", set)
	}
	if s, _ := config.Load(); s.MemoryOn() || s.MemoryAutoOn() {
		t.Fatal("not saved")
	}
	for _, n := range op(map[string]any{"action": "list", "scope": "user"})["notes"].([]any) {
		op(map[string]any{"action": "delete", "id": n.(map[string]any)["id"]})
	}
	if got = op(map[string]any{"action": "hosts"}); len(got["hosts"].([]any)) != 0 || got["counts"].(map[string]any)["yours"] != float64(0) {
		t.Fatalf("after deleting: %v", got)
	}
	if _, err := deskOp(t, map[string]any{"op": "memory", "action": "change", "id": "p:other-0a1b2c3d/20261201-000000", "text": "x", "folder": folder}); err == nil {
		t.Fatal("another project's note was changed from here")
	}
}

// engine_file memory opens the folder memory is kept in: Kyro Code's when
// Kyro Desktop shares it, else Kyro Desktop's own.
func TestDeskEngineFileMemoryShared(t *testing.T) {
	code, desk := t.TempDir(), t.TempDir()
	writeTestFile(t, filepath.Join(code, "settings.json"), "{}") // Kyro Code is on this computer
	t.Setenv("KYRO_HOME", code)
	t.Setenv("KYRO_DESKTOP_HOME", desk)
	was := product.Get()
	product.Set(product.KyroDesktop) // Kyro Desktop's own home, not the tests' (testHome)
	defer product.Set(was)
	open := func() string {
		t.Helper()
		out, err := deskOp(t, map[string]any{"op": "engine_file", "which": "memory", "folder": t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		return out["path"].(string)
	}
	if got := open(); got != filepath.Join(code, "memory") {
		t.Fatalf("shared: %s", got)
	}
	writeTestFile(t, filepath.Join(desk, "settings.json"), `{"share_with_kyro_code": false}`)
	if got := open(); got != filepath.Join(desk, "memory") {
		t.Fatalf("its own: %s", got)
	}
	// The Memory section says where, and whether it can share.
	out, err := deskOp(t, map[string]any{"op": "memory", "action": "get_settings", "folder": t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if set := out["settings"].(map[string]any); set["shared"] != false || set["sharedAvailable"] != true || set["where"] != filepath.Join(desk, "memory") {
		t.Fatalf("settings %v", set)
	}
}

// Check (doctor) in the window never starts an import's server while its
// programs are off in Kyro Desktop: named, it says why in the window's
// words; all, it is left off and not tried.
func TestDesktopCheckLeavesHeldServers(t *testing.T) {
	deskHome(t)
	marker := filepath.Join(t.TempDir(), "mcp-ran")
	src := markPlugin(t, marker)
	folder := t.TempDir()
	if out, err := kyroSkill(t, "add", src, "-y"); err != nil {
		t.Fatalf("add: %v\n%s", err, out)
	}
	_, err := deskTool(t, map[string]any{"op": "mcp", "action": "doctor", "name": "kmark", "folder": folder})
	if err == nil || !strings.Contains(err.Error(), "Turn on… in its row in Settings › Skills turns them on") || strings.Contains(err.Error(), "kyro skill") {
		t.Fatalf("named: %v", err)
	}
	r, err := deskTool(t, map[string]any{"op": "mcp", "action": "doctor", "folder": folder})
	if err != nil || !r.Done || len(r.Servers) != 1 || r.Servers[0].State != "off" {
		t.Fatalf("all: %+v %v", r, err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a server whose programs are off was started")
	}
}
