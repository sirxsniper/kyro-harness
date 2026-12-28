package skillimport

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
)

// TestNetImports installs from real links (§10.2): Anthropic's skills,
// Claude Code plugins and a marketplace, pi's skills and an npm package,
// and a DeepSeek Harness skill; then lists, turns off, checks for updates,
// pins and updates, removes; the failure paths; other apps' folders. It
// reaches GitHub and npm, so it runs only with KYRO_TEST_NET=1 (never in
// CI), on a throwaway home and a fake user folder; no sign-in is ever used.
// KYRO_TEST_NET_OUT names a file for the results as JSON.
func TestNetImports(t *testing.T) {
	if os.Getenv("KYRO_TEST_NET") != "1" {
		t.Skip("reaches GitHub and npm: KYRO_TEST_NET=1 runs it")
	}
	env := newEnv(t)
	type outcome struct {
		Link, Bundle, Commit, Ref, Path, Format, Harness, Kind, Error string
		Skills, Commands, Agents, Servers                             []string
		Hooks                                                         int
		Bytes                                                         int64
		Seconds                                                       float64
		Checks                                                        []string
	}
	var results []outcome
	var mu sync.Mutex
	save := func(o outcome) {
		mu.Lock()
		results = append(results, o)
		mu.Unlock()
	}
	defer func() {
		if p := os.Getenv("KYRO_TEST_NET_OUT"); p != "" {
			b, _ := json.MarshalIndent(results, "", "  ")
			os.WriteFile(p, b, 0o644)
		}
	}()
	ctx := context.Background()
	lsRemote := func(repo, ref string) string {
		if ref == "" {
			ref = "HEAD"
		} else {
			ref = "refs/heads/" + ref
		}
		out, err := exec.Command("git", "-c", "credential.interactive=never", "ls-remote", repo, ref).Output()
		if err != nil {
			return ""
		}
		f := strings.Fields(string(out))
		if len(f) == 0 {
			return ""
		}
		return f[0]
	}
	add := func(r Request, a Asker, checks ...func(Result, Record, *outcome)) (Result, Record) {
		t.Helper()
		began := time.Now()
		env.out = nil
		if r.Root == "" {
			r.Root = env.project
		}
		r.UserGave = true
		res, err := env.e.Add(ctx, r, a)
		o := outcome{Link: r.Source + map[bool]string{true: " --pick " + strings.Join(r.Pick, ","), false: ""}[len(r.Pick) > 0], Seconds: time.Since(began).Seconds()}
		if err != nil {
			o.Error = err.Error()
			save(o)
			t.Errorf("%s: %v\n%s", o.Link, err, env.said())
			return res, Record{}
		}
		rec, _ := ReadRecord(res.Dir)
		o.Bundle, o.Commit, o.Ref, o.Path, o.Format, o.Harness, o.Kind = res.Bundle, rec.Commit, rec.Ref, rec.Path, rec.Format, rec.Harness, rec.Kind
		o.Skills, o.Commands, o.Agents, o.Servers, o.Hooks, o.Bytes = res.Skills, res.Commands, res.Agents, res.Servers, res.Hooks, res.Bytes
		for _, m := range res.More {
			o.Bundle += "+" + m.Bundle
			o.Skills = append(o.Skills, m.Skills...)
		}
		// Every SKILL.md is upstream's, byte for byte.
		if rec.Kind == "git" && strings.HasPrefix(rec.Source, "https://github.com/") {
			if n, problem := upstreamCheck(t, rec, res.Dir); problem != "" {
				t.Errorf("%s: %s", o.Link, problem)
			} else {
				o.Checks = append(o.Checks, fmt.Sprintf("%d files = git show %s:<path> (sha256)", n, shortHash(rec.Commit)))
			}
			want := lsRemote(rec.Source, rec.Ref)
			if isFullSHA(rec.Ref) {
				want = rec.Ref
			}
			if want != "" && rec.Commit != want && rec.Entry == "" {
				t.Errorf("%s: commit %s, ls-remote says %s", o.Link, rec.Commit, want)
			} else if want != "" {
				o.Checks = append(o.Checks, "commit = git ls-remote")
			}
		}
		for _, c := range checks {
			c(res, rec, &o)
		}
		save(o)
		t.Logf("%s -> %s %v (%d bytes, %.1fs)", o.Link, o.Bundle, o.Skills, o.Bytes, o.Seconds)
		return res, rec
	}
	again := func(r Request) {
		t.Helper()
		r.Root, r.UserGave = env.project, true
		res, err := env.e.Add(ctx, r, nil)
		if err != nil || !res.Already {
			t.Errorf("%s again: %+v %v", r.Source, res, err)
		}
	}

	// Anthropic: one skill (tree), one skill (blob), raw, the marketplace
	// with a pick.
	pdf := Request{Source: "https://github.com/anthropics/skills/tree/main/skills/pdf", Yes: true}
	add(pdf, nil)
	again(pdf)
	add(Request{Source: "https://github.com/anthropics/skills/blob/main/skills/webapp-testing/SKILL.md", Yes: true}, nil)
	add(Request{Source: "https://raw.githubusercontent.com/anthropics/skills/main/skills/xlsx/SKILL.md", Yes: true}, nil, func(res Result, rec Record, o *outcome) {
		sk := loadOne(t, res.Dir, "xlsx")
		text, err := ext.SkillText(sk, ext.TextOptions{ProjectRoot: env.project})
		if err != nil || !strings.Contains(text, "$B$2") {
			t.Errorf("xlsx: a model load keeps $B$2: %v", err)
		} else {
			o.Checks = append(o.Checks, "model load keeps $B$2")
		}
	})
	add(Request{Source: "https://github.com/anthropics/skills", Pick: []string{"docx", "pptx"}, Yes: true}, nil, func(res Result, rec Record, o *outcome) {
		if res.Bytes > 10<<20 {
			t.Errorf("anthropics/skills with a pick took %d bytes (at most 10 MB)", res.Bytes)
		}
		o.Checks = append(o.Checks, fmt.Sprintf("stage %d bytes (<10 MB)", res.Bytes))
	})
	// Claude Code plugins and a marketplace.
	add(Request{Source: "https://github.com/anthropics/claude-plugins-official/tree/main/plugins/commit-commands", Yes: true}, nil)
	add(Request{Source: "https://github.com/anthropics/claude-plugins-official/tree/main/plugins/hookify", Yes: true}, nil, func(res Result, rec Record, o *outcome) {
		fresh, _ := config.Load()
		if res.Hooks == 0 || res.ProgramsOn || fresh.ProgramsOn("hookify") || !strings.Contains(res.Report, "Hook pre_tool") {
			t.Errorf("hookify: hooks shown and off: %d %v %v", res.Hooks, res.ProgramsOn, fresh.PluginPrograms)
		} else {
			o.Checks = append(o.Checks, fmt.Sprintf("%d hooks shown, programs off, plugin_programs_on unchanged", res.Hooks))
		}
	})
	add(Request{Source: "https://github.com/anthropics/claude-plugins-official", Pick: []string{"frontend-design"}, Yes: true}, nil)
	// pi: a skill folder, the pi git form, an npm package.
	add(Request{Source: "https://github.com/badlogic/pi-skills/tree/main/brave-search", Yes: true}, nil, func(res Result, rec Record, o *outcome) {
		if !strings.Contains(res.Report, "BRAVE_API_KEY") || !strings.Contains(res.Report, "package.json") {
			t.Errorf("brave-search: the preview names BRAVE_API_KEY and package.json:\n%s", res.Report)
		} else {
			o.Checks = append(o.Checks, "preview names BRAVE_API_KEY and package.json (npm install not run)")
		}
		if exists(filepath.Join(res.Dir, "skills", "brave-search", "node_modules")) {
			t.Error("npm install never runs")
		}
		sk := loadOne(t, res.Dir, "brave-search")
		text, _ := ext.SkillText(sk, ext.TextOptions{ProjectRoot: env.project})
		if strings.Contains(text, "{baseDir}") || !strings.Contains(text, filepath.ToSlash(sk.Dir)) {
			t.Errorf("{baseDir} is the skill's folder in the skill tool's result:\n%.600s", text)
		} else {
			o.Checks = append(o.Checks, "{baseDir} substituted in the skill tool's result")
		}
	})
	add(Request{Source: "git:github.com/badlogic/pi-skills@main", Pick: []string{"youtube-transcript"}, Yes: true}, nil)
	add(Request{Source: "npm:@blackbelt-technology/anti-slop-frontend", Yes: true}, nil)
	// DeepSeek Harness: one skill from the big repository.
	add(Request{Source: "https://github.com/deepseek-ai/deepseek-harness/tree/master/.agents/skills/dsh-code-review", Yes: true}, nil, func(res Result, rec Record, o *outcome) {
		secs := o.Seconds
		if res.Bytes > 5<<20 || secs > 60 {
			t.Errorf("dsh-code-review took %d bytes, %.0f s (at most 5 MB, 60 s)", res.Bytes, secs)
		}
		o.Checks = append(o.Checks, fmt.Sprintf("stage %d bytes, %.1f s (<5 MB, <60 s)", res.Bytes, secs))
	})
	// An install command from a README: read, never run.
	add(Request{Source: "npx skills add anthropics/skills --skill pdf", Name: "pdf-cmd", Yes: true}, nil, func(res Result, rec Record, o *outcome) {
		if !strings.Contains(env.said(), "Read the source out of the command; nothing was run.") || strings.Join(res.Skills, ",") != "pdf" {
			t.Errorf("install command: %v\n%s", res.Skills, env.said())
		} else {
			o.Checks = append(o.Checks, "the command was read, not run")
		}
	})

	// Every imported skill loads through the skill tool: the guidance line,
	// its folder, the tool-name note for Claude's.
	var ps ext.Plugins
	ps.LoadWith(ext.LoadOptions{UserDir: env.plugins(), ProgramsOn: env.s.ProgramsOn})
	var sk ext.Skills
	sk.Load(filepath.Join(env.home, "skills"), "", ps.SkillSources()...)
	loaded := 0
	for _, s := range sk.List() {
		if s.Source == "built-in" {
			continue
		}
		res := ext.SkillTool{Skills: &sk}.Run(ctx, nil, map[string]any{"name": s.Name})
		if res.IsError || !strings.Contains(res.Content, "Use it as guidance for this task") || !strings.Contains(res.Content, filepath.ToSlash(s.Dir)) {
			t.Errorf("skill %s did not load: %.300s", s.Name, res.Content)
			continue
		}
		if (s.Origin == "claude" || s.Origin == "anthropic") && !strings.Contains(res.Content, "written for Claude Code") {
			t.Errorf("skill %s: origin %s, no Claude Code line", s.Name, s.Origin)
		}
		loaded++
	}
	save(outcome{Link: "skill tool load of every imported skill", Checks: []string{fmt.Sprintf("%d skills loaded with the guidance line and their folder", loaded)}})

	// Off, update check, remove.
	env.s.SetSkillEnabled("pdf", false)
	env.s.Save()
	sk.SetDisabled(env.s.SkillsDisabled)
	if strings.Contains(ext.SkillsPrompt(sk.List()), "- pdf:") {
		t.Error("pdf off: out of the prompt's list")
	}
	upd, err := env.e.Update(ctx, "", UpdateOptions{Check: true}, nil)
	var changed []string
	for _, r := range upd {
		if !r.Already {
			changed = append(changed, r.Bundle)
		}
	}
	save(outcome{Link: "kyro skill update --check", Checks: []string{fmt.Sprintf("%d imports checked, with changes: %v, error %v", len(upd), changed, err), env.said()}})
	if err != nil {
		t.Errorf("update --check: %v", err)
	}
	if err := env.e.Remove("commit-commands", false, "", YesAsker{}); err != nil || exists(filepath.Join(env.plugins(), "commit-commands")) {
		t.Errorf("remove commit-commands: %v", err)
	}

	// Pin: pdf at main~1, then update to main.
	scratch := t.TempDir()
	run(t, scratch, "init", "-q")
	run(t, scratch, "-c", "credential.interactive=never", "fetch", "-q", "--depth", "2", "--filter=blob:none", "https://github.com/anthropics/skills", "main")
	prev := run(t, scratch, "rev-parse", "FETCH_HEAD~1")
	add(Request{Source: "https://github.com/anthropics/skills/tree/main/skills/pdf", Ref: prev, Name: "pdf-pinned", Yes: true}, nil)
	pinA := &asker{choose: []int{0}}
	upd, err = env.e.Update(ctx, "pdf-pinned", UpdateOptions{}, pinA)
	pinned := len(upd) == 1 && upd[0].Already && strings.Contains(env.said(), "pinned to "+prev[:7])
	upd, err2 := env.e.Update(ctx, "pdf-pinned", UpdateOptions{Ref: "main"}, pinA)
	rec, _ := ReadRecord(filepath.Join(env.plugins(), "pdf-pinned"))
	save(outcome{Link: "pin pdf at main~1 (" + prev[:7] + "), update --ref main", Ref: rec.Ref, Commit: rec.Commit,
		Checks: []string{fmt.Sprintf("pinned said %v; update to main: %d results, questions %d, error %v %v", pinned, len(upd), pinA.asked, err, err2)}})
	if !pinned || err2 != nil || rec.Ref != "main" {
		t.Errorf("pin: pinned=%v %v %v record %+v", pinned, err, err2, rec)
	}

	// Failure paths.
	fails := []struct{ src, code string }{
		{"https://github.com/anthropics/skills/tree/main/skills/no-such", "E5"},
		{"http://github.com/anthropics/skills", "E2"},
		{"https://x:y@github.com/anthropics/skills", "E4"},
	}
	for _, f := range fails {
		began := time.Now()
		_, err := env.e.Add(ctx, Request{Source: f.src, Yes: true, UserGave: true, Root: env.project}, nil)
		save(outcome{Link: f.src, Error: fmt.Sprint(err), Seconds: time.Since(began).Seconds(), Checks: []string{"code " + Code(err)}})
		if Code(err) != f.code {
			t.Errorf("%s: %v, want %s", f.src, err, f.code)
		}
	}
	// A repository that is not there (GitHub answers 401): E6 within 30 s,
	// with Git Credential Manager in play (Git for Windows' own settings),
	// on an empty store of its own so no saved sign-in is read, and no
	// window.
	func() {
		os.Unsetenv("GIT_CONFIG_NOSYSTEM")
		defer os.Setenv("GIT_CONFIG_NOSYSTEM", "1")
		store := t.TempDir()
		os.Setenv("GCM_CREDENTIAL_STORE", "plaintext")
		os.Setenv("GCM_PLAINTEXT_STORE_PATH", store)
		defer os.Unsetenv("GCM_CREDENTIAL_STORE")
		defer os.Unsetenv("GCM_PLAINTEXT_STORE_PATH")
		windows := watchWindows()
		began := time.Now()
		_, err := env.e.Add(ctx, Request{Source: "https://github.com/anthropics/no-such-repo-kcs", Yes: true, UserGave: true, Root: env.project}, nil)
		seen := windows()
		secs := time.Since(began).Seconds()
		save(outcome{Link: "https://github.com/anthropics/no-such-repo-kcs (GCM on, empty store)", Error: fmt.Sprint(err), Seconds: secs, Checks: []string{"code " + Code(err), "credential-manager windows seen: " + strings.Join(seen, "; ")}})
		if Code(err) != "E6" || secs > 30 || len(seen) > 0 {
			t.Errorf("no such repo: %v after %.0f s, windows %v", err, secs, seen)
		}
	}()
	func() {
		os.Setenv("HTTPS_PROXY", "http://127.0.0.1:9")
		os.Setenv("https_proxy", "http://127.0.0.1:9")
		defer os.Unsetenv("HTTPS_PROXY")
		defer os.Unsetenv("https_proxy")
		began := time.Now()
		_, err := env.e.Add(ctx, Request{Source: "https://github.com/anthropics/skills/tree/main/skills/docx", Yes: true, UserGave: true, Root: env.project}, nil)
		save(outcome{Link: "network off (HTTPS_PROXY=http://127.0.0.1:9)", Error: fmt.Sprint(err), Seconds: time.Since(began).Seconds(), Checks: []string{"code " + Code(err)}})
		if Code(err) != "E13" {
			t.Errorf("network off: %v", err)
		}
	}()
	// The whole DeepSeek Harness repository: the pick list has every
	// skill's description from phase 1; all of them stay under the cap.
	whole := &asker{choose: []int{0}}
	add(Request{Source: "https://github.com/deepseek-ai/deepseek-harness"}, whole, func(res Result, rec Record, o *outcome) {
		described := strings.Count(whole.details[0], ": ") - strings.Count(whole.details[0], "(name only")
		o.Checks = append(o.Checks, fmt.Sprintf("pick question: %q; %d rows with a description; installed all %d under the cap", whole.titles[0], described, len(res.Skills)))
	})

	// Other apps' folders: copies of the user's pi skills and a Claude
	// marketplace plugin in the fake user folder.
	home, _ := os.UserHomeDir()
	copied := 0
	for _, c := range []struct{ from, to string }{
		{filepath.Join(home, ".pi", "agent", "skills", "ai-design-tells-2026"), filepath.Join(env.user, ".pi", "agent", "skills", "ai-design-tells-2026")},
		{filepath.Join(home, ".pi", "agent", "skills", "anti-slop-repo"), filepath.Join(env.user, ".pi", "agent", "skills", "anti-slop-repo")},
		{filepath.Join(home, ".claude", "plugins", "marketplaces", "claude-plugins-official", "plugins", "frontend-design"), filepath.Join(env.user, ".claude", "plugins", "marketplaces", "claude-plugins-official", "plugins", "frontend-design")},
	} {
		if _, err := CopyTree(c.from, c.to, 500, 20<<20); err == nil {
			copied++
		}
	}
	if exists(filepath.Join(home, ".claude", "plugins", "marketplaces", "claude-plugins-official", ".claude-plugin", "marketplace.json")) {
		CopyFile(filepath.Join(home, ".claude", "plugins", "marketplaces", "claude-plugins-official", ".claude-plugin", "marketplace.json"),
			filepath.Join(env.user, ".claude", "plugins", "marketplaces", "claude-plugins-official", ".claude-plugin", "marketplace.json"), 0o644)
	}
	var found []string
	for _, h := range env.e.Local(env.project) {
		var names []string
		for _, s := range h.Skills {
			names = append(names, s.Name)
		}
		sort.Strings(names)
		found = append(found, h.ID+": "+strings.Join(names, ", "))
	}
	save(outcome{Link: "kyro skill find (copies of the user's pi skills and a Claude plugin)", Checks: append([]string{fmt.Sprintf("%d folders copied", copied)}, found...)})
	if copied >= 2 {
		add(Request{Source: "pi:anti-slop-repo", Yes: true}, nil)
		linked, err := env.e.Link("pi", YesAsker{})
		gone, err2 := env.e.Unlink("pi")
		save(outcome{Link: "kyro skill link pi / unlink pi", Checks: []string{fmt.Sprintf("linked %v (%v), unlinked %v (%v)", linked, err, gone, err2)}})
		if err != nil || err2 != nil || len(linked) == 0 || len(gone) != len(linked) {
			t.Errorf("link/unlink: %v %v %v %v", linked, err, gone, err2)
		}
	}
	if n := leftovers(env.plugins()); len(n) != 0 {
		t.Errorf("quarantine folders left: %v", n)
	}
	_ = runtime.GOOS
}

