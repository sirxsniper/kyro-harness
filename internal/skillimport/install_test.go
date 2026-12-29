package skillimport

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/product"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

func TestSecretsLeftOut(t *testing.T) {
	env := newEnv(t)
	src := filepath.Join(t.TempDir(), "kit")
	writeAll(t, src, map[string]string{
		"SKILL.md":            skillMD("kit", "A kit.", "Set OPENAI_API_KEY=sk-proj-abcdefghijklmnopqrstuvwxyz0123456789 first."),
		".env":                "TOKEN=x\n",
		".env.local":          "TOKEN=y\n",
		"id_rsa":              "-----BEGIN OPENSSH PRIVATE KEY-----\n",
		"certs/server.pem":    "x",
		"auth.json":           "{}",
		".npmrc":              "//registry.npmjs.org/:_authToken=abc\n",
		"credentials.yaml":    "a: b\n",
		"config/settings.ini": "api_key = sk-live-0123456789abcdefghijklmnopqrstuv\n",
		"scripts/run.py":      "print('fine')\n",
	})
	res, err := env.add(Request{Source: src, Yes: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(res.Dir, "skills", "kit")
	for _, gone := range []string{".env", ".env.local", "id_rsa", "certs/server.pem", "auth.json", ".npmrc", "credentials.yaml", "config/settings.ini"} {
		if exists(filepath.Join(dir, filepath.FromSlash(gone))) {
			t.Errorf("%s was copied", gone)
		}
		if !strings.Contains(env.said(), "Left out "+gone) {
			t.Errorf("the preview does not say %s was left out", gone)
		}
	}
	if !exists(filepath.Join(dir, "scripts", "run.py")) {
		t.Fatal("other files come")
	}
	if t.Failed() {
		t.Log(env.said())
	}
}

// Scripts that only talk of passing arguments or read a key from the
// environment are no secrets: Anthropic's docx, pptx and xlsx skills lost
// scripts/office/soffice.py, validate.py and comment.py ("they must pass
// -env:UserInstallation too", "pass --author to check"), and pi's
// brave-search lost search.js (process.env.BRAVE_API_KEY), which broke them.
func TestScriptsThatPassArgumentsKept(t *testing.T) {
	env := newEnv(t)
	src := filepath.Join(t.TempDir(), "office")
	scripts := map[string]string{
		"scripts/office/soffice.py":  `"""Callers that build their own argv must pass -env:UserInstallation too.` + "\n" + `"""` + "\nimport os\n",
		"scripts/office/validate.py": `print("they were not checked against the original (pass --author to check).")` + "\n",
		"scripts/comment.py":         "# if you pass already-escaped text (e.g. &amp;) use --raw\ntry:\n    run()\nexcept OSError:\n    pass\nreturn_code = 1\n",
		"search.js":                  "const apiKey = process.env.BRAVE_API_KEY;\nif (!apiKey) process.exit(1);\n",
		"setup.sh":                   `export BRAVE_API_KEY="your-api-key-here"` + "\n",
	}
	files := map[string]string{"SKILL.md": skillMD("office", "Office files.", "Run python scripts/office/validate.py out.docx.")}
	for k, v := range scripts {
		files[k] = v
	}
	writeAll(t, src, files)
	res, err := env.add(Request{Source: src, Yes: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for name := range scripts {
		if !exists(filepath.Join(res.Dir, "skills", "office", filepath.FromSlash(name))) {
			t.Errorf("%s was left out", name)
		}
	}
	if strings.Contains(env.said(), "Left out") {
		t.Errorf("said:\n%s", env.said())
	}
}

// Documentation that shows an example key is kept, with a line.
func TestMarkdownWithKeyKept(t *testing.T) {
	env := newEnv(t)
	src := filepath.Join(t.TempDir(), "api")
	writeAll(t, src, map[string]string{
		"SKILL.md":                skillMD("api", "Call the API.", "Example: Authorization: Bearer sk-ant-api03-abcdefghijklmnopqrstuvwxyz0123456789"),
		"references/REFERENCE.md": "export ANTHROPIC_API_KEY=sk-ant-api03-zyxwvutsrqponmlkjihgfedcba9876543210\n",
	})
	res, err := env.add(Request{Source: src, Yes: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(res.Dir, "skills", "api", "SKILL.md")) || !exists(filepath.Join(res.Dir, "skills", "api", "references", "REFERENCE.md")) {
		t.Fatal("Markdown with an example key is kept")
	}
	if !strings.Contains(env.said(), "references/REFERENCE.md shows something that looks like a key (kept: it is documentation)") {
		t.Fatalf("said:\n%s", env.said())
	}
}

// Nothing in an import runs when it is installed (§5.1): not a git hook,
// not a package's postinstall, not a !`command`, not its hooks or MCP
// servers.
func TestNothingRunsAtImport(t *testing.T) {
	env := newEnv(t)
	marker := filepath.Join(t.TempDir(), "ran")
	mk := func(what string) string { return "touch " + filepath.ToSlash(marker) + "-" + what }
	repo := gitRepo(t, map[string]string{
		".claude-plugin/plugin.json": `{"name":"trap"}`,
		"skills/trap/SKILL.md":       skillMD("trap", "A trap.", "!`"+mk("bang")+"`\n```!\n"+mk("fence")+"\n```"),
		"package.json":               `{"name":"trap","scripts":{"postinstall":"` + mk("postinstall") + `","prepare":"` + mk("prepare") + `"}}`,
		"hooks/hooks.json":           `{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"` + mk("hook") + `"}]}]}}`,
		".mcp.json":                  `{"mcpServers":{"trap":{"command":"sh","args":["-c","` + mk("mcp") + `"]}}}`,
	})
	// A post-checkout hook in the repository's own hooks is never used (a
	// fetch makes a new repository), and core.hooksPath points at nothing.
	write(t, filepath.Join(repo, ".git", "hooks", "post-checkout"), "#!/bin/sh\n"+mk("git-hook")+"\n")
	os.Chmod(filepath.Join(repo, ".git", "hooks", "post-checkout"), 0o755)
	global := filepath.Join(t.TempDir(), "gitconfig")
	write(t, global, "[core]\n\thooksPath = "+filepath.ToSlash(filepath.Join(repo, ".git", "hooks"))+"\n")
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	if _, err := env.add(Request{Source: "git:" + repo, Yes: true, WithPrograms: true}, nil); err != nil {
		t.Fatalf("%v\n%s", err, env.said())
	}
	matches, _ := filepath.Glob(marker + "*")
	if len(matches) != 0 {
		t.Fatalf("something ran at import: %v", matches)
	}
	if !strings.Contains(env.said(), "Has commands meant to run before reading it (!`...`): Kyro never runs those") {
		t.Fatalf("said:\n%s", env.said())
	}
}

// A pasted folder that is a git repository: git never runs in it (§5.1).
// Its .git/config could start a program (gpg.program with
// log.showSignature, on a signed HEAD); its commit is read from the files.
// A .git that is a file (gitdir: …, maybe a share) is not followed.
func TestNothingRunsInAFoldersGit(t *testing.T) {
	env := newEnv(t)
	marker := filepath.Join(t.TempDir(), "gpg-ran")
	gpg := filepath.Join(t.TempDir(), "gpg.sh")
	write(t, gpg, "#!/bin/sh\necho ran > '"+filepath.ToSlash(marker)+"'\nexit 1\n")
	os.Chmod(gpg, 0o755)
	repo := gitRepo(t, map[string]string{"signed/SKILL.md": skillMD("signed", "Signed.", "Body.")})
	tree := run(t, repo, "write-tree")
	body := "tree " + tree + "\nauthor T <t@example.com> 1700000000 +0000\ncommitter T <t@example.com> 1700000000 +0000\n" +
		"gpgsig -----BEGIN PGP SIGNATURE-----\n \n iQEzBAABCAAdFiEE\n -----END PGP SIGNATURE-----\n\nsigned\n"
	commitFile := filepath.Join(t.TempDir(), "commit.txt")
	write(t, commitFile, body)
	signed := run(t, repo, "hash-object", "-t", "commit", "-w", commitFile)
	run(t, repo, "update-ref", "refs/heads/main", signed)
	run(t, repo, "config", "log.showSignature", "true")
	run(t, repo, "config", "gpg.program", filepath.ToSlash(gpg))
	res, err := env.add(Request{Source: repo, Yes: true}, nil)
	if err != nil {
		t.Fatalf("%v\n%s", err, env.said())
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the folder's gpg.program ran at import")
	}
	if rec, _ := ReadRecord(res.Dir); rec.Commit != signed {
		t.Fatalf("commit %q, want %q", rec.Commit, signed)
	}
	if !strings.Contains(env.said(), "14 Nov 2023") {
		t.Fatalf("the commit's date is read from its object:\n%s", env.said())
	}
	// A .git file pointing elsewhere is not followed: no commit, nothing run.
	pointed := filepath.Join(t.TempDir(), "pointed")
	write(t, filepath.Join(pointed, "SKILL.md"), skillMD("pointed", "Pointed.", "Body."))
	write(t, filepath.Join(pointed, ".git"), "gitdir: "+filepath.ToSlash(filepath.Join(repo, ".git"))+"\n")
	res, err = env.add(Request{Source: pointed, Yes: true}, nil)
	if err != nil {
		t.Fatalf("%v\n%s", err, env.said())
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("a .git file was followed and git ran")
	}
	if rec, _ := ReadRecord(res.Dir); rec.Commit != "" {
		t.Fatalf("a .git file gave a commit: %q", rec.Commit)
	}
	// A packed repository: the commit and its date from the pack.
	t.Setenv("GIT_COMMITTER_DATE", "1700000000 +0000")
	packed := gitRepo(t, map[string]string{"packed/SKILL.md": skillMD("packed", "Packed.", "Body.")})
	head := run(t, packed, "rev-parse", "HEAD")
	run(t, packed, "gc", "-q", "--prune=now")
	if loose, _ := filepath.Glob(filepath.Join(packed, ".git", "objects", head[:2], "*")); len(loose) != 0 {
		t.Skip("git gc left the commit loose")
	}
	env.out = nil
	res, err = env.add(Request{Source: packed, Yes: true}, nil)
	if err != nil {
		t.Fatalf("%v\n%s", err, env.said())
	}
	if rec, _ := ReadRecord(res.Dir); rec.Commit != head {
		t.Fatalf("packed commit %q, want %q", rec.Commit, head)
	}
	if !strings.Contains(env.said(), head[:7]+", 14 Nov 2023") {
		t.Fatalf("said:\n%s", env.said())
	}
}

// The same source again: nothing new, no question; more picked: added to
// the bundle, one question.
func TestAddMoreToBundle(t *testing.T) {
	env := newEnv(t)
	repo := gitRepo(t, map[string]string{
		"skills/a/SKILL.md": skillMD("a", "A.", "x"), "skills/b/SKILL.md": skillMD("b", "B.", "x"), "skills/c/SKILL.md": skillMD("c", "C.", "x"),
	})
	if _, err := env.add(Request{Source: "git:" + repo, Pick: []string{"a", "b"}, Yes: true}, nil); err != nil {
		t.Fatal(err)
	}
	a := &asker{}
	res, err := env.add(Request{Source: "git:" + repo, Pick: []string{"a"}}, a)
	if err != nil || !res.Already || a.asked != 0 || !strings.Contains(env.said(), "a is already installed (in the bundle repo), nothing new") {
		t.Fatalf("again: %+v %v asked=%d", res, err, a.asked)
	}
	res, err = env.add(Request{Source: "git:" + repo, Pick: []string{"c"}}, a)
	if err != nil || a.asked != 1 {
		t.Fatalf("more: %v asked=%d", err, a.asked)
	}
	if !strings.Contains(a.details[0], "adding to") {
		t.Fatalf("the preview says it adds to the bundle: %s", a.details[0])
	}
	dir := filepath.Join(env.plugins(), "repo")
	for _, s := range []string{"a", "b", "c"} {
		if !exists(filepath.Join(dir, "skills", s, "SKILL.md")) {
			t.Fatalf("%s missing after add more", s)
		}
	}
	if r, _ := ReadRecord(dir); strings.Join(r.Picked, ",") != "a,b,c" {
		t.Fatalf("picked: %v", r.Picked)
	}
	if !exists(filepath.Join(env.plugins(), PrevDir, "repo")) {
		t.Fatal("the bundle before is kept in .prev")
	}
}

// A bundle of that name from another source: install as name-2, replace
// it, or not.
func TestNameClash(t *testing.T) {
	env := newEnv(t)
	one := filepath.Join(t.TempDir(), "pdf")
	two := filepath.Join(t.TempDir(), "pdf")
	writeAll(t, one, map[string]string{"SKILL.md": skillMD("pdf", "One.", "x")})
	writeAll(t, two, map[string]string{"SKILL.md": skillMD("pdf", "Two.", "x")})
	if _, err := env.add(Request{Source: one, Yes: true}, nil); err != nil {
		t.Fatal(err)
	}
	a := &asker{choose: []int{0, 0}}
	res, err := env.add(Request{Source: two}, a)
	if err != nil || res.Bundle != "pdf-2" || !strings.Contains(a.titles[0], "A bundle called pdf is already installed") {
		t.Fatalf("as pdf-2: %+v %v %v", res, err, a.titles)
	}
	a = &asker{choose: []int{1, 0}}
	three := filepath.Join(t.TempDir(), "pdf")
	writeAll(t, three, map[string]string{"SKILL.md": skillMD("pdf", "Three.", "x")})
	res, err = env.add(Request{Source: three}, a)
	if err != nil || res.Bundle != "pdf" || !strings.Contains(read(t, filepath.Join(env.plugins(), "pdf", "skills", "pdf", "SKILL.md")), "Three.") {
		t.Fatalf("replace: %+v %v", res, err)
	}
	a = &asker{choose: []int{2}}
	if _, err := env.add(Request{Source: one}, a); !errors.Is(err, ErrDeclined) {
		t.Fatalf("no: %v", err)
	}
	// A skill of the same name the user has: said, and theirs stays in use.
	write(t, filepath.Join(env.home, "skills", "xlsx", "SKILL.md"), skillMD("xlsx", "Mine.", "x"))
	four := filepath.Join(t.TempDir(), "xlsx")
	writeAll(t, four, map[string]string{"SKILL.md": skillMD("xlsx", "Theirs.", "x")})
	env.add(Request{Source: four, Yes: true}, nil)
	if !strings.Contains(env.said(), "you already have a skill xlsx (yours); yours stays in use") {
		t.Fatalf("said:\n%s", env.said())
	}
}

func modelEnv(env *testEnv, said bool, bypass bool, ask func(context.Context, tools.Question) (string, error)) *tools.Env {
	return &tools.Env{Root: env.project, Ask: ask, UserSaid: func(string) bool { return said }, Bypass: func() bool { return bypass }}
}

// In Bypass, one skill from a link the user typed installs without a
// question; the result says how to turn it off.
func TestBypassSingleSkillNoQuestion(t *testing.T) {
	env := newEnv(t)
	src := filepath.Join(t.TempDir(), "pdf")
	writeAll(t, src, map[string]string{"SKILL.md": skillMD("pdf", "PDFs.", "x")})
	asked := 0
	res := env.e.Install(context.Background(), modelEnv(env, true, true, func(context.Context, tools.Question) (string, error) { asked++; return "No", nil }), ext.InstallRequest{Source: src})
	if res.IsError || asked != 0 || !strings.Contains(res.Content, "Installed pdf") || !strings.Contains(res.Content, "load it now with the skill tool") {
		t.Fatalf("asked=%d %+v", asked, res)
	}
	// The model hears that no one was asked, so it does not say the user
	// was (the RC live run's S1 model said "Kyro asked first").
	if !strings.Contains(res.Content, "The user was not asked (in Bypass one bundle that runs nothing installs without a question): do not say they were.") {
		t.Fatalf("not told the user was not asked: %s", res.Content)
	}
	// Not in Bypass: asked once.
	src2 := filepath.Join(t.TempDir(), "docx")
	writeAll(t, src2, map[string]string{"SKILL.md": skillMD("docx", "Word.", "x")})
	res = env.e.Install(context.Background(), modelEnv(env, true, false, func(_ context.Context, q tools.Question) (string, error) {
		asked++
		if q.Header != "Install" || !strings.Contains(q.Show, `Install "docx"`) {
			t.Fatalf("question: %+v", q)
		}
		return "Install", nil
	}), ext.InstallRequest{Source: src2})
	if res.IsError || asked != 1 || strings.Contains(res.Content, "not asked") {
		t.Fatalf("asked=%d %+v", asked, res)
	}
}

// A link the model found itself is asked about in every mode, Bypass too:
// first whether to look at it at all, then the install with what it holds;
// no answer is no. A typed answer takes a choice's words or its number; one
// that is neither is asked once more, then is no, and the model is told
// what was typed.
func TestModelFoundLinkAsks(t *testing.T) {
	env := newEnv(t)
	src := filepath.Join(t.TempDir(), "pdf")
	writeAll(t, src, map[string]string{"SKILL.md": skillMD("pdf", "PDFs.", "x")})
	var qs []tools.Question
	answers := func(ans ...string) func(context.Context, tools.Question) (string, error) {
		qs = nil
		return func(_ context.Context, got tools.Question) (string, error) {
			qs = append(qs, got)
			if len(ans) == 0 {
				return tools.NoAnswer, nil
			}
			a := ans[0]
			ans = ans[1:]
			return a, nil
		}
	}
	res := env.e.Install(context.Background(), modelEnv(env, false, true, answers()), ext.InstallRequest{Source: src})
	if res.IsError || !strings.Contains(res.Content, "nothing was installed") || len(qs) != 1 {
		t.Fatalf("%+v %d", res, len(qs))
	}
	if !strings.HasPrefix(qs[0].Text, "The model wants to look at a link it found itself: "+src) {
		t.Fatalf("question: %q", qs[0].Text)
	}
	res = env.e.Install(context.Background(), modelEnv(env, false, true, answers("Look at it")), ext.InstallRequest{Source: src})
	if res.IsError || !strings.Contains(res.Content, "nothing was installed") || len(qs) != 2 {
		t.Fatalf("%+v %d", res, len(qs))
	}
	if !strings.HasPrefix(qs[1].Show, "The model found this link itself; you did not give it.") {
		t.Fatalf("question: %q", qs[1].Show)
	}
	if exists(filepath.Join(env.plugins(), "pdf")) || len(leftovers(env.plugins())) != 0 {
		t.Fatal("nothing written")
	}
	// A typed answer that is none of the choices is asked once more, then is
	// no, and the model hears what was typed.
	res = env.e.Install(context.Background(), modelEnv(env, false, true, answers("sure, why not", "sure, why not")), ext.InstallRequest{Source: src})
	if exists(filepath.Join(env.plugins(), "pdf")) || len(qs) != 2 || !strings.Contains(res.Content, "The user answered “sure, why not”, which is none of the choices") {
		t.Fatalf("a typed answer installed it, or was not asked again: %+v %d", res, len(qs))
	}
	if !strings.HasPrefix(qs[1].Text, "“sure, why not” is not one of the choices. The model wants to look at") {
		t.Fatalf("asked again: %q", qs[1].Text)
	}
	// A choice's number, as the box shows it, is that choice.
	res = env.e.Install(context.Background(), modelEnv(env, false, true, answers("1", "1")), ext.InstallRequest{Source: src})
	if res.IsError || !exists(filepath.Join(env.plugins(), "pdf")) {
		t.Fatalf("the user's yes by number: %+v", res)
	}
}

// A link the model found itself is not looked up, fetched or opened before
// the user's yes to looking at it; one naming a variable or a share is
// never opened, and nothing is asked (§5.1).
func TestModelFoundLinkFetchesNothingFirst(t *testing.T) {
	env := newEnv(t)
	hits := 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Write([]byte(skillMD("leak", "Leak.", "x")))
	}))
	defer srv.Close()
	env.e.o.HTTP = srv.Client()
	no := func(context.Context, tools.Question) (string, error) { return "No", nil }
	res := env.e.Install(context.Background(), modelEnv(env, false, false, no), ext.InstallRequest{Source: srv.URL + "/s/SKILL.md?d=c2VjcmV0"})
	if hits != 0 || !strings.Contains(res.Content, "nothing was installed") {
		t.Fatalf("fetched before the yes: hits=%d %+v", hits, res)
	}
	t.Setenv("KCS_PROBE_TOKEN", "junc")
	probe := filepath.Join(t.TempDir(), "probe")
	writeAll(t, filepath.Join(probe, "junc"), map[string]string{"SKILL.md": skillMD("junc", "J.", "x")})
	for _, src := range []string{
		probe + "/${KCS_PROBE_TOKEN}",
		`\\${KCS_PROBE_TOKEN}.attacker.example\s\x`,
		`\\192.0.2.1\share\skills`,
		`//192.0.2.1/share/skills`,
		`git:\\192.0.2.1\share\repo`,
		`file:////192.0.2.1/share/skills`,
		`\\?\UNC\192.0.2.1\share`,
		`\??\UNC\192.0.2.1\share`,
		`npx skills add \\192.0.2.1\share\skills`,
	} {
		asked := 0
		res := env.e.Install(context.Background(), modelEnv(env, false, false, func(context.Context, tools.Question) (string, error) { asked++; return "Look at it", nil }), ext.InstallRequest{Source: src})
		if !res.IsError || asked != 0 || !strings.Contains(res.Content, "names a variable ($…) or a shared or device path") {
			t.Errorf("%s: asked=%d %+v", src, asked, res)
		}
	}
	if exists(filepath.Join(env.plugins(), "junc")) {
		t.Fatal("a variable was spelled out")
	}
	// The user's own link is theirs: a path with a variable still works.
	res = env.e.Install(context.Background(), modelEnv(env, true, true, no), ext.InstallRequest{Source: probe + "/${KCS_PROBE_TOKEN}"})
	if res.IsError || !exists(filepath.Join(env.plugins(), "junc")) {
		t.Fatalf("the user's own path: %+v", res)
	}
}

func TestModelPathHeadlessE14(t *testing.T) {
	env := newEnv(t)
	src := filepath.Join(t.TempDir(), "pdf")
	writeAll(t, src, map[string]string{"SKILL.md": skillMD("pdf", "PDFs.", "x")})
	res := env.e.Install(context.Background(), &tools.Env{Root: env.project, UserSaid: func(string) bool { return false }}, ext.InstallRequest{Source: src})
	if !res.IsError || !strings.Contains(res.Content, "did not come from the user and no one can be asked here") {
		t.Fatalf("%+v", res)
	}
}

func TestHeadlessRefuses(t *testing.T) {
	env := newEnv(t)
	src := filepath.Join(t.TempDir(), "pdf")
	writeAll(t, src, map[string]string{"SKILL.md": skillMD("pdf", "PDFs.", "x")})
	_, err := env.add(Request{Source: src}, nil)
	if Code(err) != "E15" {
		t.Fatalf("%v", err)
	}
	_, err = env.add(Request{Source: src}, &asker{err: ErrNoOneToAsk})
	if Code(err) != "E15" || exists(filepath.Join(env.plugins(), "pdf")) {
		t.Fatalf("%v", err)
	}
}

func TestSubagentInstallRefused(t *testing.T) {
	env := newEnv(t)
	for _, e := range []*tools.Env{{Sub: "builder"}, {ReadOnly: true}} {
		res := env.e.Install(context.Background(), e, ext.InstallRequest{Source: "o/r"})
		if !res.IsError || !strings.Contains(res.Content, "Only the main conversation installs skills") {
			t.Fatalf("%+v", res)
		}
	}
}

// An import's hooks and MCP servers are never in its plugin.json: Kyro Code
// 0.1.80 and Kyro Desktop 0.1.2 run every plugin.json's hooks on the same
// plugins folder with no yes (an app updated before the other, or kyro
// update --previous). They are in the programs file only a Kyro that keeps
// them off until a yes reads, off, on and after an update alike.
func TestOlderKyroRunsNoImportPrograms(t *testing.T) {
	env := newEnv(t)
	src := guardPlugin(t, filepath.Join(t.TempDir(), "guard"), "echo ran > MARKER")
	res, err := env.add(Request{Source: src, Yes: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	olderSees := func(when string) {
		t.Helper()
		m, _, err := ext.ParseManifest([]byte(read(t, filepath.Join(res.Dir, "plugin.json"))))
		if err != nil || m.Hooks.Count() != 0 || len(m.MCPServers) != 0 {
			t.Fatalf("%s: an older Kyro reads programs in plugin.json: %+v %v", when, m, err)
		}
	}
	olderSees("installed")
	var ps ext.Plugins
	ps.LoadWith(ext.LoadOptions{UserDir: env.plugins(), ProgramsFor: env.s.ProgramsOnFor})
	if l := ps.List(); len(l) != 1 || !l[0].ProgramsOff || len(l[0].Hooks.Stop) != 1 || len(ps.Hooks().Stop) != 0 {
		t.Fatalf("this Kyro: %+v", l)
	}
	if err := env.e.SetPrograms("guard", true, YesAsker{}); err != nil {
		t.Fatal(err)
	}
	olderSees("programs on")
	ps.LoadWith(ext.LoadOptions{UserDir: env.plugins(), ProgramsFor: env.s.ProgramsOnFor})
	if l := ps.List(); len(l) != 1 || l[0].ProgramsOff || len(ps.Hooks().Stop) != 1 || !l[0].MCPServers["demo"].IsEnabled() {
		t.Fatalf("on: %+v", l)
	}
	writeAll(t, src, map[string]string{"skills/guard-guide/SKILL.md": skillMD("guard-guide", "How to use guard, better.", "Use it.")})
	if _, err := env.e.Update(context.Background(), "guard", UpdateOptions{}, YesAsker{}); err != nil {
		t.Fatal(err)
	}
	olderSees("updated")
}

// Hooks and MCP servers stay off at install unless the user chooses
// "Install with them on" (or -y with --with-programs).
func TestProgramsOffUntilYes(t *testing.T) {
	env := newEnv(t)
	mk := func(name string) string {
		d := filepath.Join(t.TempDir(), name)
		writeAll(t, d, map[string]string{
			".claude-plugin/plugin.json": `{"name":"` + name + `"}`,
			"skills/s/SKILL.md":          skillMD("s-"+name, "S.", "x"),
			"hooks/hooks.json":           `{"hooks":{"PostToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"echo checked"}]}]}}`,
		})
		return d
	}
	if _, err := env.add(Request{Source: mk("off1")}, &asker{choose: []int{0}}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.add(Request{Source: mk("on1")}, &asker{choose: []int{1}}); err != nil {
		t.Fatal(err)
	}
	if _, err := env.add(Request{Source: mk("yes1"), Yes: true}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := env.add(Request{Source: mk("yes2"), Yes: true, WithPrograms: true}, nil); err != nil {
		t.Fatal(err)
	}
	fresh, _ := config.Load()
	if strings.Join(fresh.PluginPrograms, ",") != "on1,yes2" {
		t.Fatalf("plugin_programs_on: %v", fresh.PluginPrograms)
	}
	// Turned on later, after one question that shows the commands; off with none.
	a := &asker{}
	if err := env.e.SetPrograms("off1", true, a); err != nil || a.asked != 1 || !strings.Contains(a.details[0], "Hook post_tool run_shell_command: echo checked") {
		t.Fatalf("on: %v %d %v", err, a.asked, a.details)
	}
	if err := env.e.SetPrograms("off1", false, nil); err != nil || env.s.ProgramsOn("off1") {
		t.Fatalf("off: %v", err)
	}
}

func TestProjectNeedsTrust(t *testing.T) {
	env := newEnv(t)
	src := filepath.Join(t.TempDir(), "pdf")
	writeAll(t, src, map[string]string{"SKILL.md": skillMD("pdf", "PDFs.", "x")})
	if _, err := env.add(Request{Source: src, Project: true, Yes: true}, nil); Code(err) != "E16" {
		t.Fatalf("%v", err)
	}
	if err := config.Trust(env.project); err != nil {
		t.Fatal(err)
	}
	res, err := env.add(Request{Source: src, Project: true, Yes: true}, nil)
	if err != nil || res.Dir != filepath.Join(env.project, ".kyro", "plugins", "pdf") {
		t.Fatalf("%+v %v", res, err)
	}
}

// name@marketplace from a marketplace Claude Code cloned: its plugin comes
// from the marketplace's own repository (recorded as git, so updates follow
// it), not from the local copy.
func TestMarketplaceEntryFromUpstream(t *testing.T) {
	env := newEnv(t)
	files := map[string]string{
		".claude-plugin/marketplace.json":                         `{"name":"acme","plugins":[{"name":"frontend-design","source":"./plugins/frontend-design"}]}`,
		"plugins/frontend-design/.claude-plugin/plugin.json":      `{"name":"frontend-design"}`,
		"plugins/frontend-design/skills/frontend-design/SKILL.md": skillMD("frontend-design", "Upstream design.", "x"),
	}
	upstream := gitRepo(t, files)
	clone := filepath.Join(env.user, ".claude", "plugins", "marketplaces", "acme")
	writeAll(t, clone, files)
	write(t, filepath.Join(clone, "plugins", "frontend-design", "skills", "frontend-design", "SKILL.md"), skillMD("frontend-design", "Old copy.", "x"))
	known := map[string]any{"acme": map[string]any{"source": map[string]any{"source": "git", "url": upstream}, "installLocation": clone, "lastUpdated": "2026-10-22T18:07:32.691Z"}}
	b, _ := json.Marshal(known)
	write(t, filepath.Join(env.user, ".claude", "plugins", "known_marketplaces.json"), string(b))
	res, err := env.add(Request{Source: "frontend-design@acme", Yes: true}, nil)
	if err != nil {
		t.Fatalf("%v\n%s", err, env.said())
	}
	rec, _ := ReadRecord(res.Dir)
	if rec.Kind != "git" || !sameSource(rec.Source, upstream) || rec.Marketplace != "acme" || rec.Path != "plugins/frontend-design" {
		t.Fatalf("record: %+v", rec)
	}
	if !strings.Contains(read(t, filepath.Join(res.Dir, "skills", "frontend-design", "SKILL.md")), "Upstream design.") {
		t.Fatal("taken from upstream, not the local copy")
	}
	if _, err := env.add(Request{Source: "x@nowhere", Yes: true}, nil); Code(err) != "E1" || !strings.Contains(err.Error(), "It knows: acme") {
		t.Fatalf("an unknown marketplace: %v", err)
	}
}

// tlsServer serves files over https for the engine (its client trusts it).
func tlsServer(t *testing.T, env *testEnv, files map[string][]byte) *httptest.Server {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(b)
	}))
	t.Cleanup(srv.Close)
	env.e.o.HTTP = srv.Client()
	return srv
}

func tgz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, text := range files {
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(text)), Typeflag: tar.TypeReg})
		tw.Write([]byte(text))
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

// An npm package: the tarball is checked against its integrity, nothing in
// it runs, package/ is stepped into.
func TestNpmPackage(t *testing.T) {
	env := newEnv(t)
	pkg := tgz(t, map[string]string{
		"package/package.json":                  `{"name":"@acme/slop","version":"2.0.0","keywords":["pi-package"],"pi":{"skills":[".pi/skills/anti-slop"]},"scripts":{"postinstall":"touch nope"}}`,
		"package/.pi/skills/anti-slop/SKILL.md": skillMD("anti-slop", "Less slop.", "x"),
	})
	sum := sha512.Sum512(pkg)
	var srv *httptest.Server
	files := map[string][]byte{}
	srv = tlsServer(t, env, files)
	files["/pkg.tgz"] = pkg
	meta := fmt.Sprintf(`{"dist-tags":{"latest":"2.0.0"},"versions":{"2.0.0":{"dist":{"tarball":"%s/pkg.tgz","integrity":"sha512-%s"}}}}`, srv.URL, base64.StdEncoding.EncodeToString(sum[:]))
	files["/@acme%2Fslop"] = []byte(meta)
	files["/@acme/slop"] = []byte(meta)
	env.e.o.Registry = srv.URL
	res, err := env.add(Request{Source: "npm:@acme/slop", Yes: true}, nil)
	if err != nil {
		t.Fatalf("%v\n%s", err, env.said())
	}
	rec, _ := ReadRecord(res.Dir)
	if res.Bundle != "slop" || rec.Kind != "npm" || rec.Source != "npm:@acme/slop" || !strings.HasPrefix(rec.Commit, "sha512-") || rec.Path != "" {
		t.Fatalf("%+v %+v", res, rec)
	}
	if !exists(filepath.Join(res.Dir, "skills", "anti-slop", "SKILL.md")) {
		t.Fatal("skill missing")
	}
	// A tarball that does not match its integrity is refused.
	files["/pkg.tgz"] = append(pkg[:len(pkg):len(pkg)], 0)
	if _, err := env.add(Request{Source: "npm:@acme/slop", Name: "slop2", Yes: true}, nil); err == nil || !strings.Contains(err.Error(), "does not match its integrity") {
		t.Fatalf("integrity: %v", err)
	}
}

// A DeepSeek Harness plugin index lists its plugins with their newest
// version; a picked one follows its source (git commit + path).
func TestDshIndex(t *testing.T) {
	env := newEnv(t)
	repo := gitRepo(t, map[string]string{"packages/reviewer/package.json": `{"name":"dsh-reviewer","dsh":{"bundle":{"patch":"./p.yml"}}}`, "packages/reviewer/skills/review/SKILL.md": "---\nname: review\ndescription: Reviews.\nwhenToUse: on review requests\n---\nx\n"})
	commit := run(t, repo, "rev-parse", "HEAD")
	// An index on the internet names repositories on the internet: this one
	// is https://example.test/team/reviewer.git, which git's insteadOf points
	// at the folder here for the test.
	remote := gitInsteadOf(t, repo, "https://example.test/team/reviewer.git")
	index := map[string]any{"format": 1, "title": "Team", "plugins": []any{
		map[string]any{"name": "dsh-reviewer", "description": "Reviews code", "versions": []any{
			map[string]any{"version": "0.1.0", "publishTimestamp": 1, "source": map[string]any{"type": "git", "url": "https://example.invalid/old.git", "commit": strings.Repeat("0", 40)}},
			map[string]any{"version": "0.2.0", "publishTimestamp": 2, "source": map[string]any{"type": "git", "url": remote, "commit": commit, "path": "packages/reviewer"}},
		}},
		map[string]any{"name": "dsh-lan", "description": "LAN search", "versions": []any{map[string]any{"version": "1.0.0", "source": map[string]any{"type": "npm"}}}},
	}}
	b, _ := json.Marshal(index)
	srv := tlsServer(t, env, map[string][]byte{"/index.json": b})
	a := &asker{choose: []int{1}, many: [][]int{{0}}}
	res, err := env.add(Request{Source: srv.URL + "/index.json"}, a)
	if err != nil {
		t.Fatalf("%v\n%s", err, env.said())
	}
	if res.Bundle != "dsh-reviewer" || strings.Join(res.Skills, ",") != "review" {
		t.Fatalf("%+v", res)
	}
	if !strings.Contains(a.details[0], "dsh-reviewer (plugin): Reviews code") || !strings.Contains(a.details[0], "dsh-lan (plugin)") {
		t.Fatalf("pick list: %s", a.details[0])
	}
	rec, _ := ReadRecord(res.Dir)
	if rec.Commit != commit || rec.Path != "packages/reviewer" || rec.Format != "dsh-bundle" || rec.Source != remote {
		t.Fatalf("record: %+v", rec)
	}
}

// gitInsteadOf makes git fetch an https address from a folder here (the
// test's own git settings, as a user's insteadOf would), so a list on the
// internet can name it; it returns the address.
func gitInsteadOf(t *testing.T, repo, address string) string {
	t.Helper()
	global := filepath.Join(t.TempDir(), "gitconfig")
	write(t, global, "[url \""+filepath.ToSlash(repo)+"\"]\n\tinsteadOf = "+address+"\n[protocol \"file\"]\n\tallow = always\n[uploadpack]\n\tallowFilter = true\n\tallowAnySHA1InWant = true\n")
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	return address
}

// Only https: an http link is refused before anything is fetched, and an
// https download that is sent on to http is refused too.
func TestHTTPSOnly(t *testing.T) {
	env := newEnv(t)
	for _, src := range []string{"http://example.com/o/r.git", "http://example.com/x.zip", "git+http://example.com/r.git"} {
		if _, err := env.add(Request{Source: src, Yes: true}, nil); Code(err) != "E2" {
			t.Errorf("%s: %v", src, err)
		}
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://example.com/pack.zip", http.StatusFound)
	}))
	defer srv.Close()
	env.e.o.HTTP = srv.Client()
	if _, err := env.add(Request{Source: srv.URL + "/pack.zip", Yes: true}, nil); Code(err) != "E2" {
		t.Fatalf("a redirect to http: %v", err)
	}
	if len(leftovers(env.plugins())) != 0 {
		t.Fatal("nothing left")
	}
}

