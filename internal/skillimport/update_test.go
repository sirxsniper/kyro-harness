package skillimport

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
)

// installed installs the repository's skills/pdf and returns the bundle's
// folder.
func installed(t *testing.T, env *testEnv, repo string, r Request) string {
	t.Helper()
	if r.Source == "" {
		r.Source = "git:" + repo
	}
	r.Yes = true
	res, err := env.add(r, nil)
	if err != nil {
		t.Fatalf("%v\n%s", err, env.said())
	}
	return res.Dir
}

func TestUpdateShowsDiffAndAsks(t *testing.T) {
	env := newEnv(t)
	repo := gitRepo(t, map[string]string{"SKILL.md": skillMD("pdf", "PDFs.", "old body"), "scripts/a.py": "a\n"})
	dir := installed(t, env, repo, Request{})
	ctx := context.Background()
	if res, err := env.e.Update(ctx, "pdf", UpdateOptions{}, &asker{}); err != nil || len(res) != 1 || !res[0].Already {
		t.Fatalf("up to date: %+v %v", res, err)
	}
	write(t, filepath.Join(repo, "SKILL.md"), skillMD("pdf", "PDFs, better.", "new body"))
	write(t, filepath.Join(repo, "scripts", "b.py"), "b\n")
	next := commitAll(t, repo, "better")
	a := &asker{choose: []int{0}}
	res, err := env.e.Update(ctx, "pdf", UpdateOptions{}, a)
	if err != nil || len(res) != 1 {
		t.Fatalf("%+v %v\n%s", res, err, env.said())
	}
	if a.asked != 1 || strings.Join(a.options[0], "|") != "Update|No" {
		t.Fatalf("one question: %v", a.options)
	}
	for _, want := range []string{"changed  skills/pdf/SKILL.md", "added    skills/pdf/scripts/b.py", "description: PDFs, better."} {
		if !strings.Contains(a.details[0], want) {
			t.Errorf("the question lacks %q:\n%s", want, a.details[0])
		}
	}
	if !strings.Contains(read(t, filepath.Join(dir, "skills", "pdf", "SKILL.md")), "new body") {
		t.Fatal("not updated")
	}
	if !strings.Contains(read(t, filepath.Join(env.plugins(), PrevDir, "pdf", "skills", "pdf", "SKILL.md")), "old body") {
		t.Fatal("the version before is in .prev")
	}
	rec, _ := ReadRecord(dir)
	if rec.Commit != next || rec.Updated == "" || rec.Added == "" {
		t.Fatalf("record: %+v", rec)
	}
	// Check only lists.
	write(t, filepath.Join(repo, "SKILL.md"), skillMD("pdf", "PDFs, best.", "newest"))
	commitAll(t, repo, "best")
	a = &asker{}
	if _, err := env.e.Update(ctx, "pdf", UpdateOptions{Check: true}, a); err != nil || a.asked != 0 || strings.Contains(read(t, filepath.Join(dir, "skills", "pdf", "SKILL.md")), "newest") {
		t.Fatalf("check: %v %d", err, a.asked)
	}
	if _, err := env.e.Update(ctx, "pdf", UpdateOptions{}, &asker{choose: []int{1}}); !errors.Is(err, ErrDeclined) {
		t.Fatalf("no: %v", err)
	}
}

// A pinned commit stays pinned; --ref follows a branch.
func TestUpdatePinnedRef(t *testing.T) {
	env := newEnv(t)
	repo := gitRepo(t, map[string]string{"SKILL.md": skillMD("pdf", "PDFs.", "first")})
	first := run(t, repo, "rev-parse", "HEAD")
	write(t, filepath.Join(repo, "SKILL.md"), skillMD("pdf", "PDFs.", "second"))
	commitAll(t, repo, "second")
	dir := installed(t, env, repo, Request{Ref: first})
	if !strings.Contains(read(t, filepath.Join(dir, "skills", "pdf", "SKILL.md")), "first") {
		t.Fatal("installed at the pin")
	}
	ctx := context.Background()
	res, err := env.e.Update(ctx, "pdf", UpdateOptions{}, &asker{})
	if err != nil || len(res) != 1 || !res[0].Already || !strings.Contains(env.said(), "pinned to "+first[:7]+": nothing to update; kyro skill update pdf --ref main follows main") {
		t.Fatalf("%+v %v\n%s", res, err, env.said())
	}
	if _, err := env.e.Update(ctx, "pdf", UpdateOptions{Ref: "main", Yes: true}, nil); err != nil {
		t.Fatal(err)
	}
	rec, _ := ReadRecord(dir)
	if rec.Ref != "main" || !strings.Contains(read(t, filepath.Join(dir, "skills", "pdf", "SKILL.md")), "second") {
		t.Fatalf("record %+v", rec)
	}
}