// upstreamCheck compares every installed skill's files (SKILL.md and up
// to 8 more each) with upstream's at the record's commit, read with git
// show from a scratch partial fetch; it returns how many matched.
func upstreamCheck(t *testing.T, rec Record, bundle string) (int, string) {
	t.Helper()
	dir := t.TempDir()
	g := func(args ...string) (string, error) {
		cmd := exec.Command("git", append([]string{"-c", "credential.interactive=never", "-c", "core.autocrlf=false"}, args...)...)
		cmd.Dir = dir
		out, err := cmd.Output()
		return string(out), err
	}
	g("init", "-q")
	if _, err := g("fetch", "-q", "--depth", "1", "--filter=blob:none", rec.Source, rec.Commit); err != nil {
		return 0, "scratch fetch: " + err.Error()
	}
	names, err := g("ls-tree", "-r", "--name-only", "--full-tree", rec.Commit)
	if err != nil {
		return 0, err.Error()
	}
	var skillFiles []string
	for _, n := range strings.Split(strings.TrimSpace(names), "\n") {
		if n == "SKILL.md" || strings.HasSuffix(n, "/SKILL.md") {
			if rec.Path == "" || n == rec.Path+"/SKILL.md" || strings.HasPrefix(n, rec.Path+"/") {
				skillFiles = append(skillFiles, n)
			}
		}
	}
	entries, _ := os.ReadDir(filepath.Join(bundle, "skills"))
	matched := 0
	for _, en := range entries {
		local := filepath.Join(bundle, "skills", en.Name())
		mine, err := os.ReadFile(filepath.Join(local, "SKILL.md"))
		if err != nil {
			continue
		}
		// The upstream folder: the one named as the installed folder, or
		// the one whose SKILL.md is these bytes.
		up := ""
		for _, f := range skillFiles {
			parent := strings.TrimSuffix(strings.TrimSuffix(f, "SKILL.md"), "/")
			if parent == rec.Path && rec.Format == "skill" || filepath.Base(parent) == en.Name() {
				up = parent
				break
			}
		}
		if up == "" && len(skillFiles) <= 40 {
			for _, f := range skillFiles {
				if b, _ := g("show", rec.Commit+":"+f); b == string(mine) {
					up = strings.TrimSuffix(strings.TrimSuffix(f, "SKILL.md"), "/")
					break
				}
			}
		}
		if up == "" {
			return matched, "no upstream folder for " + en.Name()
		}
		n := 0
		var bad []string
		filepath.WalkDir(local, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || n >= 9 {
				return nil
			}
			rel, _ := filepath.Rel(local, p)
			mineB, _ := os.ReadFile(p)
			upB, err := g("show", rec.Commit+":"+strings.Trim(up+"/"+filepath.ToSlash(rel), "/"))
			if err != nil || upB != string(mineB) {
				bad = append(bad, rel)
			}
			n++
			return nil
		})
		if len(bad) > 0 {
			return matched, en.Name() + " differs from upstream: " + strings.Join(bad, ", ")
		}
		matched += n
	}
	return matched, ""
}

