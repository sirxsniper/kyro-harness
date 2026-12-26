package tui

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/remote"
	"github.com/sirxsniper/kyro-harness/internal/remote/remotetest"
	"github.com/sirxsniper/kyro-harness/internal/signin"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

const rcToken = "kyro_at_0000000000000000000000000000000000000000r1"

// rcModel is a screen with a Kyro console server signed in to the fake
// console c, and the bridge its link reports through.
func rcModel(t *testing.T, c *remotetest.Console) (*model, *Bridge) {
	t.Helper()
	t.Setenv("KYRO_HOME", t.TempDir())
	b := NewBridge()
	cl := provider.New("http://127.0.0.1:1", "")
	a := agent.New(agent.Config{Root: t.TempDir(), Main: agent.Model{Provider: "kyro", Client: cl, Info: provider.ModelInfo{ID: "kyro", Context: 262144}}}, b)
	s := &config.Settings{}
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: s, MemDir: t.TempDir(), Version: "v0.1.66"})
	m.bridge = b
	m.Update(teaSize(120, 40))
	if c != nil {
		s.Providers = []config.Provider{{Name: "kyro", Kind: "openai", BaseURL: c.Base() + "/v1", Preset: kyroPreset}}
		u := c.Base()
		if _, err := signin.Save("kyro", &signin.Stored{Console: u, TokenURL: u + "/oauth/token", RevokeURL: u + "/oauth/revoke",
			Access: rcToken, AccessUntil: time.Now().Add(time.Hour), Refresh: "kyro_rt_000000000000000000000000000000000000000000r1",
			RefreshUntil: time.Now().Add(24 * time.Hour), SignedIn: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { m.rcQuit() })
	return m, b
}

// pump takes what the link reports into the screen until done holds.
func pump(t *testing.T, m *model, b *Bridge, what string, done func() bool) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	tick := time.Now()
	for !done() {
		select {
		case msg := <-b.q:
			m.Update(msg)
		case <-time.After(20 * time.Millisecond):
		}
		if time.Since(tick) > 100*time.Millisecond {
			tick = time.Now()
			m.Update(rcTickMsg{})
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: not within 8s (remote status %+v)", what, m.rc.status)
		}
	}
}

// printedPlain is everything the screen printed, without colours.
func printedPlain(m *model) string {
	var out []string
	for _, b := range m.printed {
		if s := b(120); s != hiddenBlock {
			out = append(out, ansi.Strip(s))
		}
	}
	return strings.Join(out, "\n")
}

// ackFor waits for the result of command id.
func ackFor(t *testing.T, m *model, b *Bridge, c *remotetest.Console, id string) map[string]any {
	t.Helper()
	var got map[string]any
	pump(t, m, b, "the result of "+id, func() bool {
		for _, f := range c.All() {
			if f["type"] == "command_ack" && f["command_id"] == id {
				got = f
				return true
			}
		}
		return false
	})
	return got
}

// Remote control needs the Kyro account sign-in: with an API key it says
// so and nothing connects; with no Kyro console it says how to sign in.
func TestRemoteControlNeedsTheAccountSignIn(t *testing.T) {
	m, _ := rcModel(t, nil)
	m.slash("/remote-control")
	if m.rcOn() || !strings.Contains(printedPlain(m), "sign in to it with kyro login") {
		t.Fatalf("no console: %q", printedPlain(m))
	}
	m.o.Settings.Providers = []config.Provider{{Name: "kyro", Kind: "openai", BaseURL: "https://kyro.example/v1", Preset: kyroPreset, KeyName: "kyro"}}
	m.slash("/remote-control")
	if m.rcOn() || !strings.Contains(printedPlain(m), "Remote control needs the Kyro account sign-in") || !strings.Contains(printedPlain(m), "kyro login") {
		t.Fatalf("an API key: %q", printedPlain(m))
	}
}

