package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/tui"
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
	// A link refused before anything is fetched (never the network here).
	if cmd, _ := subcommand("skill", []string{"add", "http://example.com/o/r"}); cmd() == nil {
		t.Fatal("kyro skill add refuses an http link")
	}
	if !strings.Contains(skillUsage, "kyro skill add <link|folder|harness:name>") || !strings.Contains(memoryUsage, "kyro memory search <words>") {
		t.Fatal("usage")
	}
	f, err := parseFlags([]string{"--no-memory", "-p", "hi"})
	if err != nil || !f.noMemory {
		t.Fatalf("--no-memory: %+v %v", f, err)
	}
	if skillInstaller(newImporter(nil)) == nil {
		t.Fatal("the import engine is the skill tool's installer")
	}
}

// A session started with --no-memory that Kyro starts again as another
// process (the background session of kyro --rc, the session that goes on in
// a new worktree) has no memory either.
func TestNoMemoryGoesOn(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	plan := &rcPlan{runID: "r", log: "l"}
	a := agent.New(agent.Config{Root: t.TempDir(), TmpDir: t.TempDir()}, &headlessUI{quiet: true})
	for _, c := range []struct {
		args []string
		want bool
	}{{[]string{"--rc", "--no-memory"}, true}, {[]string{"--rc"}, false}} {
		f := flagsOf(t, c.args...)
		if got := slices.Contains(childArgs(f, plan), "--no-memory"); got != c.want {
			t.Errorf("%q: the background session's options: %q", c.args, childArgs(f, plan))
		}
		if got := slices.Contains(nextArgs(f, tui.Left{Name: "try"}, a, &config.Settings{}, ""), "--no-memory"); got != c.want {
			t.Errorf("%q: the next session's options: %q", c.args, nextArgs(f, tui.Left{Name: "try"}, a, &config.Settings{}, ""))
		}
	}
}
