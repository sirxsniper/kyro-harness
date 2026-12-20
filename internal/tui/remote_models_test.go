package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/remote"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// control is the page's control called name ("" for none).
func control(m *model, name string) map[string]any {
	for _, c := range m.rcControls() {
		if c := c.(map[string]any); c["name"] == name {
			return c
		}
	}
	return nil
}

// The model control lists every model, first among the controls: its
// name, the server's description, whether it is loaded, its figures, the
// server as a group only with two servers; its value is the model in use,
// null with none.
func TestRemoteModelControl(t *testing.T) {
	f := newNoModelScreen(t, "velo")
	if c := f.rcControls()[0].(map[string]any); c["name"] != "model" || c["value"] != nil || len(c["options"].([]any)) != 0 {
		t.Fatalf("before the list is read, with no model: %v", c)
	}
	feed(f.model, f.rcModelsTake(f.choices))
	c := control(f.model, "model")
	opts := c["options"].([]any)
	if len(opts) != 3 || c["help"] != "This session's model. One not loaded on the console asks before it loads." {
		t.Fatalf("control: %v", c)
	}
	velo := opts[1].(map[string]any)
	if velo["value"] != "kyro/velo" || velo["label"] != "Velo" || velo["description"] != "Quickest for everyday questions." || velo["loaded"] != true ||
		velo["meta"] != "256K · tools · 3 subagents" || velo["group"] != nil {
		t.Fatalf("velo: %v", velo)
	}
	if nova := opts[2].(map[string]any); nova["loaded"] != false || nova["description"] != nil {
		t.Fatalf("nova: %v", nova)
	}
	f.a.SetModel(agent.Model{Provider: "kyro", Client: provider.New("http://127.0.0.1:1/v1", ""), Info: f.choices[1].Info})
	if c := control(f.model, "model"); c["value"] != "kyro/velo" {
		t.Fatalf("value: %v", c["value"])
	}
	// Two servers: each option names its server as its group.
	two := append(consoleChoices("kyro", "velo"), ModelChoice{Provider: "spark", Info: provider.ModelInfo{ID: "qwen", Vision: true}})
	feed(f.model, f.rcModelsTake(two))
	opts = control(f.model, "model")["options"].([]any)
	if len(opts) != 4 || opts[0].(map[string]any)["group"] != "kyro" || opts[3].(map[string]any)["group"] != "spark" {
		t.Fatalf("two servers: %v", opts)
	}
	// The subagent and vision models too, once the list is known.
	sub, vision := control(f.model, "submodel"), control(f.model, "vision")
	if sub == nil || sub["value"] != "same" || sub["options"].([]any)[0].(map[string]any)["label"] != "Same as main" {
		t.Fatalf("submodel: %v", sub)
	}
	if vision == nil || len(vision["options"].([]any)) != 1 || vision["value"] != nil {
		t.Fatalf("vision: %v", vision)
	}
}

// A page chooses a loaded model with the model control: it is used, and
// the result says so.
func TestRemoteSetModelLoaded(t *testing.T) {
	m, b, c, loads := rcScreen(t, "velo")
	pump(t, m, b, "the model list", func() bool { return len(m.rc.models.list) == 3 })
	c.Command("set_control", "cmd-model", map[string]any{"name": "model", "value": "kyro/velo"})
	ack := ackFor(t, m, b, c, "cmd-model")
	if ack["status"] != "accepted" || ack["what"] != "changed" || !m.a.HasModel() || m.a.Model().Info.ID != "velo" || len(*loads) != 0 {
		t.Fatalf("ack %v, model %+v, loads %v", ack, m.a.Model().Info, *loads)
	}
	pump(t, m, b, "the state", func() bool {
		st, _ := c.StatePart("status").(map[string]any)
		return st != nil && st["model_name"] == "Velo" && st["model_loaded"] == true && st["model_description"] == "Quickest for everyday questions."
	})
	if bad := c.BadFrames(); len(bad) > 0 {
		t.Fatalf("the console refused: %v", bad)
	}
}

// A model the console has not loaded asks first, as a prompt the page
// answers; nothing loads before the answer.
func TestRemoteSetModelNotLoadedAsks(t *testing.T) {
	m, b, c, loads := rcScreen(t, "velo")
	pump(t, m, b, "the model list", func() bool { return len(m.rc.models.list) == 3 })
	c.Command("set_control", "cmd-nova", map[string]any{"name": "model", "value": "kyro/nova"})
	ack := ackFor(t, m, b, c, "cmd-nova")
	if ack["status"] != "prompt" || ack["prompt_id"] == nil || len(*loads) != 0 || m.a.HasModel() {
		t.Fatalf("ack %v, loads %v", ack, *loads)
	}
	pid, _ := ack["prompt_id"].(string)
	pump(t, m, b, "the question", func() bool { return c.ItemNow(pid) != nil })
	f := c.ItemNow(pid)["fields"].(map[string]any)
	if f["title"] != "Load Nova on the console? It takes about a minute, and Velo stops." {
		t.Fatalf("the question: %v", f)
	}
}

