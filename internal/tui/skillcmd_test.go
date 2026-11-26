package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/ext"
)

func TestSkillCommandPutsTheSkillBeforeTheMessage(t *testing.T) {
	m := memoryModel(t)
	skills := t.TempDir()
	os.MkdirAll(filepath.Join(skills, "release"), 0o755)
	os.WriteFile(filepath.Join(skills, "release", "SKILL.md"), []byte("---\nname: release\ndescription: Cut a release\n---\nBump the version, tag it, write the notes.\n"), 0o644)
	ex := ext.New(m.o.Root, t.TempDir(), "sh")
	ex.Skills.Load(skills, "")
	m.o.Ext = ex
	typeIn(m, "/skill:rel")
	found := false
	for _, it := range m.menuItems() {
		if it.Name == "skill:release" {
			found = true
		}
	}
	if !found {
		t.Fatalf("the menu offers /skill:release: %+v", m.menuItems())
	}
	m.startSkill("release", "for 1.2.0", "/skill:release for 1.2.0")
	if !m.running {
		t.Fatal("the message is sent")
	}
	// The prefix went into the turn: what the model reads holds the skill.
	got := m.sentInput.Prompt
	if !strings.Contains(got, "chose the skill «release»") || !strings.Contains(got, "Bump the version, tag it") || !strings.Contains(got, "for 1.2.0") {
		t.Fatalf("%q", got)
	}
	if m.turnPrefix != "" {
		t.Fatal("used once")
	}
}
