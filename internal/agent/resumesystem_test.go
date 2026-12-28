package agent

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
)

// hookedClaude is an agent on Claude whose session_start hook prints the
// file hook.txt in root.
func hookedClaude(t *testing.T, url, root, system string) *Agent {
	ex := ext.New(root, "", "/bin/sh")
	ex.Hooks.Set(config.Hooks{SessionStart: []config.Hook{{Command: "cat " + filepath.Join(root, "hook.txt")}}})
	return New(Config{
		Root: root, Mode: permission.Full, Headless: true, System: system, Checks: []string{"true"},
		TmpDir: t.TempDir(), MemDir: t.TempDir(), Effort: "xhigh", Ext: ex,
		Main: Model{Provider: "anthropic", Client: provider.NewKind(provider.KindAnthropic, url+"/v1", "sk-ant-test"), Info: provider.ModelInfo{
			ID: "claude-opus-5-5", Context: 1000000, MaxOutput: 128000, Vision: true, ToolsNative: true, ReasoningSeparate: true,
			AdaptiveThinking: true, EffortLevels: []string{"low", "medium", "high", "xhigh", "max"},
		}},
	}, &recUI{})
}

// kyro -c on a later day, with the user's instructions and the session
// start hook's output changed since: the resumed request sends the stored
// signed thinking behind the system prompt it was made behind, byte for
// byte, and tells the model the new date and the changed parts in a note.
// Today's prompt takes over with the next new conversation.
func TestClaudeResumeKeepsTheSentSystem(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("hooks use sh")
	}
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "hook.txt"), []byte("Project uses tabs.\n"), 0o644)
	today := time.Now().Format(dateLayout)
	yesterday := time.Now().AddDate(0, 0, -1).Format(dateLayout)
	written := datedPrompt(SystemPrompt(root, "/bin/bash", "", "", "", ""), time.Now().AddDate(0, 0, -1)) // as an older Kyro wrote it yesterday
	if !strings.Contains(written, "date "+yesterday) {
		t.Fatalf("no date in the prompt: %s", written)
	}

	srv, bodies := fakeAnthropic(t, claudeReply("T1", "sig-1", "Hello.", "", "", [4]int{100, 0, 0, 30}))
	a := hookedClaude(t, srv.URL, root, written)
	log, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.SetLog(log)
	if err := a.Run(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	first, _ := json.Marshal(walk(bodies()[0], "system"))
	if !strings.Contains(string(first), "Project uses tabs.") {
		t.Fatalf("the hook's output is not in the prompt: %s", first)
	}
	log.Close()

	// The next day: kyro -c builds today's prompt with the user's new
	// instructions, and the hook now says something else.
	os.WriteFile(filepath.Join(root, "hook.txt"), []byte("Project uses spaces.\n"), 0o644)
	loaded, err := session.Load(log.Path)
	if err != nil {
		t.Fatal(err)
	}
	srv2, bodies2 := fakeAnthropic(t,
		claudeReply("T2", "sig-2", "Again.", "", "", [4]int{10, 0, 0, 5}),
		claudeReply("T3", "sig-3", "Fresh.", "", "", [4]int{10, 0, 0, 5}))
	b := hookedClaude(t, srv2.URL, root, SystemPrompt(root, "/bin/bash", "", "", "Answer in Welsh.", ""))
	l2, err := session.Append(log.Path)
	if err != nil {
		t.Fatal(err)
	}
	b.SetLog(l2)
	b.LoadMessages(loaded)
	if err := b.Run(context.Background(), "go on"); err != nil {
		t.Fatal(err)
	}
	resumed, _ := json.Marshal(walk(bodies2()[0], "system"))
	msgs, _ := json.Marshal(walk(bodies2()[0], "messages"))
	if !strings.Contains(string(msgs), `"signature":"sig-1"`) {
		t.Fatalf("the stored thinking is not sent again: %s", msgs)
	}
	if string(resumed) != string(first) {
		t.Errorf("the stored thinking goes behind another system prompt:\n written %s\n resumed %s", first, resumed)
	}
	for _, want := range []string{"Today's date is now " + today, "Answer in Welsh.", "Project uses spaces."} {
		if !strings.Contains(string(msgs), want) {
			t.Errorf("the model is not told %q: %s", want, msgs)
		}
	}

	// A new conversation starts with today's prompt, which is recorded.
	b.Reset()
	if err := b.Run(context.Background(), "something new"); err != nil {
		t.Fatal(err)
	}
	fresh, _ := walk(bodies2()[1], "system", 0, "text").(string)
	for _, want := range []string{"Answer in Welsh.", "\n# Session start\nProject uses spaces.\n"} {
		if !strings.Contains(fresh, want) {
			t.Errorf("the new conversation's prompt lacks %q: %s", want, fresh)
		}
	}
	if strings.Contains(fresh, yesterday) || strings.Contains(fresh, "date ") || strings.Contains(fresh, "tabs") || strings.Count(fresh, "# Session start") != 1 {
		t.Errorf("the new conversation's prompt: %s", fresh)
	}
	if m, _ := json.Marshal(walk(bodies2()[1], "messages")); !strings.Contains(string(m), "[Kyro] Today is "+today+".") {
		t.Errorf("the new conversation is not told today's date: %s", m)
	}
	l2.Close()
	if sent, ok := session.SentSystem(log.Path); !ok || sent != fresh {
		t.Errorf("the log does not hold the prompt last sent: %v %.120q", ok, sent)
	}
}

// A conversation with no signed thinking in it starts again with today's
// prompt: there is nothing to keep it for.
func TestResumeWithoutThinkingTakesTodaysSystem(t *testing.T) {
	srv, bodies := fakeAnthropic(t, claudeReply("", "", "Hello.", "", "", [4]int{10, 0, 0, 5}))
	a, _ := claudeAgent(t, srv.URL, &recUI{})
	log, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	log.System("the old prompt")
	log.Message(provider.Message{Role: "user", Content: "hi"})
	log.Message(provider.Message{Role: "assistant", Content: "Hello."})
	log.Close()
	loaded, _ := session.Load(log.Path)
	l2, _ := session.Append(log.Path)
	a.SetLog(l2)
	t.Cleanup(l2.Close)
	a.LoadMessages(loaded)
	if err := a.Run(context.Background(), "go on"); err != nil {
		t.Fatal(err)
	}
	if got := walk(bodies()[0], "system", 0, "text"); got != "test system" {
		t.Errorf("system %v", got)
	}
}
