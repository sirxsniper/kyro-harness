package tools

import "testing"

// The closing summary is about ten short lines: what works, the files, the
// checks in a line, each confirmed item fixed and each rejected proposal in
// a few words, and not how the agents worked.
func TestClosingSummaryIsShort(t *testing.T) {
	want := "The workflow is finished: no more workflow calls. Write the closing summary as your reply, in about ten short lines at most (fewer when the user's instructions ask for short replies): what now works, the files changed, the checks that passed in one line, each confirmed item fixed and the proposals the review rejected, in a few words each (why, for a rejection), and anything not done. Leave out how the agents worked (mutants, fuzzing, counts of commands)."
	if phaseHint["done"] != want {
		t.Fatalf("%s", phaseHint["done"])
	}
	env := newEnv(t)
	for _, agents := range []int{0, 2} {
		n := agents
		env.Agents = func() int { return n }
		env.SpawnBackground = func(role, task, title string) (BackgroundItem, error) { return BackgroundItem{}, nil }
		if hintFor(env, "done") != want {
			t.Fatalf("with %d agents: %s", agents, hintFor(env, "done"))
		}
	}
}