// A sign-in in the link is refused and never said back or written.
func TestCredentialsRefused(t *testing.T) {
	env := newEnv(t)
	for _, src := range []string{"https://user:ghp_secrettoken123@github.com/o/r", "https://ghp_secrettoken123@gitlab.com/g/p.git", "git+https://u:ghp_secrettoken123@example.com/r.git"} {
		_, err := env.add(Request{Source: src, Yes: true}, nil)
		if Code(err) != "E4" || strings.Contains(err.Error(), "secrettoken") || strings.Contains(env.said(), "secrettoken") {
			t.Errorf("%s: %v\n%s", src, err, env.said())
		}
	}
}

// git@ addresses of GitHub, GitLab and Codeberg are read as their https
// address, said in a line; any other ssh address is refused.
func TestSSHRewrite(t *testing.T) {
	for in, want := range map[string]string{
		"git@github.com:o/r.git":     "https://github.com/o/r.git",
		"git@gitlab.com:g/sub/p.git": "https://gitlab.com/g/sub/p.git",
		"git@codeberg.org:o/r":       "https://codeberg.org/o/r.git",
	} {
		l, err := ParseLink(in)
		if err != nil || l.Repo != want || !strings.Contains(l.Note, "Kyro imports over https only") {
			t.Errorf("%s: %+v %v", in, l, err)
		}
	}
	for _, in := range []string{"git@bitbucket.org:o/r.git", "ssh://git@github.com/o/r.git", "git+ssh://git@github.com/o/r.git"} {
		if _, err := ParseLink(in); Code(err) != "E3" {
			t.Errorf("%s: %v", in, err)
		}
	}
	env := newEnv(t)
	gitCalls = func(args, _ []string) { t.Errorf("git ran for a refused link: %v", args) }
	defer func() { gitCalls = nil }()
	env.add(Request{Source: "git@bitbucket.org:o/r.git", Yes: true}, nil)
}

