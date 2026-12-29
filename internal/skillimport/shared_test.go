package skillimport

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
)

// guardPlugin writes a Claude Code plugin with a hook and an MCP server.
func guardPlugin(t *testing.T, dir, hook string) string {
	t.Helper()
	writeAll(t, dir, map[string]string{
		".claude-plugin/plugin.json":  `{"name":"guard"}`,
		"hooks/hooks.json":            `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"` + hook + `"}]}]}}`,
		".mcp.json":                   `{"mcpServers":{"demo":{"command":"demo-server"}}}`,
		"skills/guard-guide/SKILL.md": skillMD("guard-guide", "How to use guard.", "Use it."),
	})
	return dir
}

// Two Kyro apps on one plugins folder (Kyro Desktop sharing Kyro Code's):
// each one's yes to an import's programs is its own, for what the import
// runs when it was given. The sharing app's switch never rewrites the
// folder owner's plugin.json; an update by either app that changes what
// runs takes the other's yes away too (its sessions leave the programs
// off until a new yes); an update that does not keeps both.
func TestProgramsYesIsEachAppsOwn(t *testing.T) {
	env := newEnv(t) // Kyro Code: its own folder
	desk := &config.Settings{}
	shared := New(Options{Settings: desk, UserDir: env.plugins(), Trusted: config.IsTrusted, Home: env.user, Shared: true})
	src := guardPlugin(t, filepath.Join(t.TempDir(), "guard"), "echo one")
	if _, err := shared.Add(context.Background(), Request{Source: src, Root: env.project, UserGave: true}, &asker{}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(env.plugins(), "guard")
	progs := filepath.FromSlash(ext.ProgramsFile)
	manifest := read(t, filepath.Join(dir, progs))
	if !strings.Contains(manifest, `"enabled": false`) {
		t.Fatalf("installed with its servers on in the shared folder:\n%s", manifest)
	}
	// Kyro Code says yes in its own folder; Kyro Desktop too, in its settings only.
	if err := env.e.SetPrograms("guard", true, YesAsker{}); err != nil {
		t.Fatal(err)
	}
	theirs := read(t, filepath.Join(dir, progs))
	if err := shared.SetPrograms("guard", true, YesAsker{}); err != nil {
		t.Fatal(err)
	}
	if err := shared.SetPrograms("guard", false, nil); err != nil {
		t.Fatal(err)
	}
	if now := read(t, filepath.Join(dir, progs)); now != theirs {
		t.Fatalf("Kyro Desktop's switch rewrote Kyro Code's programs file:\n%s", now)
	}
	if err := shared.SetPrograms("guard", true, YesAsker{}); err != nil {
		t.Fatal(err)
	}
	runs := func() string { r, _ := ReadRecord(dir); return r.Runs }
	if runs() == "" || !env.s.ProgramsOnFor("guard", runs()) || !desk.ProgramsOnFor("guard", runs()) {
		t.Fatalf("both said yes: %q %v %v", runs(), env.s.PluginProgramsRuns, desk.PluginProgramsRuns)
	}
	// A session of Kyro Desktop runs the server on its own yes, whatever
	// Kyro Code's plugin.json says.
	writeAll(t, dir, map[string]string{ext.ProgramsFile: strings.ReplaceAll(theirs, `"command": "demo-server"`, `"command": "demo-server", "enabled": false`)})
	var ps ext.Plugins
	ps.LoadWith(ext.LoadOptions{Shared: env.plugins(), UserDir: t.TempDir(), ProgramsFor: desk.ProgramsOnFor})
	if l := ps.List(); len(l) != 1 || l[0].ProgramsOff || !l[0].MCPServers["demo"].IsEnabled() {
		t.Fatalf("Kyro Desktop's session: %+v", l)
	}
	writeAll(t, dir, map[string]string{ext.ProgramsFile: theirs})

	// A change that does not touch what runs: both yeses hold.
	writeAll(t, src, map[string]string{"skills/guard-guide/SKILL.md": skillMD("guard-guide", "How to use guard, better.", "Use it.")})
	if _, err := env.e.Update(context.Background(), "guard", UpdateOptions{}, YesAsker{}); err != nil {
		t.Fatal(err)
	}
	if !env.s.ProgramsOnFor("guard", runs()) || !desk.ProgramsOnFor("guard", runs()) {
		t.Fatal("a skill's words took a yes away")
	}
	// A new hook, updated by Kyro Code: Kyro Desktop's yes was for the
	// old one.
	writeAll(t, src, map[string]string{"hooks/hooks.json": `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"echo two"}]}]}}`})
	if _, err := env.e.Update(context.Background(), "guard", UpdateOptions{}, YesAsker{}); err != nil {
		t.Fatal(err)
	}
	if env.s.ProgramsOn("guard") || desk.ProgramsOnFor("guard", runs()) {
		t.Fatalf("what runs changed and a yes stayed: code %v, desktop %v", env.s.ProgramsOn("guard"), desk.ProgramsOnFor("guard", runs()))
	}
	ps.LoadWith(ext.LoadOptions{Shared: env.plugins(), UserDir: t.TempDir(), ProgramsFor: desk.ProgramsOnFor})
	if l := ps.List(); len(l) != 1 || !l[0].ProgramsOff || len(ps.Hooks().Stop) != 0 {
		t.Fatalf("Kyro Desktop runs the new hook: %+v", l)
	}
}

// A pasted folder that is a git repository records the commit it is at,
// so its row and an update show a version; one that is not says what
// changed instead of "? → ?".
func TestFolderRepositoryRecordsItsCommit(t *testing.T) {
	env := newEnv(t)
	repo := gitRepo(t, map[string]string{"kd-skills/SKILL.md": skillMD("kd-skills", "Skills.", "Body.")})
	head := run(t, repo, "rev-parse", "HEAD")
	res, err := env.add(Request{Source: repo, Yes: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	rec, _ := ReadRecord(res.Dir)
	if rec.Kind != "folder" || rec.Commit != head {
		t.Fatalf("record %+v, HEAD %s", rec, head)
	}
	write(t, filepath.Join(repo, "kd-skills", "SKILL.md"), skillMD("kd-skills", "Skills, changed.", "Body 2."))
	next := commitAll(t, repo, "change")
	env.out = nil
	if _, err := env.e.Update(context.Background(), res.Bundle, UpdateOptions{}, YesAsker{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(env.said(), head[:7]+" → "+next[:7]) {
		t.Fatalf("said %s", env.said())
	}
	plain := filepath.Join(t.TempDir(), "plain-sk")
	write(t, filepath.Join(plain, "SKILL.md"), skillMD("plain-sk", "Plain.", "Body."))
	if _, err := env.add(Request{Source: plain, Yes: true}, nil); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(plain, "SKILL.md"), skillMD("plain-sk", "Plain, changed.", "Body."))
	env.out = nil
	if _, err := env.e.Update(context.Background(), "plain-sk", UpdateOptions{}, YesAsker{}); err != nil {
		t.Fatal(err)
	}
	if s := env.said(); strings.Contains(s, "?") || !strings.Contains(s, "1 file changed") {
		t.Fatalf("said %s", s)
	}
	if _, err := os.Stat(filepath.Join(plain, ".git")); err == nil {
		t.Fatal("a folder became a repository")
	}
}

// Installed into the folder both apps share, the question says both apps
// get it.
func TestSharedInstallSaysBothApps(t *testing.T) {
	env := newEnv(t)
	shared := New(Options{Settings: &config.Settings{}, UserDir: env.plugins(), Trusted: config.IsTrusted, Home: env.user, Shared: true})
	src := filepath.Join(t.TempDir(), "pdf")
	writeAll(t, src, map[string]string{"SKILL.md": skillMD("pdf", "PDFs.", "x")})
	a := &asker{}
	if _, err := shared.Add(context.Background(), Request{Source: src, Root: env.project, UserGave: true}, a); err != nil {
		t.Fatal(err)
	}
	if len(a.details) == 0 || !strings.Contains(a.details[0], "(yours, every project, in both Kyro apps)") {
		t.Fatalf("question: %v", a.details)
	}
}
