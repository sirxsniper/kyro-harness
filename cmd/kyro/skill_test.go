package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/skillimport"
)

// skillEnv gives a test its own Kyro home, user folder, project and git,
// and answers kyro skill's questions from answers (an index each, 0 when
// they run out), counting them.
func skillEnv(t *testing.T) (home string, answers *[]int, asked *int) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("needs git")
	}
	home = t.TempDir()
	user := t.TempDir()
	t.Setenv("KYRO_HOME", home)
	t.Setenv("USERPROFILE", user)
	t.Setenv("HOME", user)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Chdir(t.TempDir())
	answers, asked = new([]int), new(int)
	old, oldLine := skillChoose, readLine
	skillChoose = func(title, detail string, options []string) (int, error) {
		*asked++
		if len(*answers) == 0 {
			return 0, nil
		}
		i := (*answers)[0]
		*answers = (*answers)[1:]
		return i, nil
	}
	readLine = func(string) (string, error) { return "1", nil }
	t.Cleanup(func() { skillChoose, readLine = old, oldLine })
	return home, answers, asked
}

func kyroSkill(t *testing.T, args ...string) (string, error) {
	t.Helper()
	return captureOutput(t, func() error { return runSkill(args) })
}

// skillsRepo is a git repository with two skills.
func skillsRepo(t *testing.T) string {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "team-skills")
	writeTestFile(t, filepath.Join(repo, "skills", "pdf", "SKILL.md"), "---\nname: pdf\ndescription: Work with PDF files.\n---\nUse pypdf.\n")
	writeTestFile(t, filepath.Join(repo, "skills", "pdf", "scripts", "fill.py"), "print(1)\n")
	writeTestFile(t, filepath.Join(repo, "skills", "xlsx", "SKILL.md"), "---\nname: xlsx\ndescription: Spreadsheets.\n---\nCell $B$2.\n")
	gitIn(t, repo, "init", "-q", "-b", "main")
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "first")
	return repo
}