// loadOne reads one installed skill as Kyro does.
func loadOne(t *testing.T, bundleDir, name string) ext.Skill {
	t.Helper()
	var ps ext.Plugins
	ps.LoadWith(ext.LoadOptions{UserDir: filepath.Dir(bundleDir)})
	for _, s := range ext.FindSkills("", "", ps.SkillSources()...) {
		if s.Name == name {
			return s
		}
	}
	t.Fatalf("no skill %s in %s", name, bundleDir)
	return ext.Skill{}
}

// watchWindows watches for a Git Credential Manager window until the
// returned func is called; it returns the window titles seen.
func watchWindows() func() []string {
	if runtime.GOOS != "windows" {
		return func() []string { return nil }
	}
	stop := make(chan struct{})
	var mu sync.Mutex
	var seen []string
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
			}
			out, _ := exec.Command("tasklist", "/V", "/FI", "IMAGENAME eq git-credential-manager.exe", "/FO", "CSV", "/NH").Output()
			for _, line := range strings.Split(string(out), "\n") {
				f := strings.Split(strings.TrimSpace(line), "\",\"")
				if len(f) >= 9 {
					title := strings.Trim(f[len(f)-1], "\"\r")
					if title != "" && title != "N/A" {
						mu.Lock()
						seen = append(seen, title)
						mu.Unlock()
					}
				}
			}
			time.Sleep(300 * time.Millisecond)
		}
	}()
	return func() []string {
		close(stop)
		<-done
		mu.Lock()
		defer mu.Unlock()
		return uniq(seen)
	}
}