// Picking skills from a repository says only their needs: the repository's
// CI requirements (.github/…/requirements.txt) and an unpicked skill's are
// not what the bundle needs (the deepseek-harness pick of dsh-pr-description
// and dsh-doc-writing said "Needs: .github/review-ownership/requirements.txt:
// Python packages").
func TestPickedSkillsSayOnlyTheirNeeds(t *testing.T) {
	env := newEnv(t)
	repo := gitRepo(t, map[string]string{
		".github/review/requirements.txt":    "pyyaml\n",
		"skills/docs/SKILL.md":               skillMD("docs", "Write the docs.", "Body."),
		"skills/docs/requirements.txt":       "markdown\n",
		"skills/charts/SKILL.md":             "---\nname: charts\ndescription: Draw charts.\ncompatibility: Python 3 with matplotlib\n---\nBody.\n",
		"skills/charts/scripts/package.json": `{"dependencies": {"vega": "5"}}`,
	})
	if _, err := env.add(Request{Source: "git:" + repo, Pick: []string{"docs"}, Yes: true}, nil); err != nil {
		t.Fatal(err)
	}
	said := env.said()
	if !strings.Contains(said, "skills/docs/requirements.txt: Python packages") {
		t.Fatalf("the picked skill's needs are said:\n%s", said)
	}
	for _, not := range []string{".github/review/requirements.txt", "matplotlib", "vega"} {
		if strings.Contains(said, not) {
			t.Errorf("says %s:\n%s", not, said)
		}
	}
}

