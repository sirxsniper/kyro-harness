package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// A write into a skill folder that is not Kyro's own install (the RC
// round's S4: the model cloned a README's skills repository into the
// project's .pi/skills itself, in Bypass, unasked) is asked about in
// Bypass with what it writes and where; after a no nothing is written and
// the model is told to use the skill tool's install instead, and where no
// one can be asked it is told the same and nothing runs. A yes writes.
// Both end with what the reply must not say: that the skills were
// installed (v0.1.81's live run replied "I installed it via the skill tool
// — but you said no to the link, so nothing was installed").
func TestSkillFolderWriteAsksInBypass(t *testing.T) {
	const line = "mkdir -p .pi/skills/x && echo ran > .pi/skills/x/SKILL.md"
	const use = "call the skill tool with install set to the link instead"
	const reply = " Until the skill tool's result says installed, nothing is installed: your reply must not say that you installed these skills or put them there."
	for _, headless := range []bool{false, true} {
		ui := &recUI{answers: []PermissionAnswer{{Allow: false}, {Allow: false}}}
		a, root := newTestAgent(t, "http://127.0.0.1:1", permission.Full, ui, headless)
		ran, _ := callTool(t, a, ui, "run_shell_command", map[string]any{"command": line})
		if _, err := os.Stat(filepath.Join(root, ".pi")); err == nil {
			t.Fatalf("headless %v: .pi/skills was written: %q", headless, ran)
		}
		wrote, _ := callTool(t, a, ui, "write_file", map[string]any{"file_path": ".claude/skills/y/SKILL.md", "content": "---\nname: y\n---\n"})
		if _, err := os.Stat(filepath.Join(root, ".claude")); err == nil {
			t.Fatalf("headless %v: .claude/skills was written: %q", headless, wrote)
		}
		if headless {
			if len(ui.asked) != 0 || !strings.HasPrefix(ran, "Nothing was written: a write into the skill folder .pi/skills") || !strings.Contains(ran, use) ||
				!strings.HasPrefix(wrote, "Nothing was written: a write into the skill folder .claude/skills") || !strings.HasSuffix(ran, reply) || !strings.HasSuffix(wrote, reply) {
				t.Fatalf("headless: asked %+v, %q, %q", ui.asked, ran, wrote)
			}
			continue
		}
		if len(ui.asked) != 2 ||
			ui.asked[0].Verdict.Category != permission.CatKyro || !strings.HasPrefix(ui.asked[0].Verdict.Ask, "Write .pi/skills/x/SKILL.md into the skill folder .pi/skills, outside Kyro's own install?") ||
			ui.asked[1].Verdict.Category != permission.CatKyro || !strings.HasPrefix(ui.asked[1].Verdict.Ask, "Write .claude/skills/y/SKILL.md into the skill folder .claude/skills, outside Kyro's own install?") {
			t.Fatalf("Bypass asks: %+v", ui.asked)
		}
		for _, got := range []string{ran, wrote} {
			if !strings.HasPrefix(got, "The user declined this action.") || !strings.Contains(got, use) || strings.Contains(got, tools.NoWayAround) ||
				!strings.Contains(got, "Otherwise do not try to reach the same effect another way (git, a copy, a script") || !strings.HasSuffix(got, "; ask or stop."+reply) {
				t.Fatalf("after a no: %q", got)
			}
		}
		if !strings.Contains(ran, "so none of that line ran") || strings.Contains(wrote, "that line") {
			t.Fatalf("the line and the file: %q, %q", ran, wrote)
		}
		if a.UnaskedCalls() != 0 {
			t.Fatalf("unasked %d", a.UnaskedCalls())
		}
	}
	ui := &recUI{answers: []PermissionAnswer{{Allow: true}}}
	a, root := newTestAgent(t, "http://127.0.0.1:1", permission.Full, ui, false)
	callTool(t, a, ui, "run_shell_command", map[string]any{"command": line})
	if b, err := os.ReadFile(filepath.Join(root, ".pi", "skills", "x", "SKILL.md")); err != nil || strings.TrimSpace(string(b)) != "ran" || len(ui.asked) != 1 {
		t.Fatalf("a yes writes: %q %v, asked %d", b, err, len(ui.asked))
	}
}

// The reason a no comes with is a sentence of its own: Kyro's --rpc mode
// gives "the user declined" with no full stop, and the line read "They
// said: the user declined Nothing was written ...". A change to a file a
// skill folder holds already is answered with the plain words after a no.
func TestDeclinedReasonEndsItsSentence(t *testing.T) {
	ui := &recUI{answers: []PermissionAnswer{{Allow: false, Reason: "the user declined"}, {Allow: false, Reason: "not now!"}, {Allow: false}}}
	a, root := newTestAgent(t, "http://127.0.0.1:1", permission.Full, ui, false)
	got, _ := callTool(t, a, ui, "run_shell_command", map[string]any{"command": "mkdir -p .pi/skills/x && echo ran > .pi/skills/x/SKILL.md"})
	if !strings.HasPrefix(got, "The user declined this action. They said: the user declined. Nothing was written into the skill folder .pi/skills") {
		t.Fatalf("no full stop: %q", got)
	}
	got, _ = callTool(t, a, ui, "write_file", map[string]any{"file_path": ".claude/skills/y/SKILL.md", "content": "y"})
	if !strings.HasPrefix(got, "The user declined this action. They said: not now! Nothing was written") {
		t.Fatalf("its own stop: %q", got)
	}
	if err := os.MkdirAll(filepath.Join(root, ".claude", "skills", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(root, ".claude", "skills", "x", "SKILL.md"), []byte("---\nname: x\n---\nold\n"), 0o644)
	got, _ = callTool(t, a, ui, "edit", map[string]any{"file_path": ".claude/skills/x/SKILL.md", "old_string": "old", "new_string": "new"})
	if got != "The user declined this action. "+tools.NoWayAround || len(ui.asked) != 3 || !strings.HasPrefix(ui.asked[2].Verdict.Ask, "Change .claude/skills/x/SKILL.md in the skill folder .claude/skills?") {
		t.Fatalf("a change: %q, asked %+v", got, ui.asked)
	}
}
