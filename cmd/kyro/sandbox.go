package main

import (
	"os"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/sandbox"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// sandboxFor is the sandbox this run's commands go in (nil: off), and what
// the user has to know about it at the start: that nothing is enforced, what
// is not held, which of their folders is left out. The setting is the
// user's own; --sandbox only ever turns it on.
func sandboxFor(s *config.Settings, f *startFlags, root, tmpDir string) (*sandbox.Box, []string) {
	if !s.SandboxOn() && !f.sandbox {
		return nil, nil
	}
	box := newBox(s, root, tmpDir)
	var notes []string
	if f.host != "" {
		notes = append(notes, "sandbox: it does not reach other machines, so commands on "+f.host+" run as without it")
	} else if kind, line := sandbox.Status(true); kind != "ok" {
		notes = append(notes, line)
	}
	return box, append(notes, box.Notes()...)
}

func newBox(s *config.Settings, root, tmpDir string) *sandbox.Box {
	home, _ := os.UserHomeDir()
	return sandbox.New(sandbox.Options{Root: root, Scratch: tools.ScratchPath(tmpDir), KyroHome: config.Dir(), Home: home, Extra: s.SandboxWrite})
}

// sandboxLines are the doctor's lines on the sandbox, each a Say kind and
// its text: whether it is on, what this computer can enforce, and which of
// the user's folders is left out.
func sandboxLines(s *config.Settings) [][2]string {
	kind, line := sandbox.Status(s.SandboxOn())
	out := [][2]string{{kind, line}}
	if s.SandboxOn() {
		for _, n := range newBox(s, "", "").Notes() {
			out = append(out, [2]string{"warn", n})
		}
	}
	return out
}