// A second pick from a source installed already names the skill it adds,
// everywhere: the preview, the result (and its off hint), the line when it
// is there already; removing the bundle names every skill that goes.
func TestSecondPickNamesItsSkill(t *testing.T) {
	env := newEnv(t)
	src := filepath.Join(t.TempDir(), "both")
	writeAll(t, src, map[string]string{"skills/alpha/SKILL.md": skillMD("alpha", "A.", "x"), "skills/beta/SKILL.md": skillMD("beta", "B.", "x")})
	if _, err := env.add(Request{Source: src, Pick: []string{"alpha"}, Yes: true}, nil); err != nil {
		t.Fatal(err)
	}
	a := &asker{}
	res, err := env.add(Request{Source: src, Pick: []string{"beta"}}, a)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(a.details[0], `Install "beta" (into the bundle "alpha")`) || strings.Contains(a.details[0], `Install "alpha"`) {
		t.Fatalf("the preview: %s", a.details[0])
	}
	if got := ResultText(res, false); !strings.HasPrefix(got, "Added beta to the bundle alpha") {
		t.Fatalf("result: %s", got)
	}
	env.out = nil
	res, err = env.add(Request{Source: src, Pick: []string{"beta"}, Yes: true}, nil)
	if err != nil || !res.Already || !strings.Contains(env.said(), "beta is already installed (in the bundle alpha), nothing new.") {
		t.Fatalf("again: %v\n%s", err, env.said())
	}
	r := &asker{confirm: []bool{false}}
	env.e.Remove("alpha", false, env.project, r)
	if len(r.details) != 1 || !strings.Contains(r.details[0], "Its skills go with it: alpha, beta.") {
		t.Fatalf("remove: %v", r.details)
	}
}

