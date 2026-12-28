package agent

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// What an imported plugin's session_start hook prints rides on the
// conversation's first user message, never in the system prompt, so the
// prompt's start stays the same from chat to chat; a native hook's goes to
// the end of the system prompt as before. After /new the imported hook
// runs again (Claude Code's source "clear") and its new words go on the new
// conversation's first message.
func TestImportedSessionStartToFirstMessage(t *testing.T) {
	sh := "/bin/sh"
	if runtime.GOOS == "windows" {
		var err error
		if sh, err = exec.LookPath("sh"); err != nil {
			t.Skip("hooks use sh")
		}
	}
	root := t.TempDir()
	ex := ext.New(root, "", sh)
	ex.Hooks.Set(config.Hooks{SessionStart: []config.Hook{
		{Command: "echo Project uses tabs."},
		{Command: `n=$(cat count 2>/dev/null || echo 0); n=$((n+1)); echo $n > count; echo "rules loaded, run $n, $(date +%s%N)"`, Plugin: "hookify", Dir: root, Format: "claude"},
	}})
	srv, seen := fakeModel(t, nil)
	defer srv.Close()
	a, _ := extAgent(t, srv.URL, root, permission.Full, ex, permission.Rules{})
	if err := a.Run(context.Background(), "first"); err != nil {
		t.Fatal(err)
	}
	if err := a.Run(context.Background(), "second"); err != nil {
		t.Fatal(err)
	}
	a.Reset()
	if err := a.Run(context.Background(), "third"); err != nil {
		t.Fatal(err)
	}
	reqs := seen()
	if len(reqs) != 3 {
		t.Fatalf("requests: %d", len(reqs))
	}
	sys1, sys3 := toolText(reqs[0].msgs[0]), toolText(reqs[2].msgs[0])
	if !strings.HasSuffix(sys1, "\n# Session start\nProject uses tabs.\n") || strings.Contains(sys1, "hookify") || strings.Contains(sys1, "rules loaded") {
		t.Fatalf("system prompt:\n%s", sys1)
	}
	if sys1 != sys3 {
		t.Fatalf("the system prompt changed after /new:\n%s\n---\n%s", sys1, sys3)
	}
	first := toolText(reqs[0].msgs[len(reqs[0].msgs)-1])
	if !strings.Contains(first, "[Kyro] The plugin hookify's session start says: rules loaded, run 1") {
		t.Fatalf("first message: %q", first)
	}
	if second := toolText(reqs[1].msgs[len(reqs[1].msgs)-1]); strings.Contains(second, "rules loaded") {
		t.Fatalf("told once a conversation: %q", second)
	}
	third := toolText(reqs[2].msgs[len(reqs[2].msgs)-1])
	if !strings.Contains(third, "rules loaded, run 2") {
		t.Fatalf("the hook runs again for the new conversation: %q", third)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "count")); strings.TrimSpace(string(b)) != "2" {
		t.Fatalf("the imported hook ran %q times", b)
	}
}
