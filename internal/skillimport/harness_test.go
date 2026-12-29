package skillimport

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeHome holds copies of other apps' folders, as the user's would.
func fakeHome(t *testing.T, home string) {
	t.Helper()
	mkt := filepath.Join(home, ".claude", "plugins", "marketplaces", "claude-plugins-official")
	writeAll(t, home, map[string]string{
		".claude/skills/house-style/SKILL.md": skillMD("house-style", "Our house style.", "x"),
		".claude/plugins/known_marketplaces.json": `{"claude-plugins-official":{"source":{"source":"github","repo":"anthropics/claude-plugins-official"},"installLocation":"` +
			filepath.ToSlash(mkt) + `","lastUpdated":"2026-10-22T18:07:32.691Z"}}`,
		".claude/plugins/installed_plugins.json": `{"version":2,"plugins":{"code-review@claude-plugins-official":[{"installPath":"` +
			filepath.ToSlash(filepath.Join(home, ".claude", "plugins", "cache", "claude-plugins-official", "code-review", "1.0.0")) + `"}]}}`,
		".claude/plugins/cache/claude-plugins-official/code-review/1.0.0/skills/review-pr/SKILL.md": skillMD("review-pr", "Review a PR.", "x"),
		".pi/agent/skills/anti-slop-repo/SKILL.md":                                                  skillMD("anti-slop-repo", "Clean repos.", "x"),
		".pi/agent/settings.json":                                                                   `{"skills":["../extra-skills"],"packages":["npm:@acme/kit"]}`,
		".pi/extra-skills/extra/SKILL.md":                                                           skillMD("extra", "Extra.", "x"),
		".pi/agent/prompts/review.md":                                                               "---\ndescription: Review\n---\nReview ${@:-it}\n",
		".pi/agent/agents/sidekick.md":                                                              "---\nname: sidekick\ndescription: Helps\n---\nHelp.\n",
		".pi/agent/npm/node_modules/@acme/kit/package.json":                                         `{"name":"@acme/kit","pi":{"skills":["skills"]}}`,
		".pi/agent/npm/node_modules/@acme/kit/skills/kit-skill/SKILL.md":                            skillMD("kit-skill", "From a package.", "x"),
		".pi/agent/auth.json":                                                                       `{"secret":"never read"}`,
		".dsh/skills/code-review/SKILL.md":                                                          "---\nname: code-review\ndescription: Review.\nwhenToUse: on reviews\n---\nx\n",
		".dsh/skills/.system/hidden/SKILL.md":                                                       skillMD("hidden", "System.", "x"),
		".dsh/skills/checklist.md":                                                                  "---\nname: checklist\ndescription: A checklist.\n---\n- a\n",
	})
	writeAll(t, mkt, map[string]string{
		".claude-plugin/marketplace.json":                         `{"name":"claude-plugins-official","plugins":[{"name":"frontend-design","source":"./plugins/frontend-design"}]}`,
		"plugins/frontend-design/skills/frontend-design/SKILL.md": skillMD("frontend-design", "Distinctive design.", "x"),
	})
}

func TestLocalHarnesses(t *testing.T) {
	env := newEnv(t)
	fakeHome(t, env.user)
	got := map[string][]string{}
	for _, h := range env.e.Local("") {
		for _, s := range h.Skills {
			got[h.ID] = append(got[h.ID], s.Name)
		}
		if h.ID == "pi" && (len(h.Commands) != 1 || len(h.Agents) != 1) {
			t.Fatalf("pi prompts and agents: %+v", h)
		}
	}
	want := map[string]string{
		"claude": "frontend-design,house-style,review-pr",
		"pi":     "anti-slop-repo,extra,kit-skill",
		"dsh":    "checklist,code-review",
	}
	for id, w := range want {
		if strings.Join(got[id], ",") != w {
			t.Errorf("%s: %v, want %s", id, got[id], w)
		}
	}
	// One copied in from another app.
	res, err := env.add(Request{Source: "pi:anti-slop-repo", Yes: true}, nil)
	if err != nil {
		t.Fatalf("%v\n%s", err, env.said())
	}
	rec, _ := ReadRecord(res.Dir)
	if res.Bundle != "pi-anti-slop-repo" || rec.Kind != "harness" || rec.Harness != "pi" || !strings.HasSuffix(filepath.ToSlash(rec.Source), ".pi/agent/skills/anti-slop-repo") {
		t.Fatalf("%+v %+v", res, rec)
	}
	if _, err := env.add(Request{Source: "claude:frontend-design", Yes: true}, nil); err != nil {
		t.Fatalf("a marketplace's plugin Claude Code has: %v", err)
	}
	if _, err := env.add(Request{Source: "dsh:nothing", Yes: true}, nil); Code(err) != "E5" {
		t.Fatalf("no such skill: %v", err)
	}
	// Empty here: the note says how to get its skills, in words for anyone
	// (no one's own machine named).
	bare := newEnv(t)
	for _, h := range bare.e.Local("") {
		if h.ID == "dsh" && (!strings.Contains(h.Note, "git link") || strings.Contains(h.Note, "CT 118") || strings.Contains(h.Note, "owner")) {
			t.Fatalf("dsh note: %+v", h)
		}
	}
}