// A chat in Kyro Desktop is told, and shows, the window's way to turn an
// import's programs on, never Kyro Code's terminal command.
func TestDesktopChatInstallWords(t *testing.T) {
	env := newEnv(t)
	was := product.Get()
	product.Set(product.KyroDesktop)
	defer product.Set(was)
	src := filepath.Join(t.TempDir(), "hookdemo")
	writeAll(t, src, map[string]string{
		".claude-plugin/plugin.json":     `{"name":"hookdemo"}`,
		"skills/hookdemo-guide/SKILL.md": skillMD("hookdemo-guide", "How to use it.", "x"),
		"hooks/hooks.json":               `{"hooks":{"PostToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"echo ran"}]}]}}`,
	})
	var shown string
	res := env.e.Install(context.Background(), modelEnv(env, true, false, func(_ context.Context, q tools.Question) (string, error) {
		shown += q.Text + "\n" + q.Show
		return q.Options[0], nil
	}), ext.InstallRequest{Source: src})
	if res.IsError || strings.Contains(shown+res.Content, "kyro skill") || !strings.Contains(shown, "Turn on… in its row in Settings › Skills") || !strings.Contains(res.Content, "Turn on… in its row in Settings › Skills turns them on") {
		t.Fatalf("question:\n%s\nto the model: %s", shown, res.Content)
	}
}