// Files changed here since the install are no refusal: the one question
// names them; "Keep my version" leaves them, "Update" keeps them in .prev.
func TestUpdateOverLocalEditsAsks(t *testing.T) {
	env := newEnv(t)
	repo := gitRepo(t, map[string]string{"SKILL.md": skillMD("pdf", "PDFs.", "upstream 1")})
	dir := installed(t, env, repo, Request{})
	mine := filepath.Join(dir, "skills", "pdf", "SKILL.md")
	write(t, mine, skillMD("pdf", "PDFs.", "my own words"))
	write(t, filepath.Join(repo, "SKILL.md"), skillMD("pdf", "PDFs.", "upstream 2"))
	commitAll(t, repo, "2")
	ctx := context.Background()
	a := &asker{choose: []int{1}}
	if _, err := env.e.Update(ctx, "pdf", UpdateOptions{}, a); err != nil {
		t.Fatal(err)
	}
	if strings.Join(a.options[0], "|") != "Update (your changed files are kept in .prev/pdf)|Keep my version|No" || !strings.Contains(a.details[0], "pdf was changed here since it was installed (skills/pdf/SKILL.md). Updating keeps your version in .prev/pdf.") {
		t.Fatalf("question: %v\n%s", a.options, a.details)
	}
	if !strings.Contains(read(t, mine), "my own words") {
		t.Fatal("kept mine")
	}
	if _, err := env.e.Update(ctx, "pdf", UpdateOptions{}, &asker{choose: []int{0}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(t, mine), "upstream 2") || !strings.Contains(read(t, filepath.Join(env.plugins(), PrevDir, "pdf", "skills", "pdf", "SKILL.md")), "my own words") {
		t.Fatal("updated, mine in .prev")
	}
}

// kyro skill update with no name asks once for every import that changed.
func TestUpdateAllOneQuestion(t *testing.T) {
	env := newEnv(t)
	r1 := gitRepo(t, map[string]string{"SKILL.md": skillMD("one", "One.", "1")})
	r2 := gitRepo(t, map[string]string{"SKILL.md": skillMD("two", "Two.", "1")})
	r3 := gitRepo(t, map[string]string{"SKILL.md": skillMD("three", "Three.", "1")})
	for _, r := range []string{r1, r2, r3} {
		installed(t, env, r, Request{})
	}
	for _, r := range []string{r1, r2} {
		write(t, filepath.Join(r, "SKILL.md"), strings.Replace(read(t, filepath.Join(r, "SKILL.md")), "\n1\n", "\n2\n", 1))
		commitAll(t, r, "2")
	}
	a := &asker{choose: []int{0}}
	res, err := env.e.Update(context.Background(), "", UpdateOptions{}, a)
	if err != nil || a.asked != 1 || !strings.Contains(a.titles[0], "2 imports have updates.") || a.options[0][0] != "Update all 2" {
		t.Fatalf("%v asked=%d %v", err, a.asked, a.titles)
	}
	updated := 0
	for _, r := range res {
		if !r.Already {
			updated++
		}
	}
	if updated != 2 {
		t.Fatalf("results: %+v", res)
	}
}

func TestRollback(t *testing.T) {
	env := newEnv(t)
	repo := gitRepo(t, map[string]string{"SKILL.md": skillMD("pdf", "PDFs.", "v1")})
	dir := installed(t, env, repo, Request{})
	if err := env.e.Rollback("pdf", false, "", nil); err == nil {
		t.Fatal("nothing to go back to yet")
	}
	write(t, filepath.Join(repo, "SKILL.md"), skillMD("pdf", "PDFs.", "v2"))
	commitAll(t, repo, "v2")
	if _, err := env.e.Update(context.Background(), "pdf", UpdateOptions{Yes: true}, nil); err != nil {
		t.Fatal(err)
	}
	a := &asker{}
	if err := env.e.Rollback("pdf", false, "", a); err != nil || a.asked != 1 {
		t.Fatalf("%v %d", err, a.asked)
	}
	if !strings.Contains(read(t, filepath.Join(dir, "skills", "pdf", "SKILL.md")), "v1") || !strings.Contains(read(t, filepath.Join(env.plugins(), PrevDir, "pdf", "skills", "pdf", "SKILL.md")), "v2") {
		t.Fatal("swapped")
	}
}

func TestRemoveOneSkillOfBundle(t *testing.T) {
	env := newEnv(t)
	repo := gitRepo(t, map[string]string{"skills/a/SKILL.md": skillMD("a", "A.", "x"), "skills/b/SKILL.md": skillMD("b", "B.", "x")})
	dir := installed(t, env, repo, Request{All: true})
	env.s.SetSkillEnabled("a", false)
	env.s.SetPluginEnabled("repo", false)
	env.s.Save()
	a := &asker{choose: []int{0}}
	if err := env.e.Remove("a", false, "", a); err != nil {
		t.Fatal(err)
	}
	if strings.Join(a.options[0], "|") != "Remove only a|Remove the whole bundle repo|No" {
		t.Fatalf("question: %v", a.options)
	}
	if exists(filepath.Join(dir, "skills", "a")) || !exists(filepath.Join(dir, "skills", "b")) {
		t.Fatal("only a goes")
	}
	if rec, _ := ReadRecord(dir); strings.Join(rec.Picked, ",") != "b" {
		t.Fatalf("picked: %v", rec.Picked)
	}
	if fresh, _ := config.Load(); fresh.SkillDisabled("a") {
		t.Fatal("its name leaves skills_disabled")
	}
	// b is the only one now: the bundle goes, and its names leave the settings.
	if err := env.e.Remove("b", false, "", &asker{}); err != nil {
		t.Fatal(err)
	}
	if exists(dir) {
		t.Fatal("the bundle goes with its last skill")
	}
	if fresh, _ := config.Load(); fresh.PluginDisabled("repo") {
		t.Fatal("its name leaves plugins_disabled")
	}
	if err := env.e.Remove("nothing", false, "", nil); err == nil || !strings.Contains(err.Error(), "no skill or import called nothing") {
		t.Fatalf("%v", err)
	}
}

// On Windows a bundle with a file held open cannot be replaced: E21, and
// nothing changes.
func TestWindowsRenameInUse(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows only")
	}
	env := newEnv(t)
	old := renameDelay
	renameDelay = 50 * time.Millisecond
	defer func() { renameDelay = old }()
	repo := gitRepo(t, map[string]string{"SKILL.md": skillMD("pdf", "PDFs.", "v1"), "scripts/server.py": "x\n"})
	dir := installed(t, env, repo, Request{})
	write(t, filepath.Join(repo, "SKILL.md"), skillMD("pdf", "PDFs.", "v2"))
	commitAll(t, repo, "v2")
	f, err := os.Open(filepath.Join(dir, "skills", "pdf", "scripts", "server.py"))
	if err != nil {
		t.Fatal(err)
	}
	_, err = env.e.Update(context.Background(), "pdf", UpdateOptions{Yes: true}, nil)
	f.Close()
	if Code(err) != "E21" {
		t.Fatalf("%v", err)
	}
	if !strings.Contains(read(t, filepath.Join(dir, "skills", "pdf", "SKILL.md")), "v1") {
		t.Fatal("nothing changed")
	}
	if len(leftovers(env.plugins())) != 0 {
		t.Fatalf("left: %v", leftovers(env.plugins()))
	}
}