func TestLinkAddsOtherSkills(t *testing.T) {
	env := newEnv(t)
	fakeHome(t, env.user)
	a := &asker{}
	added, err := env.e.Link("pi", a)
	if err != nil || a.asked != 1 || len(added) != 3 {
		t.Fatalf("%v %d %v", err, a.asked, added)
	}
	if !strings.Contains(a.details[0], "anti-slop-repo") && !strings.Contains(a.details[0], "skills (") {
		t.Fatalf("question: %s", a.details[0])
	}
	if added2, _ := env.e.Link("pi", a); len(added2) != 0 {
		t.Fatalf("again adds nothing: %v", added2)
	}
	mkt := filepath.Join(env.user, ".claude", "plugins", "marketplaces", "claude-plugins-official")
	added, err = env.e.Link(mkt, &asker{})
	if err != nil || len(added) != 1 || !strings.HasSuffix(filepath.ToSlash(added[0]), "plugins/frontend-design/skills") {
		t.Fatalf("a marketplace is its plugins' skills folders: %v %v", added, err)
	}
	if _, err := env.e.Link("pi", &asker{confirm: []bool{false}}); err != nil {
		t.Fatal(err)
	}
	gone, err := env.e.Unlink("pi")
	if err != nil || len(gone) != 3 {
		t.Fatalf("%v %v", gone, err)
	}
	if len(env.s.OtherSkills) != 1 {
		t.Fatalf("other_skills: %v", env.s.OtherSkills)
	}
}

// The install lines READMEs give name Claude Code's own marketplace and
// Anthropic's skills; they are known with no Claude Code on this computer
// (a fresh home said "Kyro knows no marketplace called
// claude-plugins-official").
func TestWellKnownMarketplaces(t *testing.T) {
	env := newEnv(t)
	for line, repo := range map[string]string{
		"claude plugin install commit-commands@claude-plugins-official": "https://github.com/anthropics/claude-plugins-official.git",
		"/plugin install document-skills@anthropic-agent-skills":        "https://github.com/anthropics/skills.git",
	} {
		l, err := ParseLink(line)
		if err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		ml, name, local, err := env.e.resolveMarketplace(l)
		if err != nil || ml.Kind != "git" || ml.Repo != repo || local || name == "" || len(ml.Pick) != 1 {
			t.Errorf("%s: %+v %q %v %v", line, ml, name, local, err)
		}
	}
	if _, _, _, err := env.e.resolveMarketplace(Link{Kind: "marketplace-entry", Repo: "no-such-market", Pick: []string{"x"}}); Code(err) != "E1" {
		t.Errorf("an unknown marketplace: %v", err)
	}
}

// linkDir makes link a link to the folder target: a symlink, or on Windows
// without the right to make one, a junction. It skips the test when
// neither can be made.
func linkDir(t *testing.T, target, link string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(link), 0o755)
	if err := os.Symlink(target, link); err == nil {
		return
	}
	if runtime.GOOS == "windows" {
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err == nil {
			return
		} else {
			t.Logf("mklink: %v %s", err, out)
		}
	}
	t.Skip("no link can be made here")
}

// A skill that another app's folder holds as a link (the skills CLI links
// them into ~/.claude/skills; a junction on Windows) is imported as kyro
// skill find lists it: by its harness name and by its path; links inside
// it stay out.
func TestLinkedSkillFolderImports(t *testing.T) {
	env := newEnv(t)
	target := filepath.Join(env.user, ".agents", "skills", "linked")
	writeAll(t, target, map[string]string{"SKILL.md": skillMD("linked", "A skill kept in .agents and linked into Claude Code.", "Use it.")})
	link := filepath.Join(env.user, ".claude", "skills", "linked")
	linkDir(t, target, link)
	res, err := env.add(Request{Source: "claude:linked", Yes: true}, nil)
	if err != nil {
		t.Fatalf("claude:linked: %v\n%s", err, env.said())
	}
	if !exists(filepath.Join(res.Dir, "SKILL.md")) && !exists(filepath.Join(res.Dir, "skills", "linked", "SKILL.md")) {
		t.Fatalf("nothing copied: %v", leftovers(res.Dir))
	}
	res, err = env.add(Request{Source: link, Yes: true, Name: "by-path"}, nil)
	if err != nil {
		t.Fatalf("the link's path: %v\n%s", err, env.said())
	}
	if len(res.Skills) != 1 || res.Skills[0] != "linked" {
		t.Fatalf("by its path: %+v", res)
	}
}
