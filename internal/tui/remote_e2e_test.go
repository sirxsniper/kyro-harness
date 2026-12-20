package tui

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/signin"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Remote control against a real Kyro console, driven from the console's
// own test kit: KYRO_E2E names a file with the console's address and a
// device sign-in (access and refresh tokens) made through the real device
// grant. The console's page side answers what this side opens: a
// permission box, a message while Kyro works, /mode and its picker, a
// question. The console must refuse none of Kyro's frames.
func TestRemoteAgainstTheConsole(t *testing.T) {
	path := os.Getenv("KYRO_E2E")
	if path == "" {
		t.Skip("KYRO_E2E is not set: run from the console's test kit")
	}
	var cfg struct {
		Base, Access, Refresh string
	}
	b, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(b, &cfg) != nil {
		t.Fatalf("KYRO_E2E: %v", err)
	}
	t.Setenv("KYRO_HOME", t.TempDir())
	br := NewBridge()
	a := agent.New(agent.Config{Root: t.TempDir(), Main: agent.Model{Provider: "kyro", Client: provider.New(cfg.Base+"/v1", ""), Info: provider.ModelInfo{ID: "kyro", Context: 262144}}}, br)
	s := &config.Settings{Providers: []config.Provider{{Name: "kyro", Kind: "openai", BaseURL: cfg.Base + "/v1", Preset: kyroPreset}}}
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: s, MemDir: t.TempDir(), Version: "v0.1.66"})
	m.bridge = br
	m.Update(teaSize(120, 40))
	t.Cleanup(func() { m.rcQuit() })
	if _, err := signin.Save("kyro", &signin.Stored{Console: cfg.Base, TokenURL: cfg.Base + "/oauth/token", RevokeURL: cfg.Base + "/oauth/revoke",
		Access: cfg.Access, AccessUntil: time.Now().Add(50 * time.Minute), Refresh: cfg.Refresh, RefreshUntil: time.Now().Add(24 * time.Hour), SignedIn: time.Now()}); err != nil {
		t.Fatal(err)
	}
	long := func(what string, done func() bool) {
		t.Helper()
		deadline := time.Now().Add(90 * time.Second)
		tick := time.Now()
		for !done() {
			select {
			case msg := <-br.q:
				m.Update(msg)
			case <-time.After(20 * time.Millisecond):
			}
			if time.Since(tick) > 100*time.Millisecond {
				tick = time.Now()
				m.Update(rcTickMsg{})
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: not within 90s (remote %+v)", what, m.rc.status)
			}
		}
	}
	m.say("Kyro Code end-to-end test", "info")
	m.slash("/remote-control")
	long("connected", func() bool { return m.rc.shownAt != "" })
	t.Logf("remote at %s", m.rc.shownAt)

	// A turn's worth of items: a message, reasoning, a reply, a call with
	// a picture, a notice, a task list.
	m.rcUser("Fix the login retry", "", false, false)
	for _, e := range []agent.Event{
		{Kind: agent.EvReasoning, Text: "The loop has no cap."},
		{Kind: agent.EvText, Text: "Let me look at **the retry loop**."},
		{Kind: agent.EvReplyDone},
		{Kind: agent.EvToolArgs, Tool: "screenshot", CallID: "call_e2e_1", Size: 40},
		{Kind: agent.EvToolStart, Tool: "screenshot", CallID: "call_e2e_1", Summary: "http://localhost:5173", Args: map[string]any{"url": "http://localhost:5173", "width": 1280, "file-name": "x"}},
		{Kind: agent.EvToolEnd, Tool: "screenshot", CallID: "call_e2e_1", Summary: "http://localhost:5173", Display: "1280×800", Output: "saved", Took: 1500 * time.Millisecond,
			Images: []tools.Image{{MIME: "image/png", Data: tinyPNG, Note: "the login page"}}},
		{Kind: agent.EvToolStart, Tool: "edit", CallID: "call_e2e_2", Summary: "src/auth/retry.ts", Args: map[string]any{"path": "src/auth/retry.ts", "old": "while (true)", "new": "for (let i = 0; i < MAX; i++)"}},
		{Kind: agent.EvToolEnd, Tool: "edit", CallID: "call_e2e_2", Summary: "src/auth/retry.ts", Display: "+1 -1", Diff: "-12 while (true)\n+12 for (let i = 0; i < MAX; i++)"},
		{Kind: agent.EvNotice, Text: "Checks failing", Level: "warn"},
	} {
		m.Update(evMsg(e))
	}

	// A permission box, answered on the page.
	reply := make(chan agent.PermissionAnswer, 1)
	m.Update(permMsg{req: agent.PermissionRequest{Tool: "run_shell_command", Summary: "npm test -- auth", Args: map[string]any{"command": "npm test -- auth"},
		Verdict: permission.Verdict{Category: permission.CatShell, Reason: "runs a command"}, Remember: "`npm test`"}, reply: reply})
	var answer agent.PermissionAnswer
	long("the page's answer to the permission box", func() bool {
		select {
		case answer = <-reply:
			return true
		default:
			return false
		}
	})
	if !answer.Allow {
		t.Fatalf("permission answer: %+v", answer)
	}
	// Messages while Kyro works: told, the second with a picture and a
	// pasted text the page uploaded, which Kyro downloads first.
	m.running, m.agentTurn = true, true
	long("the page's messages", func() bool { return len(m.told) >= 2 })
	m.running, m.agentTurn = false, false
	last := m.told[len(m.told)-1].box
	if !strings.Contains(last, "@") || !strings.Contains(last, "[pasted text") {
		t.Fatalf("the message with files: %q", last)
	}
	for _, w := range strings.Fields(last) {
		if strings.HasPrefix(w, "@") {
			p := strings.Trim(strings.TrimPrefix(w, "@"), "\"")
			if b, err := os.ReadFile(p); err != nil || len(b) != len(tinyPNG) {
				t.Fatalf("the picture at %s: %v", p, err)
			}
		}
	}
	// /mode from the page, and its picker answered there.
	long("the mode the page picked", func() bool { return m.a.Mode() == permission.Auto })
	// A question with a document.
	ans := make(chan string, 1)
	m.Update(askMsg{q: tools.Question{Text: "Approve the plan?", Header: "Plan", Show: "# Plan\n1. Cap the retries", Options: []string{"Approve", "Change it"}, Recommended: 0}, reply: ans})
	var got string
	long("the page's answer to the question", func() bool {
		select {
		case got = <-ans:
			return true
		default:
			return false
		}
	})
	if got != "Approve" {
		t.Fatalf("question answer: %q", got)
	}
	m.Update(rcTickMsg{})
	time.Sleep(500 * time.Millisecond)
	long("the last events acked", func() bool { return true })
	if n := m.rc.status.BadFrames; n > 0 {
		log, _ := os.ReadFile(config.Path("logs", "remote.log"))
		var bad []string
		for _, l := range strings.Split(string(log), "\n") {
			if strings.Contains(l, "bad frame") {
				bad = append(bad, l)
			}
		}
		t.Fatalf("the console refused %d frames:\n%s", n, strings.Join(bad, "\n"))
	}
	m.slash("/remote-control off")
	t.Log("done")
}

// tinyPNG is a 1x1 PNG.
var tinyPNG = []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52, 0x00, 0x00, 0x00, 0x01,
	0x00, 0x00, 0x00, 0x01, 0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4, 0x89, 0x00, 0x00, 0x00, 0x0d, 0x49, 0x44, 0x41, 0x54, 0x78,
	0x9c, 0x63, 0xf8, 0xcf, 0xc0, 0xf0, 0x1f, 0x00, 0x05, 0x00, 0x01, 0xff, 0x89, 0x99, 0x3d, 0x1d, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45,
	0x4e, 0x44, 0xae, 0x42, 0x60, 0x82}