// The whole way through the fake console: /remote-control connects with
// the account's access token, shows the page's address with a QR code,
// sends the transcript and the state; a call's events make one tool_call
// item with its full input and output; a permission box is a prompt the
// page answers through the box's own path; a command that opens a picker
// answers with the prompt; a setting changes through its setter; a message
// while Kyro works is told to it without touching the terminal's box; a
// message starting with / is never run as a command; Stop gives the unread
// messages back to the page; /remote-control off says bye.
func TestRemoteControlEndToEnd(t *testing.T) {
	c := remotetest.New(t, rcToken)
	m, b := rcModel(t, c)
	m.say("Hello from before remote control", "info")
	m.slash("/remote-control")
	if !m.rcOn() {
		t.Fatalf("not on: %q", printedPlain(m))
	}
	pump(t, m, b, "connected", func() bool { return m.rc.shownAt != "" })
	shown := printedPlain(m)
	url := c.Base() + "/remote/" + remotetest.RemoteID
	if !strings.Contains(shown, url) || !strings.Contains(shown, "▀▀▀") {
		t.Fatalf("the address and its QR code: %q", shown)
	}
	if h := c.Handshakes()[0]; h.Get("Authorization") != "Bearer "+rcToken {
		t.Fatalf("credential: %q", h.Get("Authorization"))
	}
	snap := c.Next("snapshot", 5*time.Second)
	if !strings.Contains(stripJSON(snap), "Hello from before remote control") {
		t.Fatalf("the snapshot holds what came before: %v", snap["items"])
	}
	pump(t, m, b, "state", func() bool { return c.StatePart("commands") != nil && c.StatePart("controls") != nil })
	cmds := stripJSON(c.StatePart("commands"))
	if !strings.Contains(cmds, `"compact"`) || strings.Contains(cmds, `"exit"`) || strings.Contains(cmds, `"copy"`) || strings.Contains(cmds, `"remote-control"`) {
		t.Fatalf("commands: %s", cmds)
	}

	// One call: written, running with its whole input, done with its whole output.
	m.Update(evMsg(agent.Event{Kind: agent.EvToolArgs, Tool: "run_shell_command", CallID: "call_1", Size: 20}))
	m.Update(evMsg(agent.Event{Kind: agent.EvToolStart, Tool: "run_shell_command", CallID: "call_1", Summary: "npm test", Args: map[string]any{"command": "npm test -- auth", "timeout": 120}}))
	m.Update(evMsg(agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", CallID: "call_1", Summary: "npm test", Display: "exit 1 · 3.2s", Output: "FAIL auth.test.ts", IsError: true, Took: 3200 * time.Millisecond}))
	pump(t, m, b, "the call done", func() bool {
		it := c.ItemNow("t.call_1")
		return it != nil && it["fields"].(map[string]any)["status"] == "error"
	})
	call := c.ItemNow("t.call_1")["fields"].(map[string]any)
	if call["result"] != "FAIL auth.test.ts" || call["input"].(map[string]any)["command"] != "npm test -- auth" || call["exit_code"].(float64) != 1 || call["duration_ms"].(float64) != 3200 {
		t.Fatalf("call: %v", call)
	}

	// A permission box, answered on the page.
	reply := make(chan agent.PermissionAnswer, 1)
	m.Update(permMsg{req: agent.PermissionRequest{Tool: "run_shell_command", Summary: "rm -rf build/", Args: map[string]any{"command": "rm -rf build/"},
		Verdict: permission.Verdict{Category: permission.CatShell, Reason: "deletes files"}}, reply: reply})
	pid := m.rc.ask.id
	pump(t, m, b, "the permission item", func() bool { return c.ItemNow(pid) != nil })
	perm := c.ItemNow(pid)
	if perm["kind"] != "permission" || !strings.Contains(stripJSON(perm), `"always"`) || !strings.Contains(stripJSON(perm), "rm -rf build/") {
		t.Fatalf("permission: %v", perm)
	}
	c.Command("answer", "cmd-perm", map[string]any{"request_id": pid, "option_id": "once"})
	ack := ackFor(t, m, b, c, "cmd-perm")
	if ack["status"] != "accepted" || ack["what"] != "answered" {
		t.Fatalf("ack: %v", ack)
	}
	select {
	case a := <-reply:
		if !a.Allow || a.Always {
			t.Fatalf("answer: %+v", a)
		}
	default:
		t.Fatal("the box was not answered")
	}
	pump(t, m, b, "settled", func() bool {
		f := c.ItemNow(pid)["fields"].(map[string]any)
		r, _ := f["resolved"].(map[string]any)
		return r != nil && r["by"] == "remote" && r["command_id"] == "cmd-perm" && r["option_id"] == "once"
	})

	// A command that opens a picker; the page picks Auto.
	c.Command("run_command", "cmd-mode", map[string]any{"name": "mode"})
	ack = ackFor(t, m, b, c, "cmd-mode")
	if ack["status"] != "prompt" || ack["prompt_id"] == nil {
		t.Fatalf("mode picker: %v", ack)
	}
	c.Command("answer", "cmd-auto", map[string]any{"request_id": ack["prompt_id"], "option_id": "i1"})
	ackFor(t, m, b, c, "cmd-auto")
	if m.a.Mode() != permission.Auto {
		t.Fatalf("mode: %v", m.a.Mode())
	}
	// A setting through its setter.
	c.Command("set_control", "cmd-set", map[string]any{"name": "mode", "value": "bypass"})
	if ack := ackFor(t, m, b, c, "cmd-set"); ack["status"] != "accepted" || m.a.Mode() != permission.Full {
		t.Fatalf("set_control: %v, mode %v", ack, m.a.Mode())
	}

	// While Kyro works: told, never a command, the box left alone.
	m.ta.SetValue("half a sentence in the terminal")
	m.running, m.agentTurn = true, true
	c.Command("send_message", "cmd-told", map[string]any{"text": "also check the logs"})
	if ack := ackFor(t, m, b, c, "cmd-told"); ack["what"] != "told" {
		t.Fatalf("told: %v", ack)
	}
	c.Command("send_message", "cmd-slash", map[string]any{"text": "/new please"})
	if ack := ackFor(t, m, b, c, "cmd-slash"); ack["what"] != "told" {
		t.Fatalf("a message starting with / is a message: %v", ack)
	}
	if m.a.InboxLen() != 2 || m.ta.Value() != "half a sentence in the terminal" {
		t.Fatalf("inbox %d, box %q", m.a.InboxLen(), m.ta.Value())
	}
	if !strings.Contains(printedPlain(m), "from the console (Safari on iPhone)") {
		t.Fatal("the terminal says where the message came from")
	}
	// Stop: the unread messages go back to the page.
	c.Command("stop", "cmd-stop", nil)
	ack = ackFor(t, m, b, c, "cmd-stop")
	if ack["what"] != "stopping" || !strings.Contains(stripJSON(ack["text"]), "also check the logs") || m.ta.Value() != "half a sentence in the terminal" {
		t.Fatalf("stop: %v, box %q", ack, m.ta.Value())
	}
	m.running, m.agentTurn = false, false

	// Off: bye, and the link ends.
	cmd := m.cmdRemote("off")
	for _, msg := range quickMsgs(cmd) {
		_ = msg
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		found := false
		for _, f := range c.All() {
			found = found || f["type"] == "bye"
		}
		if found {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if m.rcOn() {
		t.Fatal("still on")
	}
	bye := false
	for _, f := range c.All() {
		bye = bye || f["type"] == "bye" && f["why"] == "off"
	}
	if !bye {
		t.Fatal("no bye")
	}
}

// Signing out of the server ends remote control first, with a bye.
func TestSigningOutEndsRemoteControl(t *testing.T) {
	c := remotetest.New(t, rcToken)
	m, b := rcModel(t, c)
	m.slash("/remote-control")
	pump(t, m, b, "connected", func() bool { return m.rc.shownAt != "" })
	cmd := m.signOut("kyro")
	if m.rcOn() || agent.Mirrored() {
		t.Fatal("remote control still on after the sign-out began")
	}
	done := make(chan struct{})
	go func() { cmd(); close(done) }()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("the sign-out did not end")
	}
	bye := false
	for _, f := range c.All() {
		bye = bye || f["type"] == "bye"
	}
	if !bye {
		t.Fatal("the remote ended without a bye")
	}
}

// The main flows make items of their own kinds: a reply, its reasoning,
// calls, notices, a turn's end, a question and its document; nothing of
// them falls back to plain text, so a new line the screen prints cannot
// quietly lose its structure.
func TestMainFlowsHaveTheirOwnItems(t *testing.T) {
	m, _ := rcModel(t, nil)
	m.startTurn("Fix the login retry")
	for _, e := range []agent.Event{
		{Kind: agent.EvReasoning, Text: "Looking at the loop."},
		{Kind: agent.EvText, Text: "The retry never stops: "},
		{Kind: agent.EvText, Text: "it has no cap.\n\n"},
		{Kind: agent.EvReplyDone},
		{Kind: agent.EvToolStart, Tool: "edit", CallID: "c9", Summary: "src/auth/retry.ts", Args: map[string]any{"path": "src/auth/retry.ts"}},
		{Kind: agent.EvToolEnd, Tool: "edit", CallID: "c9", Summary: "src/auth/retry.ts", Display: "+3 -1", Diff: "+12 const MAX = 3\n-12 while (true)"},
		{Kind: agent.EvNotice, Text: "Checks failing", Level: "warn"},
		{Kind: agent.EvTurnEnd, Evidence: []string{"npm test"}},
	} {
		m.Update(evMsg(e))
	}
	m.Update(askMsg{q: tools.Question{Text: "Approve the plan?", Header: "Plan", Show: "# Plan\n1. Cap it", Options: []string{"Yes", "No"}, Recommended: 0}, reply: make(chan string, 1)})
	kinds := map[string]int{}
	for _, it := range m.mirror().Items() {
		kinds[it.Kind]++
		if it.Kind == "command_output" {
			t.Errorf("a main flow fell back to text: %v", it.Fields)
		}
	}
	for _, k := range []string{"user_message", "reasoning", "assistant_message", "tool_call", "notice", "turn_end", "document", "question"} {
		if kinds[k] == 0 {
			t.Errorf("no %s item: %v", k, kinds)
		}
	}
	var q remote.Item
	for _, it := range m.mirror().Items() {
		if it.Kind == "question" {
			q = it
		}
	}
	if q.Fields["document"] == nil || q.Fields["header"] != "Plan" {
		t.Fatalf("question: %v", q.Fields)
	}
	for _, it := range m.mirror().Items() {
		if it.Kind == "tool_call" && (it.Fields["diff_format"] != "numbered" || it.Fields["added"] != 1 || it.Fields["removed"] != 1) {
			t.Fatalf("edit: %v", it.Fields)
		}
	}
}

// Stopping a turn says "Stopping…" while it stops; once the turn has
// ended (its end says Stopped, and the line after it what to do), that
// line goes: the conversation says the stop once, not three times.
func TestStoppingLineGoesWhenTheTurnEnds(t *testing.T) {
	m, _ := rcModel(t, nil)
	m.startTurn("Write a long story")
	m.Update(evMsg(agent.Event{Kind: agent.EvText, Text: "Once upon a time"}))
	m.stop()
	notices := func() (out []string) {
		for _, it := range m.mirror().Items() {
			if it.Kind == "notice" {
				out = append(out, fmt.Sprint(it.Fields["text"]))
			}
		}
		return out
	}
	if n := notices(); !slices.Contains(n, "Stopping…") {
		t.Fatalf("while it stops: %q", n)
	}
	m.Update(evMsg(agent.Event{Kind: agent.EvTurnEnd}))
	n := notices()
	if slices.Contains(n, "Stopping…") || !slices.Contains(n, "Stopped. Tell Kyro what to do differently.") {
		t.Fatalf("after the turn: %q", n)
	}
	var end remote.Item
	for _, it := range m.mirror().Items() {
		if it.Kind == "turn_end" {
			end = it
		}
	}
	if end.Fields["outcome"] != "stopped" {
		t.Fatalf("the turn's end: %v", end.Fields)
	}
}

// A reply Kyro asked for again (its "Checked:" block last) comes back whole:
// the one before it is marked a draft, so a page folds it instead of
// showing the summary twice; a reply of the turn before is never marked.
func TestTheReplyAskedForAgainMakesTheFirstADraft(t *testing.T) {
	m, _ := rcModel(t, nil)
	replies := func() (out []remote.Item) {
		for _, it := range m.mirror().Items() {
			if it.Kind == "assistant_message" {
				out = append(out, it)
			}
		}
		return out
	}
	m.startTurn("What is 2 + 2?")
	m.Update(evMsg(agent.Event{Kind: agent.EvText, Text: "4"}))
	m.Update(evMsg(agent.Event{Kind: agent.EvReplyDone}))
	m.Update(evMsg(agent.Event{Kind: agent.EvTurnEnd}))
	m.startTurn("Add multiply to calc.py")
	m.Update(evMsg(agent.Event{Kind: agent.EvDraft})) // nothing of this turn to mark yet
	m.Update(evMsg(agent.Event{Kind: agent.EvText, Text: "Added multiply.\n\nChecked: python test_calc.py passed.\n\nThe changes are uncommitted."}))
	m.Update(evMsg(agent.Event{Kind: agent.EvReplyDone}))
	m.Update(evMsg(agent.Event{Kind: agent.EvText, Text: "Added multiply. The changes are uncommitted.\n\nChecked: python test_calc.py passed."}))
	m.Update(evMsg(agent.Event{Kind: agent.EvReplyDone}))
	m.Update(evMsg(agent.Event{Kind: agent.EvDraft}))
	m.Update(evMsg(agent.Event{Kind: agent.EvTurnEnd}))
	r := replies()
	if len(r) != 3 {
		t.Fatalf("replies: %v", r)
	}
	if r[0].Fields["draft"] != nil || r[2].Fields["draft"] != nil || r[1].Fields["draft"] != true {
		t.Fatalf("only the first reply of the second turn is a draft: %v / %v / %v", r[0].Fields, r[1].Fields, r[2].Fields)
	}
}

// A page's messages Kyro has not read yet (told for its next step, kept for
// after this turn) show in the conversation while they wait; taken back,
// they go from it, while one Kyro already read stays: a page never shows as
// sent what Kyro never read.
func TestTakenBackMessagesLeaveTheConversation(t *testing.T) {
	m, _ := rcModel(t, nil)
	m.startTurn("Write a long story")
	users := func() (out []string) {
		for _, it := range m.mirror().Items() {
			if it.Kind == "user_message" {
				out = append(out, fmt.Sprint(it.Fields["text"]))
			}
		}
		return out
	}
	m.deliver("read the readme first", &rcDeliver{res: &rcResult{id: "a"}})
	m.a.TakeInbox() // Kyro read it at its next step: the inbox is empty again
	m.deliver("check the tests too", &rcDeliver{res: &rcResult{id: "b"}})
	m.deliver("then commit it", &rcDeliver{res: &rcResult{id: "c"}, afterTurn: true})
	want := []string{"Write a long story", "read the readme first", "check the tests too", "then commit it"}
	if got := users(); !slices.Equal(got, want) {
		t.Fatalf("while they wait: %q", got)
	}
	back := m.takeBack()
	if !strings.Contains(back, "check the tests too") || !strings.Contains(back, "then commit it") || strings.Contains(back, "readme") {
		t.Fatalf("taken back: %q", back)
	}
	if got := users(); !slices.Equal(got, want[:2]) {
		t.Fatalf("after the take back: %q", got)
	}
	// Sent again after this turn and sent on when the turn ends: it stays.
	m.deliver("then commit it", &rcDeliver{res: &rcResult{id: "d"}, afterTurn: true})
	if next := m.takeQueued(); next != "then commit it" {
		t.Fatalf("sent on: %q", next)
	}
	if m.takeBack() != "" || len(users()) != 3 {
		t.Fatalf("a message sent on is not taken back: %q", users())
	}
}

// A command the screen does not know is refused; a page cannot quit Kyro.
func TestRemoteRefusesWhatOnlyTheTerminalDoes(t *testing.T) {
	m, _ := rcModel(t, nil)
	m.rc.link = &remote.Link{} // on, for the commands; nothing is sent
	defer func() { m.rc.link = nil }()
	for _, name := range []string{"exit", "quit", "copy", "terminal-setup", "remote-control"} {
		res := &rcResult{id: "x"}
		m.rcRun(rcCmdMsg{Type: "run_command", ID: "x", Name: name}, res)
		if !res.refused {
			t.Fatalf("/%s from a page", name)
		}
	}
	res := &rcResult{id: "y"}
	m.rc.cmd.res = res
	m.rcRun(rcCmdMsg{Type: "run_command", ID: "y", Name: "nosuch"}, res)
	m.rc.cmd.res = nil
	if !res.refused {
		t.Fatal("an unknown command is refused")
	}
}

// stripJSON is a frame's value as text, for a quick look.
func stripJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// A permission box for a file here carries the change as the box shows it:
// the page sees the lines a write or an edit would make, not only its
// arguments.
func TestPermissionBoxCarriesTheChange(t *testing.T) {
	m, _ := rcModel(t, nil)
	if err := os.WriteFile(filepath.Join(m.o.Root, "hello.txt"), []byte("hello from remote\nline two\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	preview := func(r agent.PermissionRequest) map[string]any {
		t.Helper()
		m.Update(permMsg{req: r, reply: make(chan agent.PermissionAnswer, 1)})
		var pv map[string]any
		for _, it := range m.mirror().Items() {
			if it.Kind == "permission" && it.Fields["tool"] == r.Tool {
				pv, _ = it.Fields["preview"].(map[string]any)
			}
		}
		if pv == nil {
			t.Fatalf("%s: no preview in the permission item", r.Tool)
		}
		m.perm = nil
		return pv
	}
	pv := preview(agent.PermissionRequest{Tool: "edit", Summary: "hello.txt", Args: map[string]any{"file_path": "hello.txt", "old_string": "hello from remote", "new_string": "hello from the page"},
		Verdict: permission.Verdict{Category: permission.CatEdit, Reason: "edits files"}})
	diff, _ := pv["diff"].(string)
	if pv["path"] != "hello.txt" || pv["added"] != 1 || pv["removed"] != 1 || pv["new_file"] != false || !strings.Contains(diff, "hello from the page") || !strings.Contains(diff, "hello from remote") {
		t.Fatalf("edit preview: %v", pv)
	}
	pv = preview(agent.PermissionRequest{Tool: "write_file", Summary: "new.txt", Args: map[string]any{"file_path": "new.txt", "content": "one\ntwo\n"},
		Verdict: permission.Verdict{Category: permission.CatEdit, Reason: "edits files"}})
	if pv["new_file"] != true || pv["added"] != 2 || !strings.Contains(pv["diff"].(string), "two") {
		t.Fatalf("write preview: %v", pv)
	}
}

// The thought ends where the answer starts, as on the screen: a long
// answer after a moment's thought does not count as thinking.
func TestReasoningEndsWhereTheAnswerStarts(t *testing.T) {
	m, _ := rcModel(t, nil)
	m.startTurn("Count slowly")
	m.Update(evMsg(agent.Event{Kind: agent.EvReasoning, Text: "A long answer, slowly."}))
	m.Update(evMsg(agent.Event{Kind: agent.EvText, Text: "1 2 3"}))
	time.Sleep(300 * time.Millisecond)
	m.Update(evMsg(agent.Event{Kind: agent.EvText, Text: " 4 5 6"}))
	m.Update(evMsg(agent.Event{Kind: agent.EvReplyDone}))
	n := 0
	for _, it := range m.mirror().Items() {
		if it.Kind != "reasoning" {
			continue
		}
		n++
		took, ok := it.Fields["took_ms"].(int64)
		if it.Fields["done"] != true || !ok || took >= 250 {
			t.Fatalf("reasoning: %v, want done at the answer's first words", it.Fields)
		}
	}
	if n != 1 {
		t.Fatalf("%d reasoning items", n)
	}
}

// The machine goes to the page as the header shows it: whole percents, the
// GPU's memory, memory in steps so an idle session sends no state, and no
// figure that is not known.
func TestMachineState(t *testing.T) {
	mc := rcMachine(hwInfo{CPU: "Ryzen", Threads: 32, CPUPct: 3.86, MemUsed: 12605661184, MemTotal: 102145519616,
		GPU: "RTX 5090", GPUPct: 0.4, GPUMemUsed: 1617952768, GPUMemTotal: 34190917632, OS: "Windows 11"})
	if mc["cpu_load"] != 4.0 || mc["gpu_load"] != 0.0 || mc["gpu_mem_total"] != uint64(34190917632) || mc["gpu_mem_used"].(uint64)%(100<<20) != 0 {
		t.Fatalf("machine: %v", mc)
	}
	a := rcMachine(hwInfo{CPU: "Ryzen", CPUPct: 2, MemUsed: 12605661184, MemTotal: 1})
	b := rcMachine(hwInfo{CPU: "Ryzen", CPUPct: 2, MemUsed: 12605661184 + 4<<20, MemTotal: 1})
	if a["ram_used"] != b["ram_used"] {
		t.Fatalf("4 MiB more changes the state: %v vs %v", a["ram_used"], b["ram_used"])
	}
	u := rcMachine(hwInfo{CPU: "Ryzen", CPUPct: -1, GPU: "GPU", GPUPct: -1})
	for _, k := range []string{"cpu_load", "gpu_load", "ram_used", "gpu_mem_used", "host", "gpus"} {
		if _, ok := u[k]; ok {
			t.Fatalf("%s sent while unknown: %v", k, u)
		}
	}
}

// Every GPU nvidia-smi lists is in the machine part, one row each, with
// the computer's name (design spec 5g: one row per GPU, "MATRIX · Windows
// 11"); the first is still the header's GPU.
func TestMachineStateHasEveryGPUAndTheHost(t *testing.T) {
	gpus := parseGPUs("NVIDIA GeForce RTX 5090, 19456, 32607, 72\nNVIDIA GeForce RTX 5060 Ti, 3072, 16311, [N/A]\n")
	if len(gpus) != 2 || gpus[0].Name != "RTX 5090" || gpus[1].Name != "RTX 5060 Ti" || gpus[0].Pct != 72 || gpus[1].Pct != -1 || gpus[1].MemTotal != 16311<<20 {
		t.Fatalf("gpus = %+v", gpus)
	}
	mc := rcMachine(hwInfo{Host: "MATRIX", OS: "Windows 11", CPU: "Ryzen", CPUPct: -1, GPU: gpus[0].Name, GPUPct: gpus[0].Pct, GPUs: gpus})
	rows, _ := mc["gpus"].([]any)
	if mc["host"] != "MATRIX" || len(rows) != 2 || mc["gpu"] != "RTX 5090" {
		t.Fatalf("machine = %v", mc)
	}
	if second := rows[1].(map[string]any); second["name"] != "RTX 5060 Ti" || second["mem_total"] != uint64(16311<<20) {
		t.Fatalf("the second GPU = %v", second)
	} else if _, ok := second["load"]; ok {
		t.Fatalf("an unknown load sent: %v", second)
	}
}

// Stop from the page does what ctrl+c does on a box: the permission box or
// the question on screen goes unanswered with the turn, so neither the
// screen nor the page keeps a box that nothing waits for any more.
func TestStopFromThePageAnswersTheBoxOnScreen(t *testing.T) {
	m, _ := rcModel(t, nil)
	m.running, m.agentTurn = true, true
	reply := make(chan agent.PermissionAnswer, 1)
	m.Update(permMsg{req: agent.PermissionRequest{Tool: "edit", Summary: "hello.txt", Args: map[string]any{"file_path": "hello.txt", "old_string": "a", "new_string": "b"},
		Verdict: permission.Verdict{Category: permission.CatEdit, Reason: "edits files"}}, reply: reply})
	if m.perm == nil {
		t.Fatal("no permission box")
	}
	res := &rcResult{id: "stop-1"}
	m.rcStopWork(rcCmdMsg{Type: "stop", ID: "stop-1"}, res)
	m.rcWatchPrompts() // as Update does after each message
	if m.perm != nil || !m.stopping || res.refused {
		t.Fatalf("after Stop: box %v, stopping %v, refused %v", m.perm != nil, m.stopping, res.refused)
	}
	select {
	case a := <-reply:
		if a.Allow {
			t.Fatalf("the box was allowed: %+v", a)
		}
	default:
		t.Fatal("the box on screen was not answered")
	}
	for _, it := range m.mirror().Items() {
		if it.Kind != "permission" {
			continue
		}
		r, _ := it.Fields["resolved"].(map[string]any)
		if r == nil || r["dismissed"] != true || r["by"] != "remote" || r["command_id"] != "stop-1" || r["option_id"] != nil {
			t.Fatalf("the page's box after Stop: %v", it.Fields["resolved"])
		}
	}

	m.endRun()
	m.running, m.agentTurn = true, true
	ans := make(chan string, 1)
	m.Update(askMsg{q: tools.Question{Text: "Which colour?", Options: []string{"Blue", "Green"}}, reply: ans})
	if m.ask == nil {
		t.Fatal("no question")
	}
	m.rcStopWork(rcCmdMsg{Type: "stop", ID: "stop-2"}, &rcResult{id: "stop-2"})
	if m.ask != nil || !m.stopping {
		t.Fatal("the question stays after Stop")
	}
	select {
	case got := <-ans:
		if got != tools.NoAnswer {
			t.Fatalf("question answered %q", got)
		}
	default:
		t.Fatal("the question on screen was not answered")
	}
}

// /remote-control off and at once on again: the link still ending (its bye,
// or the console's close of the connection the new one replaced) neither
// turns the new one off nor takes its events.
func TestRemoteControlOffAndOnAgain(t *testing.T) {
	c := remotetest.New(t, rcToken)
	m, b := rcModel(t, c)
	m.slash("/remote-control")
	pump(t, m, b, "connected", func() bool { return m.rc.shownAt != "" })
	c.Next("snapshot", 5*time.Second)
	old := m.rc.link
	m.slash("/remote-control off")
	m.slash("/remote-control")
	if !m.rcOn() || m.rc.link == old {
		t.Fatal("not on again with a new link")
	}
	go old.Stop("off") // the bye of the link turned off, in the background as rcStop sends it
	pump(t, m, b, "the new link connected and the old one ended", func() bool {
		return m.rc.status.State == remote.Connected && len(c.Hellos()) == 2 && isClosed(old.Done())
	})
	until := time.Now().Add(500 * time.Millisecond)
	pump(t, m, b, "the old link's last news", func() bool { return time.Now().After(until) })
	if !m.rcOn() {
		t.Fatalf("the old link's end turned the new one off: %q", printedPlain(m))
	}
	m.Update(evMsg(agent.Event{Kind: agent.EvNotice, Text: "After off and on again", Level: "warn"}))
	pump(t, m, b, "the notice on the console", func() bool { return strings.Contains(stripJSON(c.All()), "After off and on again") })
}

func isClosed(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}
