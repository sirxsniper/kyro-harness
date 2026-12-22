package main

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/sandbox"
	"github.com/sirxsniper/kyro-harness/internal/tui"
)

func TestSandboxFlagOnlyTurnsItOn(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	flags := func(args ...string) *startFlags {
		f, err := parseFlags(args)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	root, tmp := t.TempDir(), t.TempDir()
	off, on := &config.Settings{}, &config.Settings{Sandbox: "on"}
	for _, c := range []struct {
		s    *config.Settings
		f    *startFlags
		want bool
	}{
		{off, flags(), false},
		{off, flags("--sandbox"), true},
		{on, flags(), true},
		{on, flags("--sandbox=false"), true},
	} {
		box, notes := sandboxFor(c.s, c.f, root, tmp)
		if (box != nil) != c.want {
			t.Errorf("setting %q, flag %v: sandbox %v, want %v", c.s.Sandbox, c.f.sandbox, box != nil, c.want)
		}
		said := strings.Join(notes, " ")
		if warn := c.want && !sandbox.Check().Works; warn != strings.Contains(said, "nothing is enforced on this computer") {
			t.Errorf("setting %q, flag %v: %q", c.s.Sandbox, c.f.sandbox, said)
		}
	}
	if _, notes := sandboxFor(on, flags("--host", "sam@web"), root, tmp); len(notes) != 1 || !strings.Contains(notes[0], "commands on sam@web run as without it") {
		t.Errorf("--host: %q", notes)
	}
	// A background session gets it too.
	f, plan := flags("--rc", "--sandbox"), &rcPlan{runID: "r", log: "l"}
	if args := childArgs(f, plan); !slices.Contains(args, "--sandbox") {
		t.Errorf("the background session's options: %q", args)
	}
	if args := childArgs(flags("--rc"), plan); slices.Contains(args, "--sandbox") {
		t.Errorf("the background session's options: %q", args)
	}
	// So does the session that goes on in a new worktree.
	a := agent.New(agent.Config{Root: root, TmpDir: tmp}, &headlessUI{quiet: true})
	for _, c := range []*startFlags{flags("--sandbox"), flags()} {
		if args := nextArgs(c, tui.Left{Name: "try"}, a, off, ""); slices.Contains(args, "--sandbox") != c.sandbox {
			t.Errorf("sandbox %v, the next session's options: %q", c.sandbox, args)
		}
	}
}

func TestDoctorSandboxLines(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	if l := sandboxLines(&config.Settings{}); len(l) != 1 || l[0][0] != "dim" || !strings.HasPrefix(l[0][1], "sandbox: off; this computer ") {
		t.Errorf("off: %q", l)
	}
	l := sandboxLines(&config.Settings{Sandbox: "on", SandboxWrite: []string{filepath.Join(t.TempDir(), "gone")}})
	if len(l) != 2 || !strings.HasPrefix(l[0][1], "sandbox: on") || l[1][0] != "warn" || !strings.Contains(l[1][1], "there is no such folder") {
		t.Errorf("on: %q", l)
	}
	if !sandbox.Check().Works && (l[0][0] != "warn" || !strings.Contains(l[0][1], "nothing is enforced")) {
		t.Errorf("on, where nothing enforces it: %q", l)
	}
}
