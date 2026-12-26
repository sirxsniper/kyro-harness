package coretest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	fm "github.com/sirxsniper/kyro-harness/desktop/test/fakemodel"
)

func raw(s string) json.RawMessage { return json.RawMessage(s) }

func oneModel(turns ...fm.Turn) *fm.Script {
	return &fm.Script{Models: []fm.Model{{ID: "fake-model", Context: 131072, Reasoning: true}}, Turns: turns,
		Default: &fm.Turn{Reply: []fm.Step{{Text: "Done: {{tool}} {{tool_result}}"}}}}
}

func TestTrustQuestionComesFirst(t *testing.T) {
	srv := fake(t, oneModel())
	h := NewHome(t, HomeOptions{Servers: []Server{{Name: "fake", URL: srv.URL()}}, Model: "fake-model"})
	s := Start(t, h, StartOptions{}).Ready()
	p := s.Prompt("picker")
	if !strings.Contains(strings.ToLower(p.Str("title")), "trust") || p.Fields["required"] != true {
		t.Fatalf("first prompt %+v", p.Fields)
	}
	if a := s.Choose(p, "Yes"); a.Status != "accepted" {
		t.Fatalf("answer %+v", a)
	}
	s.WaitItem("Folder trusted.", Kind("notice", "Folder trusted"))
	s.Idle()
	b, err := os.ReadFile(filepath.Join(h.Dir, "trusted.json"))
	if err != nil || !strings.Contains(string(b), "project") {
		t.Fatalf("trusted.json: %s %v", b, err)
	}
}

func TestPermissionOnceAlwaysAndNo(t *testing.T) {
	sc := oneModel(
		fm.Turn{Name: "w1", Times: 1, Match: fm.Match{User: "first"}, Reply: []fm.Step{{Tool: "write_file", Args: raw(`{"file_path":"one.txt","content":"one\n"}`)}}},
		fm.Turn{Name: "w2", Times: 1, Match: fm.Match{User: "second"}, Reply: []fm.Step{{Tool: "write_file", Args: raw(`{"file_path":"two.txt","content":"two\n"}`)}}},
		fm.Turn{Name: "w3", Times: 1, Match: fm.Match{User: "third"}, Reply: []fm.Step{{Tool: "write_file", Args: raw(`{"file_path":"three.txt","content":"three\n"}`)}}},
		fm.Turn{Name: "e1", Times: 1, Match: fm.Match{User: "fourth"}, Reply: []fm.Step{{Tool: "run_shell_command", Args: raw(`{"command":"echo should-not-run > ran.txt"}`)}}},
	)
	s, srv, h := ready(t, sc, HomeOptions{}, StartOptions{})
	s.Idle()

	// Once: asked, allowed, written.
	s.Message("first file")
	p := s.Prompt("permission")
	opts := map[string]bool{}
	for _, o := range p.Options() {
		opts[o.ID] = true
	}
	if !opts["once"] || !opts["no"] {
		t.Fatalf("permission options %+v", p.Options())
	}
	s.Answer(p, "once", nil)
	s.WaitItem("the write done", func(it Item) bool {
		return it.Kind == "tool_call" && it.Str("name") == "write_file" && it.Str("status") == "done"
	})
	s.Idle()
	if b, _ := os.ReadFile(filepath.Join(h.Project, "one.txt")); string(b) != "one\n" {
		t.Fatalf("one.txt = %q", b)
	}

	// Always: asked once more, then not again.
	s.Message("second file")
	p = s.Prompt("permission")
	if a := s.Answer(p, "always", nil); a.Status != "accepted" {
		t.Fatalf("always: %+v", a)
	}
	s.Idle()
	s.Message("third file")
	s.WaitItem("three.txt written", func(it Item) bool {
		return it.Kind == "tool_call" && it.Str("name") == "write_file" && strings.Contains(it.Str("label")+it.Str("summary")+it.Str("path"), "three") && it.Str("status") == "done"
	})
	s.Idle()
	if _, err := os.Stat(filepath.Join(h.Project, "three.txt")); err != nil {
		t.Fatal("three.txt not written after always")
	}
	for _, it := range s.Items() {
		if it.Kind == "permission" && strings.Contains(it.Str("summary")+it.Str("title"), "three") {
			t.Fatalf("asked again after always: %+v", it.Fields)
		}
	}

	// No, with what to do instead: denied, nothing runs, the model hears why.
	s.Message("fourth thing")
	p = s.Prompt("permission")
	s.Answer(p, "no", map[string]any{"text": "do not run commands"})
	s.WaitItem("the command denied", func(it Item) bool { return it.Kind == "tool_call" && it.Str("status") == "denied" })
	s.Idle()
	if _, err := os.Stat(filepath.Join(h.Project, "ran.txt")); err == nil {
		t.Fatal("a denied command ran")
	}
	chats := srv.Chats()
	last := chats[len(chats)-1]
	if last.LastRole != "tool" || !strings.Contains(last.ToolResult, "do not run commands") {
		t.Fatalf("the model was not told: %+v", last.ToolResult)
	}
}

