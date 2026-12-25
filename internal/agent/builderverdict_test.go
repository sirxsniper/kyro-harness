package agent

import (
	"strings"
	"testing"
	"time"
)

// A builder the main agent waited for comes back with Kyro's own word on
// its step, as one in the background wakes it with it.
func TestForegroundBuilderComesBackWithTheVerdict(t *testing.T) {
	for _, phase := range []string{"build", "fix"} {
		a, _ := snapAgent(t, phase)
		start := time.Now()
		b := a.child("builder", &recUI{})
		if got := a.env.BuilderVerdict(start); !strings.Contains(got, "It changed files after its last passing verify, or none passed: run the verify tool yourself") {
			t.Fatalf("%s: nothing verified yet: %q", phase, got)
		}
		verifyIn(t, b.env)
		if got := a.env.BuilderVerdict(start); !strings.Contains(got, "the step is verified, so advance without running verify again") {
			t.Fatalf("%s: a verified builder: %q", phase, got)
		}
		shellIn(t, b.env, "echo two >> a.txt")
		if got := a.env.BuilderVerdict(start); !strings.Contains(got, "It changed files after its last passing verify") {
			t.Fatalf("%s: a change after its verify: %q", phase, got)
		}
	}
}