// A value that names no model, even once the list is read again, is
// refused with Kyro's words; a choice while Kyro works is refused.
func TestRemoteSetModelUnknown(t *testing.T) {
	m, b, c, _ := rcScreen(t, "velo")
	c.Command("set_control", "cmd-gone", map[string]any{"name": "model", "value": "kyro/gone"})
	ack := ackRun(t, m, b, c, "cmd-gone")
	if ack["status"] != "refused" || ack["message"] != "Kyro Code has no model kyro/gone." {
		t.Fatalf("ack: %v", ack)
	}
	// One the list kept does not have yet, the list read again has: used.
	lyra := ModelChoice{Provider: "kyro", Console: true, Info: provider.ModelInfo{ID: "lyra", Name: "Lyra", LoadReported: true, Loaded: true}}
	m.o.ListModels = func(context.Context) []ModelChoice { return append(consoleChoices("kyro", ""), lyra) }
	c.Command("set_control", "cmd-lyra", map[string]any{"name": "model", "value": "kyro/lyra"})
	ack = ackRun(t, m, b, c, "cmd-lyra")
	if ack["status"] != "accepted" || !m.a.HasModel() || m.a.Model().Info.ID != "lyra" || len(m.rc.models.list) != 4 {
		t.Fatalf("ack %v, model %+v", ack, m.a.Model().Info)
	}
}

// While a turn runs, the model is not changed from a page.
func TestRemoteSetModelWhileRunning(t *testing.T) {
	m, b, c, _ := rcScreen(t, "velo")
	m.running, m.agentTurn = true, true
	c.Command("set_control", "cmd-busy", map[string]any{"name": "model", "value": "kyro/velo"})
	ack := ackFor(t, m, b, c, "cmd-busy")
	m.running, m.agentTurn = false, false
	if ack["status"] != "refused" || ack["message"] != "Kyro is working; wait for it to finish or press Esc first." || m.a.HasModel() {
		t.Fatalf("ack: %v", ack)
	}
}