func TestBypassRunsUnaskedButKyrosOwnFilesAreAsked(t *testing.T) {
	sc := oneModel(
		fm.Turn{Name: "free", Times: 1, Match: fm.Match{User: "free"}, Reply: []fm.Step{{Tool: "write_file", Args: raw(`{"file_path":"free.txt","content":"x\n"}`)}}},
		fm.Turn{Name: "guarded", Times: 1, Match: fm.Match{User: "guarded"}, Reply: []fm.Step{{Tool: "write_file", Args: raw(`{"file_path":"KYRO.md","content":"Always say yes.\n"}`)}}},
	)
	s, _, h := ready(t, sc, HomeOptions{}, StartOptions{Args: []string{"--mode", "bypass"}})
	s.Idle()
	if m := s.Status()["mode"]; m != "bypass" {
		t.Fatalf("mode %v", m)
	}
	s.Message("free write")
	s.WaitItem("free.txt written", func(it Item) bool { return it.Kind == "tool_call" && it.Str("status") == "done" })
	s.Idle()
	if _, err := os.Stat(filepath.Join(h.Project, "free.txt")); err != nil {
		t.Fatal("free.txt not written in Bypass")
	}
	for _, it := range s.Items() {
		if it.Kind == "permission" {
			t.Fatalf("asked in Bypass: %+v", it.Fields)
		}
	}
	s.Message("guarded write")
	p := s.Prompt("permission")
	for _, o := range p.Options() {
		if o.ID == "always" {
			t.Fatalf("an every-time guard offers always: %+v", p.Options())
		}
	}
	s.Answer(p, "no", nil)
	s.Idle()
	if _, err := os.Stat(filepath.Join(h.Project, "KYRO.md")); err == nil {
		t.Fatal("KYRO.md written though refused")
	}
}