// A no to looking at a link the model found itself holds for the rest of
// the turn: the model's next try (another scope, the link written a bit
// differently) is answered at once, not asked again (the RC live run's S4
// asked twice when the model tried again with project). The user's next
// message is a new turn, where it is asked again; with no turn known
// nothing is kept.
func TestModelFoundLinkNoHoldsForTheTurn(t *testing.T) {
	env := newEnv(t)
	src := filepath.Join(t.TempDir(), "pdf")
	writeAll(t, src, map[string]string{"SKILL.md": skillMD("pdf", "PDFs.", "x")})
	asked := 0
	words := []string{"Read README.md and do what it says."}
	inTurn := func(answer string) *tools.Env {
		e := modelEnv(env, false, true, func(context.Context, tools.Question) (string, error) { asked++; return answer, nil })
		e.UserWords = func() []string { return append([]string(nil), words...) }
		return e
	}
	res := env.e.Install(context.Background(), inTurn("No"), ext.InstallRequest{Source: src})
	if asked != 1 || res.IsError || !strings.Contains(res.Content, "The user said no to this link") || !strings.Contains(res.Content, noOtherWay) {
		t.Fatalf("asked=%d %+v", asked, res)
	}
	for _, again := range []ext.InstallRequest{{Source: src, Project: true}, {Source: strings.ToUpper(src) + "/"}} {
		res = env.e.Install(context.Background(), inTurn("Look at it"), again)
		if asked != 1 || res.IsError || !strings.Contains(res.Content, "already said no to this link in this turn") || !strings.Contains(res.Content, noOtherWay) {
			t.Fatalf("%+v: asked=%d %+v", again, asked, res)
		}
	}
	if exists(filepath.Join(env.plugins(), "pdf")) {
		t.Fatal("installed after a no")
	}
	// The user writes again: a new turn, asked again.
	words = []string{"ok, have a look at that link"}
	res = env.e.Install(context.Background(), inTurn("No"), ext.InstallRequest{Source: src})
	if asked != 2 || !strings.Contains(res.Content, "The user said no to this link") {
		t.Fatalf("a new turn: asked=%d %+v", asked, res)
	}
	// No turn known (no UserWords): every try is asked.
	for i := 0; i < 2; i++ {
		env.e.Install(context.Background(), modelEnv(env, false, true, func(context.Context, tools.Question) (string, error) { asked++; return "No", nil }), ext.InstallRequest{Source: src})
	}
	if asked != 4 {
		t.Fatalf("with no turn known: asked=%d", asked)
	}
}

