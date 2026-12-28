package main

import (
	"strings"
	"testing"
)

// kyro skill (and kyro skills) and kyro memory are commands of their own,
// and --no-memory starts a session without memory.
func TestSkillAndMemoryCommands(t *testing.T) {
	for _, name := range []string{"skill", "skills", "memory"} {
		cmd, ok := subcommand(name, []string{"help"})
		if !ok {
			t.Fatalf("kyro %s is not a command", name)
		}
		if err := cmd(); err != nil {
			t.Fatalf("kyro %s help: %v", name, err)
		}
	}
	if cmd, _ := subcommand("skill", []string{"add", "o/r"}); cmd() == nil {
		t.Fatal("kyro skill add says it is not available yet")
	}
	if !strings.Contains(skillUsage, "kyro skill add <link|folder|harness:name>") || !strings.Contains(memoryUsage, "kyro memory search <words>") {
		t.Fatal("usage")
	}
	f, err := parseFlags([]string{"--no-memory", "-p", "hi"})
	if err != nil || !f.noMemory {
		t.Fatalf("--no-memory: %+v %v", f, err)
	}
	if skillInstaller(newImporter(nil)) != nil {
		t.Fatal("no installer until the import engine is in")
	}
}
