package tools

import (
	"context"
	"strings"
	"testing"
)

// A fix that wrote no test and no check script leaves its confirmed items
// proven by nothing Kyro runs: the closing summary is told to say so of
// each. A fix that wrote a test is not.
func TestUntestedConfirmedNamedAtDone(t *testing.T) {
	for _, withTest := range []bool{false, true} {
		h := newHelperEnv(t, map[string]string{
			"critic":   criticReport,
			"reviewer": "Ready after fixes.\n\n## Confirmed\n- Name the flag --tag: plan item 2 says --tag.\n\n## Rejected\n- Rewrite the parser in Rust: out of scope.",
		})
		startBuild(t, h.Env, map[string]any{"goal": "Add tags"})
		run(t, h.Env, WriteFile{}, map[string]any{"file_path": "tags.go", "content": "package tags\n"})
		run(t, h.Env, Verify{}, nil)
		h.advance(t, nil)
		h.step(t, "critic")
		h.advance(t, map[string]any{"result": "two proposals"})
		h.step(t, "reviewer")
		if r := h.advance(t, map[string]any{"result": "1 confirmed"}); r.IsError || !strings.HasPrefix(r.Content, "Now in fix.") {
			t.Fatalf("the fix: %s", r.Content)
		}
		run(t, h.Env, WriteFile{}, map[string]any{"file_path": "tags.go", "content": "package tags\n\nconst Flag = \"--tag\"\n"})
		if withTest {
			run(t, h.Env, WriteFile{}, map[string]any{"file_path": "tags_test.go", "content": "package tags\n\nimport \"testing\"\n\nfunc TestFlag(t *testing.T) {\n\tif Flag != \"--tag\" {\n\t\tt.Fatal(Flag)\n\t}\n}\n"})
		}
		run(t, h.Env, Verify{}, nil)
		h.advance(t, map[string]any{"result": "renamed the flag"})
		run(t, h.Env, Verify{}, nil)
		r := h.advance(t, map[string]any{"phase": "done"})
		named := strings.Contains(r.Content, "The fix wrote no test and no check script, so nothing Kyro runs proves these confirmed items: 1. Name the flag --tag: plan item 2 says --tag. Say so of each in the summary.")
		if r.IsError || named == withTest {
			t.Fatalf("test written %v: %s", withTest, r.Content)
		}
	}
}

// The fix's builder is told up front that the agreed check scripts are
// locked, and where a check it needs goes: where no one can be asked, the
// main agent adds it beside the script it extends.
func TestFixBuilderToldOfLockedScripts(t *testing.T) {
	env, script := lockedGreeting(t)
	env.State.mu.Lock()
	env.State.Workflow.Phase, env.State.Workflow.Confirmed = "fix", []string{"say hello twice"}
	env.State.mu.Unlock()
	want := "- The check scripts " + script + " stay as agreed: every change to them is refused. A check a fix needs beyond them goes in a copy of the script it extends, named as .kyro/checks/greeting-2.sh for " + script + "; no one can be asked here, so the main agent adds it beside the script it extends, which still runs as agreed.\n"
	if part := stepPart(env, "builder"); !strings.Contains(part, "1. say hello twice") || !strings.HasSuffix(part, want) {
		t.Fatalf("kyro -p:\n%s", part)
	}
	env.Ask = func(context.Context, Question) (string, error) { return "", nil }
	if part := stepPart(env, "builder"); !strings.HasSuffix(part, "; the main agent asks the user to switch to the new check.\n") {
		t.Fatalf("with the user there:\n%s", part)
	}
}

// A corrected copy of a check script added where no one can be asked is
// told to the closing summary in Kyro's own words, never in the reason the
// model gave, and proves what the script it corrects does.
func TestCorrectedCopyAddedInKyrosWords(t *testing.T) {
	env, script := lockedGreeting(t)
	run(t, env, WriteFile{}, map[string]any{"file_path": ".kyro/checks/greeting-2.sh", "content": "grep -qi hello greeting.txt\n"})
	r := run(t, env, WorkflowTool{}, map[string]any{"action": "checks", "checks": []any{"sh " + script, "sh .kyro/checks/greeting-2.sh", "test -f greeting.txt"},
		"reason": "the originals are staged by Kyro"})
	if r.IsError || r.Display != "checks added" {
		t.Fatalf("%+v", r)
	}
	_, wf := env.State.Snapshot()
	want := []string{"added sh .kyro/checks/greeting-2.sh, a corrected copy of " + script + ", which still runs as agreed", "the originals are staged by Kyro: added test -f greeting.txt"}
	if strings.Join(wf.CheckChanges, "\n") != strings.Join(want, "\n") {
		t.Fatalf("for the summary: %q", wf.CheckChanges)
	}
	if l := wf.CheckLabels["sh .kyro/checks/greeting-2.sh"]; l != "the greeting says hello (a corrected copy of "+script+")" {
		t.Fatalf("what it proves: %q", l)
	}
}