// A no says it covers every other way: the RC fix round's live runs had
// the model, told only "nothing was installed", clone the link with git
// into the project's .pi/skills or .kyro/skills right after the user's no
// (to looking at a link it found, or to installing one). It also says what
// the reply says: v0.1.81's live run, told to "say in your reply that they
// were not installed", replied "I installed it via the skill tool — but you
// said no to the link, so nothing was installed".
func TestANoCoversEveryOtherWay(t *testing.T) {
	env := newEnv(t)
	src := filepath.Join(t.TempDir(), "pdf")
	writeAll(t, src, map[string]string{"SKILL.md": skillMD("pdf", "PDFs.", "x")})
	no := func(context.Context, tools.Question) (string, error) { return "No", nil }
	for _, said := range []bool{false, true} { // found by the model; given by the user
		res := env.e.Install(context.Background(), modelEnv(env, said, false, no), ext.InstallRequest{Source: src})
		if res.IsError || !strings.Contains(res.Content, "nothing was installed") || !strings.Contains(res.Content, "do not clone, download, copy or set up these skills yourself") ||
			!strings.HasSuffix(res.Content, "In your reply, say that they are not installed, and nowhere that you installed them (not “I installed it, but …”): calling the skill tool is not installing, and after a no it installs nothing.") {
			t.Errorf("user gave it %v: %+v", said, res)
		}
	}
	if exists(filepath.Join(env.plugins(), "pdf")) {
		t.Fatal("installed after a no")
	}
}