// A marketplace's plugins checked for updates right after their install
// have none: one a marketplace folder here lists is fetched again as its
// own folder (its record's path), never the whole marketplace, and one
// from another repository (git-subdir) keeps the plugin's own description
// at install as an update reads it. A real change still updates, into the
// plugin's folder, and the record keeps its path.
func TestMarketplacePluginsUpToDate(t *testing.T) {
	env := newEnv(t)
	upstream := gitRepo(t, map[string]string{
		"plugins/up/.claude-plugin/plugin.json": `{"name":"up","description":"The plugin's own words"}`,
		"plugins/up/skills/up-skill/SKILL.md":   skillMD("up-skill", "Up.", "x"),
	})
	mkt := gitRepo(t, map[string]string{
		".claude-plugin/marketplace.json": `{"name":"mk","owner":{"name":"o"},"plugins":[` +
			`{"name":"p1","source":"./plugins/p1","description":"Marketplace words for p1"},` +
			`{"name":"up","description":"Marketplace words for up","source":{"source":"git-subdir","url":"` + filepath.ToSlash(upstream) + `","path":"plugins/up"}}]}`,
		"plugins/p1/.claude-plugin/plugin.json": `{"name":"p1","description":"P1's own words"}`,
		"plugins/p1/skills/s1/SKILL.md":         skillMD("s1", "S1.", "x"),
	})
	if _, err := env.add(Request{Source: mkt, Yes: true, All: true}, nil); err != nil {
		t.Fatalf("%v\n%s", err, env.said())
	}
	if p, _ := ext.ReadPlugin(filepath.Join(env.plugins(), "up")); p.Description != "The plugin's own words" {
		t.Fatalf("up's description: %q", p.Description)
	}
	env.out = nil
	res, err := env.e.Update(context.Background(), "", UpdateOptions{Check: true}, YesAsker{})
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range res {
		if !r.Already {
			t.Errorf("%s has an update right after its install:\n%s", r.Bundle, env.said())
		}
	}
	write(t, filepath.Join(mkt, "plugins", "p1", "skills", "s1", "SKILL.md"), skillMD("s1", "S1, better.", "x"))
	commitAll(t, mkt, "better")
	if _, err := env.e.Update(context.Background(), "p1", UpdateOptions{Yes: true}, YesAsker{}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(env.plugins(), "p1")
	if !strings.Contains(read(t, filepath.Join(dir, "skills", "s1", "SKILL.md")), "S1, better.") || exists(filepath.Join(dir, "plugins")) || exists(filepath.Join(dir, ".claude-plugin", "marketplace.json")) {
		t.Fatalf("updated into the wrong folder: %v", leftovers(dir))
	}
	if rec, _ := ReadRecord(dir); rec.Path != "plugins/p1" {
		t.Fatalf("the record lost its path: %+v", rec)
	}
}