// The reasoning control's options carry short labels, what each does, and
// a level from 0 to 3; Default says the model's own level.
func TestRemoteEffortLevels(t *testing.T) {
	f := newNoModelScreen(t, "")
	f.a.SetModel(agent.Model{Provider: "kyro", Client: provider.New("http://127.0.0.1:1/v1", ""), Info: provider.ModelInfo{ID: "velo", Name: "Velo", DefaultEffort: "xhigh", EffortLevels: []string{"none", "low", "medium", "high", "xhigh"}}})
	var got []string
	for _, o := range control(f.model, "effort")["options"].([]any) {
		o := o.(map[string]any)
		got = append(got, o["value"].(string)+"="+o["label"].(string)+":"+string(rune('0'+o["level"].(int)))+":"+o["description"].(string))
	}
	want := []string{"default=Default:3:The model's own: xhigh on Velo", "none=Off:0:No thinking, the fastest answer", "low=Low:1:Thinks briefly",
		"medium=Medium:2:Balanced", "high=High:2:Thinks with care", "xhigh=Extra high:3:Thinks deeply, best quality"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("options:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Every item of a turn carries its number: the user's message, the
// reasoning, the reply, the calls, the notices and the turn's end; what is
// said between turns carries none.
func TestRemoteTurnOnEveryItem(t *testing.T) {
	m, _ := answeringModel(t)
	m.full = true
	before := len(m.mirror().Items())
	m.startTurn("fix the retry") // its command, which runs the agent, is not run: the events below are the turn's
	for _, e := range []agent.Event{
		{Kind: agent.EvReasoning, Text: "The loop has no cap."},
		{Kind: agent.EvText, Text: "Capping it."},
		{Kind: agent.EvReplyDone},
		{Kind: agent.EvToolStart, Tool: "edit", CallID: "c1", Summary: "retry.ts"},
		{Kind: agent.EvToolEnd, Tool: "edit", CallID: "c1", Summary: "retry.ts", Display: "+1 -1"},
		{Kind: agent.EvNotice, Text: "Checks failing", Level: "warn"},
		{Kind: agent.EvTurnEnd},
	} {
		m.Update(evMsg(e))
	}
	kinds := map[string]bool{}
	for _, it := range m.mirror().Items()[before:] {
		kinds[it.Kind] = true
		if it.Fields["turn"] != 1 {
			t.Fatalf("%s %s: turn %v", it.Kind, it.ID, it.Fields["turn"])
		}
		if it.Kind == "tool_call" && it.Fields["family"] != "edit" {
			t.Fatalf("family: %v", it.Fields["family"])
		}
	}
	for _, k := range []string{"user_message", "reasoning", "assistant_message", "tool_call", "notice", "turn_end"} {
		if !kinds[k] {
			t.Fatalf("no %s: %v", k, kinds)
		}
	}
	m.endRun()
	m.say("Between turns", "info")
	if n := lastNotice(m); n["turn"] != nil {
		t.Fatalf("between turns: %v", n)
	}
}

// A turn's end carries its figures: the writing speed, the thinking time,
// the first token, the tokens read and written, the context used.
func TestRemoteTurnEndFigures(t *testing.T) {
	m, _ := answeringModel(t)
	m.full = true
	m.startTurn("fix the retry")
	m.Update(evMsg(agent.Event{Kind: agent.EvReasoning, Text: "Thinking it over."}))
	time.Sleep(20 * time.Millisecond)
	m.Update(evMsg(agent.Event{Kind: agent.EvText, Text: "Done."}))
	m.Update(evMsg(agent.Event{Kind: agent.EvTurnEnd}))
	var end remote.Fields
	for _, it := range m.mirror().Items() {
		if it.Kind == "turn_end" {
			end = it.Fields
		}
	}
	if end == nil {
		t.Fatal("no turn_end")
	}
	if ms, _ := end["think_ms"].(int64); ms < 15 {
		t.Fatalf("think_ms: %v", end)
	}
	for _, k := range []string{"duration_ms", "tool_calls", "outcome"} {
		if _, ok := end[k]; !ok {
			t.Fatalf("no %s: %v", k, end)
		}
	}
	// The figures from the agent's last reply.
	if got := toolFamily("mcp_server__search"); got != "mcp" {
		t.Fatalf("family of a server's tool: %s", got)
	}
}

// The status names the model as people say it, whether it is loaded and
// what it is good for.
func TestRemoteStatusModelName(t *testing.T) {
	f := newNoModelScreen(t, "")
	f.a.SetModel(agent.Model{Provider: "kyro", Client: provider.New("http://127.0.0.1:1/v1", ""), Info: provider.ModelInfo{ID: "velo-q8", Name: "Velo", Description: "Quickest for everyday questions.", LoadReported: true, Loaded: true}})
	st := f.rcStatusPart()
	if st["model"] != "velo-q8" || st["model_name"] != "Velo" || st["model_loaded"] != true || st["model_description"] != "Quickest for everyday questions." {
		t.Fatalf("status: %v", st)
	}
}

// A later turn's task list is an item of its own: a page shows each turn
// the list it wrote (turn 1 kept its own), and the same turn's todo_write
// updates its item. Before, the one item took turn 3's list into turn 1.
func TestRemoteTodoPerTurn(t *testing.T) {
	m, _ := answeringModel(t)
	m.full = true
	todo := func(texts ...string) {
		var l []tools.Todo
		for _, x := range texts {
			l = append(l, tools.Todo{Content: x, Status: "pending"})
		}
		m.a.State().Todos = l
		m.Update(evMsg(agent.Event{Kind: agent.EvToolEnd, Tool: "todo_write", CallID: "t" + strings.ReplaceAll(texts[len(texts)-1], " ", "")}))
	}
	m.rcTurnBegin(1)
	todo("Read the loop")
	todo("Read the loop", "Cap it")
	m.endRun()
	m.rcTurnBegin(2)
	todo("Write the test")
	var lists [][]any
	var turns []any
	for _, it := range m.mirror().Items() {
		if it.Kind == "todo" {
			l, _ := it.Fields["items"].([]any)
			lists = append(lists, l)
			turns = append(turns, it.Fields["turn"])
		}
	}
	if len(lists) != 2 {
		t.Fatalf("todo items: %d %v", len(lists), lists)
	}
	text := func(l []any, i int) any { return l[i].(map[string]any)["text"] }
	if len(lists[0]) != 2 || text(lists[0], 0) != "Read the loop" || text(lists[0], 1) != "Cap it" {
		t.Fatalf("turn 1's list: %v", lists[0])
	}
	if len(lists[1]) != 1 || text(lists[1], 0) != "Write the test" {
		t.Fatalf("turn 2's list: %v", lists[1])
	}
	if turns[0] != 1 || turns[1] != 2 {
		t.Fatalf("turns: %v", turns)
	}
}