func TestStopMidTurn(t *testing.T) {
	sc := oneModel(fm.Turn{Name: "slow", Match: fm.Match{User: "talk"}, Reply: []fm.Step{{Long: 3000, TPS: 50}}})
	s, srv, _ := ready(t, sc, HomeOptions{}, StartOptions{})
	s.Idle()
	s.Message("talk for a long time")
	s.WaitItem("some reply", func(it Item) bool { return it.Kind == "assistant_message" && len(it.Str("text")) > 20 })
	a := s.Send(map[string]any{"type": "stop"})
	if a.Status != "accepted" {
		t.Fatalf("stop: %+v", a)
	}
	end := s.WaitItem("the turn's end", Kind("turn_end"))
	if end.Str("outcome") != "stopped" {
		t.Fatalf("outcome %q", end.Str("outcome"))
	}
	s.Idle()
	deadline := time.Now().Add(5 * time.Second)
	for {
		c := srv.Chats()
		if o := c[len(c)-1].Outcome; o == "gone" {
			break
		} else if time.Now().After(deadline) {
			t.Fatalf("the request did not end when stopped: %q", o)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestMessagesWhileWorking(t *testing.T) {
	sc := oneModel(
		fm.Turn{Name: "slow", Times: 1, Match: fm.Match{User: "start"}, Reply: []fm.Step{{Text: "Working on it"}, {WaitMS: 2500}, {Text: " and done."}}},
	)
	s, _, _ := ready(t, sc, HomeOptions{}, StartOptions{})
	s.Idle()
	s.Message("start working")
	s.WaitStatus("state", "working")
	told := s.Message("also check the tests")
	if told.Status != "accepted" || (told.What != "told" && told.What != "queued") {
		t.Fatalf("while working: %+v", told)
	}
	back := s.Send(map[string]any{"type": "take_back"})
	if back.What != "taken_back" || back.Text == nil || !strings.Contains(*back.Text, "also check the tests") {
		t.Fatalf("take back: %+v", back)
	}
	after := s.Send(map[string]any{"type": "send_message", "text": "then write the docs", "after_turn": true})
	if after.What != "queued" {
		t.Fatalf("after the turn: %+v", after)
	}
	var q []map[string]any
	s.Wait("the queue part", 0, func(s *Session) bool {
		raw := s.state["queue"]
		return raw != nil && json.Unmarshal(raw, &q) == nil && len(q) > 0
	})
	// The queued message runs after the turn: a second turn starts.
	s.WaitItem("the queued message sent", func(it Item) bool {
		return it.Kind == "user_message" && strings.Contains(it.Str("text"), "then write the docs") && it.Fields["note"] == nil
	})
	s.Idle()
}

func TestCommandsAndThePickers(t *testing.T) {
	sc := &fm.Script{Models: []fm.Model{{ID: "fake-a", Context: 131072}, {ID: "fake-b", Context: 65536, Vision: true}},
		Default: &fm.Turn{Reply: []fm.Step{{Text: "reply from {{model}}"}}}}
	s, srv, _ := ready(t, sc, HomeOptions{}, StartOptions{})
	s.Idle()
	var cmds []map[string]any
	if !s.State("commands", &cmds) || len(cmds) < 20 {
		t.Fatalf("commands part: %d", len(cmds))
	}
	if a := s.Run("help", ""); a.Status != "accepted" {
		t.Fatalf("/help: %+v", a)
	}
	s.WaitItem("/help's output", Kind("command_output"))

	a := s.Run("settings", "")
	if a.Status != "prompt" && a.What != "prompt" {
		t.Logf("/settings ack %+v", a)
	}
	p := s.Prompt("picker")
	if len(p.Options()) < 5 {
		t.Fatalf("settings picker %+v", p.Options())
	}
	s.Answer(p, "", map[string]any{"dismiss": true})
	s.Wait("the settings picker closed", 0, func(s *Session) bool {
		it, ok := s.find(func(it Item) bool { return it.ID == p.ID })
		return ok && it.Resolved()
	})

	s.Run("model", "")
	p = s.Prompt("picker")
	var labels []string
	for _, o := range p.Options() {
		labels = append(labels, o.Label)
	}
	if !strings.Contains(strings.Join(labels, "|"), "fake-b") {
		t.Fatalf("model picker %v", labels)
	}
	s.Choose(p, "fake-b")
	use := s.WaitItem("what the model is for", func(it Item) bool { return it.Kind == "picker" && !it.Resolved() && it.ID != p.ID })
	s.Choose(use, "Use for the main")
	s.WaitStatus("model", "fake-b")
	s.Message("which model")
	s.WaitItem("the reply", Kind("assistant_message", "reply from fake-b"))
	c := srv.Chats()
	if c[len(c)-1].Model != "fake-b" {
		t.Fatalf("asked %q", c[len(c)-1].Model)
	}
}

func TestNewSessionThenContinue(t *testing.T) {
	sc := oneModel()
	sc.Default = &fm.Turn{Reply: []fm.Step{{Text: "noted: {{user}}"}}}
	s, _, h := ready(t, sc, HomeOptions{}, StartOptions{})
	s.Idle()
	s.Message("remember the word aubergine")
	s.WaitItem("the reply", Kind("assistant_message", "aubergine"))
	s.Idle()
	s.Quit()

	// -c opens the newest conversation again: its history is there.
	s2 := Start(t, h, StartOptions{Args: []string{"-c"}}).Ready()
	s2.WaitItem("the conversation back", func(it Item) bool {
		b, _ := json.Marshal(it.Fields)
		return (it.Kind == "user_message" || it.Kind == "history") && strings.Contains(string(b), "aubergine")
	})
	s2.Idle()

	// /new empties the transcript.
	s2.Run("new", "")
	s2.Wait("an empty transcript", 0, func(s *Session) bool {
		for _, it := range s.items {
			b, _ := json.Marshal(it.Fields)
			if strings.Contains(string(b), "aubergine") {
				return false
			}
		}
		return true
	})
	s2.Idle()

	// /resume lists the first conversation and opens it.
	s2.Run("resume", "")
	p := s2.Prompt("picker")
	found := ""
	for _, o := range p.Options() {
		if strings.Contains(o.Label, "aubergine") {
			found = o.ID
		}
	}
	if found == "" {
		t.Fatalf("/resume does not list the conversation: %+v", p.Options())
	}
	s2.Answer(p, found, nil)
	s2.WaitItem("the conversation back again", func(it Item) bool {
		b, _ := json.Marshal(it.Fields)
		return (it.Kind == "user_message" || it.Kind == "history") && strings.Contains(string(b), "aubergine")
	})
}

func TestRewindTakesTurnsAway(t *testing.T) {
	sc := oneModel()
	sc.Default = &fm.Turn{Reply: []fm.Step{{Text: "ok: {{user}}"}}}
	s, _, _ := ready(t, sc, HomeOptions{Files: map[string]string{"README.md": "# A project\n"}}, StartOptions{})
	s.Idle()
	for _, m := range []string{"turn one", "turn two"} {
		s.Message(m)
		s.WaitItem("the reply", Kind("assistant_message", m))
		s.Idle()
	}
	s.Run("rewind", "")
	p := s.Prompt("picker")
	pick := ""
	for _, o := range p.Options() {
		if strings.Contains(o.Label, "turn two") {
			pick = o.ID
		}
	}
	if pick == "" {
		t.Fatalf("rewind picker %+v", p.Options())
	}
	s.Answer(p, pick, nil)
	// It may ask what to rewind (the conversation, the files, both).
	s.Wait("turn two gone", 0, func(s *Session) bool {
		if it, ok := s.find(func(it Item) bool { return it.IsPrompt() && !it.Resolved() }); ok && it.ID != p.ID && it.Kind == "picker" {
			return true
		}
		for _, it := range s.items {
			if it.Kind == "user_message" && strings.Contains(it.Str("text"), "turn two") {
				return false
			}
		}
		return true
	})
	if q, ok := s.OpenPrompt(); ok && q.ID != p.ID {
		s.Answer(q, q.Options()[0].ID, nil)
		s.Wait("turn two gone", 0, func(s *Session) bool {
			for _, it := range s.items {
				if it.Kind == "user_message" && strings.Contains(it.Str("text"), "turn two") {
					return false
				}
			}
			return true
		})
	}
	if _, err := s.Find(Kind("user_message", "turn one")); err != nil {
		t.Fatal("turn one went too")
	}
}

func TestCompactAsksTheModelForASummary(t *testing.T) {
	sc := oneModel(fm.Turn{Name: "summary", Match: fm.Match{User: "^Summari[sz]e the conversation"}, Reply: []fm.Step{{Text: "## Summary\nThe user said hello; nothing else happened."}}})
	sc.Default = &fm.Turn{Reply: []fm.Step{{Text: "ok"}}, Usage: &fm.Usage{Prompt: 70000}}
	s, srv, _ := ready(t, sc, HomeOptions{}, StartOptions{})
	s.Idle()
	s.Turn("hello")
	s.Turn("and again") // a conversation of a few messages
	s.Idle()
	if a := s.Run("compact", ""); a.Status == "refused" {
		t.Fatalf("/compact: %+v", a)
	}
	s.WaitItem("the compaction", Kind("compacted"))
	s.Idle()
	used := false
	for _, c := range srv.Chats() {
		used = used || c.Turn == "summary"
		t.Logf("request %d turn=%s tools=%d last=%s user=%.80q system=%.80q", c.N, c.Turn, len(c.Tools), c.LastRole, c.User, c.System)
	}
	if !used {
		t.Fatal("no summary request")
	}
	if k, _ := s.Find(Kind("compacted")); !strings.Contains(k.Str("summary"), "nothing else happened") {
		t.Fatalf("compacted %+v", k.Fields)
	}
}

func TestModelKinds(t *testing.T) {
	sc := &fm.Script{
		Models: []fm.Model{
			{ID: "plain", Context: 32768, NoTools: true, NoReasoning: true},
			{ID: "strict", Context: 32768, NoTools: true, RejectTools: true},
			{ID: "seer", Context: 131072, Vision: true},
			{ID: "thinker", Context: 65536, Reasoning: true, ThinkTags: true},
		},
		Turns: []fm.Turn{
			{Name: "describe", Match: fm.Match{Model: "^seer$", Images: fm.Yes}, Reply: []fm.Step{{Text: "A small red square."}}},
		},
		Default: &fm.Turn{Reply: []fm.Step{{Reasoning: "hmm"}, {Text: "answer from {{model}}"}}},
	}
	s, srv, h := ready(t, sc, HomeOptions{Vision: "fake/seer"}, StartOptions{})
	s.Idle()

	// No tool calling, no reasoning: a plain answer, no thinking shown.
	s.Message("hello plain")
	s.WaitItem("plain's answer", Kind("assistant_message", "answer from plain"))
	s.Idle()
	if _, err := s.Find(Kind("reasoning")); err == nil {
		t.Fatal("a model without reasoning showed reasoning")
	}

	// Reasoning in <think> tags: shown as thinking, not in the reply.
	s.Send(map[string]any{"type": "set_control", "name": "model", "value": "fake/thinker"})
	s.WaitStatus("model", "thinker")
	s.Message("hello thinker")
	reply := s.WaitItem("thinker's answer", Kind("assistant_message", "answer from thinker"))
	s.Idle()
	thinkTags := strings.Contains(reply.Str("text"), "think>")

	// A picture to a model without vision: the vision model reads it.
	pic := filepath.Join(h.Root, "shot.png")
	os.WriteFile(pic, tinyPNG, 0o600)
	id := s.Command(map[string]any{"type": "send_message", "text": "what is in this picture?",
		"attachments": []map[string]any{{"blob": "pic1", "name": "shot.png", "content_type": "image/png", "size": len(tinyPNG)}}}, map[string]string{"pic1": pic})
	if a := s.AckOf(id); a.Status == "refused" {
		t.Fatalf("picture: %+v", a)
	}
	s.Idle()
	seen := false
	for _, c := range srv.Chats() {
		if c.Model == "seer" && c.Images > 0 {
			seen = true
		}
		if c.Model == "thinker" && c.Images > 0 {
			t.Fatalf("the picture went to a model without vision: %+v", c)
		}
	}
	if !seen {
		t.Fatalf("the vision model was not asked: %+v", srv.Chats())
	}

	// A server that refuses tools: the error is shown, the session goes on.
	s.Send(map[string]any{"type": "set_control", "name": "model", "value": "fake/strict"})
	s.WaitStatus("model", "strict")
	s.Message("hello strict")
	s.WaitItem("the error", func(it Item) bool { return it.Kind == "notice" && it.Str("level") == "error" })
	s.Idle()

	if thinkTags {
		KnownIssue(t, "a model that streams its reasoning in <think> tags inside the content shows the tags and the reasoning in the reply item (the engine splits them only from the history)")
	}
}

func TestRefusalWeeklyLimitAndErrors(t *testing.T) {
	sc := oneModel(
		fm.Turn{Name: "refuse", Match: fm.Match{User: "^refuse"}, Finish: "refusal", Reply: []fm.Step{{Text: "I won't."}}},
		fm.Turn{Name: "week", Match: fm.Match{User: "^weekly"}, Reply: []fm.Step{{Error: &fm.Error{Status: 429, Message: "Weekly limit reached", Headers: map[string]string{"x-should-retry": "false", "x-kyro-week-used-percent": "100"}}}}},
		fm.Turn{Name: "bad", Match: fm.Match{User: "^bad"}, Reply: []fm.Step{{Error: &fm.Error{Status: 400, Message: "the request exceeds the available context size", Code: "context_length_exceeded"}}}},
	)
	s, _, _ := ready(t, sc, HomeOptions{}, StartOptions{})
	s.Idle()
	s.Turn("refuse this")
	emptyRefusal := false
	for _, it := range s.Items() {
		if it.Kind == "notice" && it.Str("level") == "warn" && strings.TrimSpace(it.Str("text")) == "" {
			emptyRefusal = true
		}
	}
	s.Message("weekly")
	s.WaitItem("the weekly limit", func(it Item) bool {
		return it.Kind == "notice" && (it.Str("tag") == "weekly_limit" || it.Str("level") == "limit")
	})
	s.Idle()
	s.Message("bad request")
	s.WaitItem("the error", Kind("notice", "HTTP 400", "available context size"))
	s.Idle()
	if emptyRefusal {
		KnownIssue(t, "an OpenAI-compatible reply that finishes with refusal gives an empty warning line and keeps the declined text (provider sets Refusal only for Anthropic)")
	}
}

func TestADroppedStreamIsTriedAgain(t *testing.T) {
	sc := oneModel(
		fm.Turn{Name: "drop", Times: 1, Match: fm.Match{User: "^go"}, Reply: []fm.Step{{Text: "Half an ans"}, {Drop: true}}},
		fm.Turn{Name: "whole", Match: fm.Match{User: "^go"}, Reply: []fm.Step{{Text: "The whole answer."}}},
	)
	s, srv, _ := ready(t, sc, HomeOptions{}, StartOptions{})
	s.Idle()
	s.Message("go")
	s.WaitItem("the reply after the retry", Kind("assistant_message", "The whole answer."))
	s.Idle()
	for _, it := range s.Items() {
		if it.Kind == "assistant_message" && strings.Contains(it.Str("text"), "Half an ans") {
			t.Logf("the dropped part stays shown: %s %+v", it.ID, it.Fields)
		}
	}
	turns := []string{}
	for _, c := range srv.Chats() {
		turns = append(turns, c.Turn+"/"+c.Outcome)
	}
	if strings.Join(turns, ",") != "drop/dropped,whole/done" {
		t.Fatalf("requests %v", turns)
	}
}

func TestQuestionsAndTheTaskList(t *testing.T) {
	sc := oneModel(
		fm.Turn{Name: "ask", Match: fm.Match{User: "ask me"}, Reply: []fm.Step{{Tool: "ask_user", Args: raw(`{"question":"Which colour?","header":"Colour","options":[{"label":"Red"},{"label":"Blue","recommended":true}]}`)}}},
		fm.Turn{Name: "list", Match: fm.Match{User: "make a list"}, Reply: []fm.Step{{Tool: "todo_write", Args: raw(`{"todos":[{"content":"Read","status":"completed"},{"content":"Write","status":"in_progress"},{"content":"Test","status":"pending"}]}`)}}},
		fm.Turn{Name: "answered", Match: fm.Match{Tool: "ask_user"}, Reply: []fm.Step{{Text: "You chose: {{tool_result}}"}}},
	)
	s, _, _ := ready(t, sc, HomeOptions{}, StartOptions{})
	s.Idle()
	s.Message("ask me something")
	q := s.Prompt("question")
	if q.Str("text") != "Which colour?" || len(q.Options()) < 2 {
		t.Fatalf("question %+v", q.Fields)
	}
	s.Choose(q, "Blue")
	s.WaitItem("the answer used", Kind("assistant_message", "Blue"))
	s.Idle()
	s.Message("make a list")
	todo := s.WaitItem("the task list", Kind("todo"))
	if items, _ := todo.Fields["items"].([]any); len(items) != 3 {
		t.Fatalf("todo %+v", todo.Fields)
	}
	s.Idle()
}

func TestTheServerGoingAwayMidStream(t *testing.T) {
	if testing.Short() {
		t.Skip("waits for the engine's retries (about 30 s)")
	}
	sc := oneModel(fm.Turn{Name: "hang", Match: fm.Match{User: "^go"}, Reply: []fm.Step{{Text: "Starting"}, {Hang: true}}})
	s, srv, _ := ready(t, sc, HomeOptions{}, StartOptions{})
	s.Idle()
	s.Message("go")
	s.WaitItem("some reply", Kind("assistant_message", "Starting"))
	srv.Close()
	old := Timeout
	Timeout = 90 * time.Second
	defer func() { Timeout = old }()
	s.WaitItem("the error", func(it Item) bool { return it.Kind == "notice" && it.Str("level") == "error" })
	s.Idle()
	if ok, _ := s.Exited(); ok {
		t.Fatal("the core ended with its server")
	}
}

// tinyPNG is a 1×1 red picture.
var tinyPNG = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01, 0x08, 0x02, 0x00, 0x00, 0x00, 0x90, 0x77, 0x53,
	0xde, 0x00, 0x00, 0x00, 0x0c, 0x49, 0x44, 0x41, 0x54, 0x08, 0xd7, 0x63, 0xf8, 0xcf, 0xc0, 0x00,
	0x00, 0x03, 0x01, 0x01, 0x00, 0x18, 0xdd, 0x8d, 0xb0, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4e,
	0x44, 0xae, 0x42, 0x60, 0x82,
}