func TestSkillCLI(t *testing.T) {
	home, answers, asked := skillEnv(t)
	repo := skillsRepo(t)
	// A collection: one question (All / Choose / No); the pick is the yes.
	*answers = []int{0}
	out, err := kyroSkill(t, "add", "git:"+repo)
	if err != nil || *asked != 1 {
		t.Fatalf("add: %v asked=%d\n%s", err, *asked, out)
	}
	if !strings.Contains(out, "Installed team-skills.") || !strings.Contains(out, "Looking at") {
		t.Fatalf("add:\n%s", out)
	}
	if !strings.Contains(readText(t, filepath.Join(home, "plugins", "team-skills", "skills", "xlsx", "SKILL.md")), "$B$2") {
		t.Fatal("skills are copied as they are")
	}
	// Again: nothing new, no question.
	out, _ = kyroSkill(t, "add", "git:"+repo, "--all")
	if *asked != 1 || !strings.Contains(out, "already installed, nothing new") {
		t.Fatalf("again: asked=%d\n%s", *asked, out)
	}
	out, err = kyroSkill(t, "list")
	if err != nil || !strings.Contains(out, "pdf") || !strings.Contains(out, "plugin team-skills · from") || !strings.Contains(out, "create-skill") {
		t.Fatalf("list:\n%s", out)
	}
	// Off and on: the skill's name.
	if out, err := kyroSkill(t, "off", "pdf"); err != nil || !strings.Contains(out, "Turned pdf off.") {
		t.Fatalf("off: %v\n%s", err, out)
	}
	if s, _ := config.Load(); !s.SkillDisabled("pdf") {
		t.Fatal("skills_disabled")
	}
	if out, _ := kyroSkill(t, "list"); !strings.Contains(out, "off       pdf") {
		t.Fatalf("list after off:\n%s", out)
	}
	if out, err := kyroSkill(t, "on", "pdf"); err != nil || !strings.Contains(out, "Turned pdf on.") {
		t.Fatalf("on: %v\n%s", err, out)
	}
	if _, err := kyroSkill(t, "off", "pfd"); err == nil || !strings.Contains(err.Error(), "no skill or import called pfd") {
		t.Fatalf("a typo: %v", err)
	}
	// Update: nothing, then one change asked about once.
	out, err = kyroSkill(t, "update")
	if err != nil || !strings.Contains(out, "is up to date") {
		t.Fatalf("update: %v\n%s", err, out)
	}
	writeTestFile(t, filepath.Join(repo, "skills", "pdf", "SKILL.md"), "---\nname: pdf\ndescription: Work with PDF files, better.\n---\nUse pypdf 2.\n")
	gitIn(t, repo, "commit", "-q", "-am", "better")
	before := *asked
	if out, err := kyroSkill(t, "update", "--check"); err != nil || *asked != before || !strings.Contains(out, "changed  skills/pdf/SKILL.md") {
		t.Fatalf("check: %v asked=%d\n%s", err, *asked-before, out)
	}
	*answers = []int{0}
	if out, err := kyroSkill(t, "update", "team-skills"); err != nil || *asked != before+1 || !strings.Contains(out, "Updated team-skills") {
		t.Fatalf("update: %v\n%s", err, out)
	}
	// Remove one skill of the bundle, then the bundle.
	*answers = []int{0}
	if out, err := kyroSkill(t, "remove", "xlsx"); err != nil || !strings.Contains(out, "Removed xlsx") {
		t.Fatalf("remove: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(home, "plugins", "team-skills", "skills", "xlsx")); err == nil {
		t.Fatal("xlsx is gone")
	}
	if out, err := kyroSkill(t, "remove", "team-skills", "-y"); err != nil || !strings.Contains(out, "Removed team-skills") {
		t.Fatalf("remove bundle: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(home, "plugins", "team-skills")); err == nil {
		t.Fatal("the bundle is gone")
	}
	// No terminal: a question is E15, never a hang.
	skillChoose = func(string, string, []string) (int, error) { return -1, skillimport.ErrNoOneToAsk }
	if _, err := kyroSkill(t, "add", "git:"+repo, "--pick", "pdf"); err == nil || !strings.Contains(err.Error(), "no one can answer here") {
		t.Fatalf("headless: %v", err)
	}
}

// kyro skill on/off NAME: a skill of that name wins over the bundle of
// the same name; a name that is only a bundle toggles the bundle; --bundle
// forces it.
func TestSkillOffNameRule(t *testing.T) {
	home, _, _ := skillEnv(t)
	src := filepath.Join(t.TempDir(), "pdf")
	writeTestFile(t, filepath.Join(src, "SKILL.md"), "---\nname: pdf\ndescription: PDFs.\n---\nx\n")
	if out, err := kyroSkill(t, "add", src, "-y"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	coll := filepath.Join(t.TempDir(), "office")
	writeTestFile(t, filepath.Join(coll, "docx", "SKILL.md"), "---\nname: docx\ndescription: Word.\n---\nx\n")
	writeTestFile(t, filepath.Join(coll, "pptx", "SKILL.md"), "---\nname: pptx\ndescription: Slides.\n---\nx\n")
	if out, err := kyroSkill(t, "add", coll, "--all", "-y"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	kyroSkill(t, "off", "pdf")
	s, _ := config.Load()
	if !s.SkillDisabled("pdf") || s.PluginDisabled("pdf") {
		t.Fatalf("the skill pdf, not the bundle: %v %v", s.SkillsDisabled, s.PluginsDisabled)
	}
	kyroSkill(t, "off", "office")
	s, _ = config.Load()
	if !s.PluginDisabled("office") || s.SkillDisabled("office") {
		t.Fatalf("only a bundle is called office: %v %v", s.SkillsDisabled, s.PluginsDisabled)
	}
	if out, _ := kyroSkill(t, "list"); !strings.Contains(out, "plugin office (turned off") {
		t.Fatalf("list:\n%s", out)
	}
	kyroSkill(t, "off", "pdf", "--bundle")
	s, _ = config.Load()
	if !s.PluginDisabled("pdf") {
		t.Fatalf("--bundle: %v", s.PluginsDisabled)
	}
	_ = home
}
