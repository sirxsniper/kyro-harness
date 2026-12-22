package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

type seenReq struct {
	msgs  []provider.Message
	tools []string
}

// fakeModel is like fakeQwen but also records the tool names of each request.
func fakeModel(t *testing.T, replies []string) (*httptest.Server, func() []seenReq) {
	var mu sync.Mutex
	var seen []seenReq
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []provider.Message `json:"messages"`
			Tools    []provider.ToolDef `json:"tools"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		var names []string
		for _, td := range body.Tools {
			names = append(names, td.Function.Name)
		}
		mu.Lock()
		i := len(seen)
		seen = append(seen, seenReq{body.Messages, names})
		mu.Unlock()
		reply := "Done. Not verified: nothing to check."
		if i < len(replies) {
			reply = replies[i]
		}
		b, _ := json.Marshal(reply)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\n", b)
		fmt.Fprintf(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":100,\"completion_tokens\":5}}\n\n")
		fmt.Fprintf(w, "data: [DONE]\n\n")
	}))
	return srv, func() []seenReq {
		mu.Lock()
		defer mu.Unlock()
		return append([]seenReq(nil), seen...)
	}
}

func extAgent(t *testing.T, srvURL, root string, mode permission.Mode, ex *ext.Extensions, rules permission.Rules) (*Agent, *recUI) {
	ui := &recUI{}
	c := provider.New(srvURL, "")
	a := New(Config{
		Root: root, Main: Model{Provider: "fake", Client: c, Info: provider.ModelInfo{ID: "qwen3.8-flash-next", Context: 262144}},
		Mode: mode, Headless: true, System: "test system" + ex.Skills.Prompt(), Rules: rules,
		TmpDir: t.TempDir(), MemDir: t.TempDir(), Ext: ex,
	}, ui)
	return a, ui
}

func toolText(m provider.Message) string { return fmt.Sprint(m.Content) }

func TestExtensionsInTheLoop(t *testing.T) {
	sh := "/bin/sh"
	if runtime.GOOS == "windows" {
		var err error
		if sh, err = exec.LookPath("sh"); err != nil { // Git's
			t.Skip("hooks use sh")
		}
	}
	root := t.TempDir()
	skills := filepath.Join(root, "skills")
	os.MkdirAll(filepath.Join(skills, "greet"), 0o755)
	os.WriteFile(filepath.Join(skills, "greet", "SKILL.md"), []byte("---\nname: greet\ndescription: How to greet the team.\n---\nSay hello in Welsh: Shwmae.\n"), 0o644)

	ex := ext.New(root, "", sh)
	ex.Skills.Set(ext.FindSkills(skills, ""))
	ex.Hooks.Set(config.Hooks{
		SessionStart: []config.Hook{{Command: "echo Project uses tabs."}},
		PreTool:      []config.Hook{{Match: "run_shell_command", Command: "echo shell is off in this test >&2; exit 2"}},
		PostTool:     []config.Hook{{Match: "skill", Command: "echo skill loaded"}},
		ToolFailed:   []config.Hook{{Command: "echo failed: $KYRO_TOOL"}},
		Stop:         []config.Hook{{Command: "echo turn >> stopped.txt"}},
	})

	srv, seen := fakeModel(t, []string{
		call("skill", map[string]string{"name": "greet"}),
		call("run_shell_command", map[string]string{"command": "ls"}),
		call("read_file", map[string]string{"file_path": "no-such-file.txt"}),
		"Shwmae. Not verified: nothing changed.",
	})
	defer srv.Close()
	a, ui := extAgent(t, srv.URL, root, permission.Full, ex, permission.Rules{})
	if err := a.Run(context.Background(), "greet the team"); err != nil {
		t.Fatal(err)
	}
	reqs := seen()
	if len(reqs) != 4 {
		t.Fatalf("want 4 model calls, got %d", len(reqs))
	}
	if !contains(reqs[0].tools, "skill") {
		t.Fatalf("the skill tool was not offered: %v", reqs[0].tools)
	}
	sys := toolText(reqs[0].msgs[0])
	if !strings.Contains(sys, "- greet: How to greet the team.") || !strings.HasSuffix(sys, "\n# Session start\nProject uses tabs.\n") {
		t.Fatalf("system prompt:\n%s", sys)
	}
	skillMsg := reqs[1].msgs[len(reqs[1].msgs)-1]
	if skillMsg.Role != "tool" || !strings.Contains(toolText(skillMsg), "Say hello in Welsh") || !strings.HasSuffix(toolText(skillMsg), "\n\n[hook] skill loaded") {
		t.Fatalf("skill result: %q", toolText(skillMsg))
	}
	shellMsg := reqs[2].msgs[len(reqs[2].msgs)-1]
	if !strings.Contains(toolText(shellMsg), "Blocked by the user's hook: shell is off in this test") {
		t.Fatalf("hook block (even in Full mode): %q", toolText(shellMsg))
	}
	if s := toolText(reqs[3].msgs[len(reqs[3].msgs)-1]); !strings.HasSuffix(s, "\n\n[hook] failed: read_file") {
		t.Fatalf("tool_failed: %q", s)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "stopped.txt")); string(b) != "turn\n" {
		t.Fatalf("stop hook ran %q", b)
	}

	// A second turn: same system prompt, session_start not run again, stop again.
	if err := a.Run(context.Background(), "again"); err != nil {
		t.Fatal(err)
	}
	reqs = seen()
	if toolText(reqs[4].msgs[0]) != sys {
		t.Fatal("the system prompt changed between turns")
	}
	if strings.Count(toolText(reqs[4].msgs[0]), "Session start") != 1 {
		t.Fatal("session_start output added twice")
	}
	if b, _ := os.ReadFile(filepath.Join(root, "stopped.txt")); string(b) != "turn\nturn\n" {
		t.Fatalf("stop hook after the second turn: %q", b)
	}
	for _, e := range ui.events {
		if e.Kind == EvNotice && e.Level == "warn" && strings.Contains(e.Text, "hook") {
			t.Fatalf("unexpected hook notice: %s", e.Text)
		}
	}
}

func TestDeniedCallsSkipHooksAndFailuresAreNotices(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("hooks use sh")
	}
	root := t.TempDir()
	ex := ext.New(root, "", "/bin/sh")
	ex.Hooks.Set(config.Hooks{
		PreTool:  []config.Hook{{Match: "run_shell_command", Command: "touch shell-hook-ran"}, {Match: "glob", Command: "touch pre-ran"}},
		PostTool: []config.Hook{{Command: "echo broken >&2; exit 1"}},
	})
	srv, seen := fakeModel(t, []string{
		call("run_shell_command", map[string]string{"command": "rm -f nothing"}),
		call("glob", map[string]string{"pattern": "*.go"}),
	})
	defer srv.Close()
	a, ui := extAgent(t, srv.URL, root, permission.Full, ex, permission.Rules{Deny: []string{"run_shell_command(rm*)"}})
	if err := a.Run(context.Background(), "tidy"); err != nil {
		t.Fatal(err)
	}
	reqs := seen()
	if !strings.Contains(toolText(reqs[1].msgs[len(reqs[1].msgs)-1]), "never allowed") {
		t.Fatalf("deny rule: %v", reqs[1].msgs[len(reqs[1].msgs)-1].Content)
	}
	if _, err := os.Stat(filepath.Join(root, "shell-hook-ran")); err == nil {
		t.Fatal("a call a rule never allows must not reach the hooks")
	}
	// The glob call ran its pre hook and the failing post hook only
	// gave a notice; the tool result is intact.
	if _, err := os.Stat(filepath.Join(root, "pre-ran")); err != nil {
		t.Fatal("pre_tool hook did not run for the allowed call")
	}
	globMsg := reqs[2].msgs[len(reqs[2].msgs)-1]
	if strings.Contains(toolText(globMsg), "[hook]") || strings.Contains(toolText(globMsg), "broken") {
		t.Fatalf("a failing hook must not change the result: %q", toolText(globMsg))
	}
	found := false
	for _, e := range ui.events {
		if e.Kind == EvNotice && strings.Contains(e.Text, "post_tool") && strings.Contains(e.Text, "broken") {
			found = true
		}
	}
	if !found {
		t.Fatal("hook failure not shown as a notice")
	}
}
