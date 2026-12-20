package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/commands"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// subConsole is a Kyro console with the five models of the owner's PC, as
// their cards give them, a /me that says the account's role, and chat
// answers that count the helpers asked for.
type subConsole struct {
	role    atomic.Value // "owner" or "member"
	note    atomic.Bool  // answers carry a note that the shared pool is full
	helpers atomic.Int32 // helper requests answered
	loaded  atomic.Value // the model loaded now
}

func newSubConsole(t *testing.T) (*subConsole, *provider.Client) {
	sc := &subConsole{}
	sc.role.Store("owner")
	sc.loaded.Store("velo")
	card := func(id, name string, chats int, shared bool) string {
		return fmt.Sprintf(`{"id":%q,"object":"model","display_name":%q,"context_length":1048576,"loaded":%v,"capabilities":{"tools":true},"parallel":{"chats":%d,"context_per_chat":%d,"pool":{"shared":%v}}}`,
			id, name, id == sc.loaded.Load(), chats, 1048576/max(chats, 1), shared)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			fmt.Fprintf(w, `{"object":"list","data":[%s,%s,%s,%s,%s]}`, card("velo", "Velo", 4, true), card("kyro", "Kyro", 2, false),
				card("nova", "Nova", 1, false), card("kryo", "Kryo", 1, false), card("lyra", "Lyra", 2, false))
			return
		case "/v1/me":
			fmt.Fprintf(w, `{"account":{"plan":{"role":%q}}}`, sc.role.Load())
			return
		}
		var body map[string]json.RawMessage
		json.NewDecoder(r.Body).Decode(&body)
		if strings.Contains(string(body["messages"]), "# Your role") {
			sc.helpers.Add(1)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if sc.note.Load() {
			note, _ := json.Marshal("⁠Waiting for memory: 4 agents are using velo's 1M; this answer starts when there is room.\nGoing on after 3 s of waiting for memory.⁠\n\n")
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"role\":\"assistant\",\"reasoning_content\":%s}}]}\n\n", note)
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Done.\"},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":1000,\"completion_tokens\":20}}\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	c := provider.New(srv.URL+"/v1", "key")
	c.Preset = provider.KyroPreset
	return sc, c
}

// subAgentOn is an agent whose main conversation runs on the model id of c.
func subAgentOn(t *testing.T, c *provider.Client, id string, ui UI) *Agent {
	t.Helper()
	ms, err := c.Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, mi := range ms {
		if mi.ID == id {
			return New(Config{
				Root: t.TempDir(), Main: Model{Provider: "kyro", Client: c, Info: mi},
				Mode: permission.Full, Headless: true, System: "test system", Checks: []string{"true"},
				TmpDir: t.TempDir(), MemDir: t.TempDir(),
			}, ui)
		}
	}
	t.Fatalf("no model %s", id)
	return nil
}

// On the Kyro console the subagents follow the model's chats less the one
// the conversation uses, whatever the user's limit: Velo's 4 give 3, Kyro's
// 2 give 1, Nova's 1 gives none; a member gets none, and a shared pool
// found full lowers the figure with the chats.
func TestConsoleSubagentsFollowChats(t *testing.T) {
	sc, c := newSubConsole(t)
	for _, k := range []struct {
		id, why string
		want    int
	}{
		{"velo", "Velo runs 4 chats on the Kyro console: 1 for this conversation, 3 for subagents", 3},
		{"kyro", "Kyro runs 2 chats on the Kyro console: 1 for this conversation, 1 for a subagent", 1},
		{"nova", "Nova runs one chat at a time on the Kyro console, and this conversation uses it", 0},
		{"kryo", "Kryo runs one chat at a time on the Kyro console, and this conversation uses it", 0},
		{"lyra", "Lyra runs 2 chats on the Kyro console: 1 for this conversation, 1 for a subagent", 1},
	} {
		a := subAgentOn(t, c, k.id, &recUI{})
		for _, limit := range []int{8, 0, -1, 2} {
			a.SetSubagents(limit)
			if got := a.HelpersAtOnce(); got != k.want {
				t.Fatalf("%s with the limit %d: %d subagents, want %d", k.id, limit, got, k.want)
			}
			if got := a.HelpersAuto(); got != k.want {
				t.Fatalf("%s automatic: %d", k.id, got)
			}
		}
		n, why, ok := a.SubagentsFixed()
		if !ok || n != k.want || why != k.why {
			t.Fatalf("%s: %d %q %v", k.id, n, why, ok)
		}
		if n, known := SubagentsFor(true, false, a.Model().Info.Chats, 8); !known || n != k.want {
			t.Fatalf("%s: the row's figure %d differs", k.id, n)
		}
	}

	// A member: one request at a time, so none.
	sc.role.Store("member")
	if err := c.ReadRole(context.Background()); err != nil {
		t.Fatal(err)
	}
	a := subAgentOn(t, c, "velo", &recUI{})
	if n, why, ok := a.SubagentsFixed(); !ok || n != 0 || why != "the Kyro console runs a member's requests one at a time" {
		t.Fatalf("member: %d %q", n, why)
	}
	if n, _ := SubagentsFor(true, true, 4, 8); n != 0 {
		t.Fatalf("a member's row: %d", n)
	}
	sc.role.Store("owner")
	if err := c.ReadRole(context.Background()); err != nil {
		t.Fatal(err)
	}

	// The shared pool filled: Velo runs 3 at once, so 2 subagents, and the
	// words give the number that applies; each time it fills again, one
	// fewer, down to none.
	for _, k := range []struct {
		n   int
		why string
	}{
		{2, "Velo runs 4 chats on the Kyro console: 1 for this conversation, 2 for subagents since the shared pool filled"},
		{1, "Velo runs 4 chats on the Kyro console: 1 for this conversation, 1 for a subagent since the shared pool filled"},
		{0, "Velo runs 4 chats on the Kyro console, only 1 at once since the shared pool filled, and this conversation uses it"},
	} {
		sc.note.Store(true)
		if err := a.Run(context.Background(), "hello"); err != nil {
			t.Fatal(err)
		}
		sc.note.Store(false)
		if n, why, _ := a.SubagentsFixed(); n != k.n || why != k.why {
			t.Fatalf("after the pool filled: %d %q, want %d %q", n, why, k.n, k.why)
		}
	}
	if note := a.takeSystemNote(); !strings.Contains(note, "[Kyro] No subagents in this conversation: Velo runs 4 chats on the Kyro console, only 1 at once since the shared pool filled, and this conversation uses it.") {
		t.Fatalf("the model is told: %q", note)
	}
}

// A one-chat model on the console runs solo: the agent tool is refused in
// words that tell the model to do the work itself, the workflow hands no
// step to a subagent, and no helper's request reaches the console.
func TestConsoleOneChatRunsSolo(t *testing.T) {
	sc, c := newSubConsole(t)
	sc.loaded.Store("nova")
	a := subAgentOn(t, c, "nova", &recUI{})
	a.SetSubagents(4)
	err := a.subagentSlots("reviewer")
	want := "no subagent can start here: Nova runs one chat at a time on the Kyro console, and this conversation uses it. Do the work yourself, keeping the steps with todo_write."
	if err == nil || err.Error() != want {
		t.Fatalf("refusal: %v", err)
	}
	if _, err := a.startAgent("reviewer", "review it", "", false); err == nil || err.Error() != want {
		t.Fatalf("startAgent: %v", err)
	}
	if a.env.Agents() != 0 {
		t.Fatalf("the workflow sees %d subagents", a.env.Agents())
	}
	if err := a.Run(context.Background(), "hello"); err != nil {
		t.Fatal(err)
	}
	// A command that runs in a subagent elsewhere (/review) runs here, in
	// the main conversation, and says so.
	ui := &recUI{}
	b := subAgentOn(t, c, "nova", ui)
	if err := b.RunCommand(context.Background(), &commands.Command{Name: "review", Agent: "reviewer", Body: "Review the changes."}, ""); err != nil {
		t.Fatal(err)
	}
	said := false
	ui.mu.Lock()
	for _, e := range ui.events {
		said = said || e.Kind == EvNotice && e.Text == "Running /review here, not in a subagent: Nova runs one chat at a time on the Kyro console, and this conversation uses it."
	}
	ui.mu.Unlock()
	if !said || len(b.Turns()) != 1 {
		t.Fatalf("the command did not run here: said %v, %d turns", said, len(b.Turns()))
	}
	if n := sc.helpers.Load(); n != 0 {
		t.Fatalf("%d helper requests reached the console", n)
	}
}

// Helpers on a model of another server keep the user's setting: the limit
// applies, held to that server's plan, never below one; automatic follows
// the plan.
func TestHelpersElsewhereKeepTheSetting(t *testing.T) {
	_, console := newSubConsole(t)
	_, other := newPlanConsole(t, `{"chats":4,"context_per_chat":262144,"pool":{"shared":false}}`)
	a := subAgentOn(t, console, "nova", &recUI{})
	ms, err := other.Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	sub := Model{Provider: "lab", Client: other, Info: ms[0]}
	a.SetSubagent("lab/m", &sub, nil)
	if _, _, ok := a.SubagentsFixed(); ok {
		t.Fatal("helpers on another server follow the user's setting")
	}
	for limit, want := range map[int]int{-1: 4, 2: 2, 8: 4, 0: 0, 1: 1} {
		a.SetSubagents(limit)
		if got := a.HelpersAtOnce(); got != want {
			t.Fatalf("limit %d: %d, want %d", limit, got, want)
		}
	}
	a.SetSubagents(0)
	if err := a.subagentSlots("reviewer"); err == nil || !strings.Contains(err.Error(), "turned off") {
		t.Fatalf("off elsewhere: %v", err)
	}

	// The row figures elsewhere: the limit held to the chats less one,
	// never below one; automatic with the chats not known gives none.
	for _, k := range []struct{ chats, limit, want int }{{4, -1, 3}, {4, 2, 2}, {4, 8, 3}, {1, -1, 1}, {1, 3, 1}, {0, 3, 3}, {2, 0, 0}} {
		if n, known := SubagentsFor(false, false, k.chats, k.limit); !known || n != k.want {
			t.Fatalf("SubagentsFor(%d chats, limit %d) = %d %v, want %d", k.chats, k.limit, n, known, k.want)
		}
	}
	if _, known := SubagentsFor(false, false, 0, -1); known {
		t.Fatal("automatic with the chats not known has no figure")
	}
}

// The model is told once that no subagent can start, and once when they
// can again; never at every step.
func TestSubagentsNoteToldOnce(t *testing.T) {
	_, c := newSubConsole(t)
	a := subAgentOn(t, c, "nova", &recUI{})
	first := a.takeSystemNote()
	if !strings.Contains(first, "[Kyro] No subagents in this conversation: Nova runs one chat at a time on the Kyro console, and this conversation uses it. Do the work yourself, keeping the steps with todo_write; the agent tool cannot start one.") {
		t.Fatalf("first note: %q", first)
	}
	if again := a.takeSystemNote(); strings.Contains(again, "subagent") {
		t.Fatalf("said again: %q", again)
	}
	ms, _ := c.Models(context.Background())
	for _, mi := range ms {
		if mi.ID == "velo" {
			a.SetModel(Model{Provider: "kyro", Client: c, Info: mi})
		}
	}
	if back := a.takeSystemNote(); !strings.Contains(back, "[Kyro] Subagents can start again: up to 3 at once (Velo runs 4 chats on the Kyro console: 1 for this conversation, 3 for subagents).") {
		t.Fatalf("back: %q", back)
	}
	if again := a.takeSystemNote(); strings.Contains(again, "ubagent") {
		t.Fatalf("said again: %q", again)
	}
	v := subAgentOn(t, c, "velo", &recUI{})
	if note := v.takeSystemNote(); strings.Contains(note, "ubagent") {
		t.Fatalf("a model with subagents says nothing at the start: %q", note)
	}
}

// What the model was told of the subagents goes with the conversation: a
// new one (/clear), one reopened and a compaction's summary each start
// with the note again.
func TestSubagentsNoteAfterAFreshStart(t *testing.T) {
	sc, c := newSubConsole(t)
	sc.loaded.Store("nova")
	a := subAgentOn(t, c, "nova", &recUI{})
	want := "[Kyro] No subagents in this conversation: Nova runs one chat at a time on the Kyro console"
	told := func(what string) {
		t.Helper()
		if note := a.takeSystemNote(); !strings.Contains(note, want) {
			t.Fatalf("%s: %q", what, note)
		}
		if again := a.takeSystemNote(); strings.Contains(again, "ubagent") {
			t.Fatalf("%s, said again: %q", what, again)
		}
	}
	told("the first turn")
	a.Reset()
	told("after /clear")
	a.LoadMessages([]provider.Message{{Role: "user", Content: "hello"}, {Role: "assistant", Content: "Done."}})
	told("a conversation reopened")
	ctx := context.Background()
	for _, p := range []string{"hello", "and again"} {
		if err := a.Run(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	if note := a.takeSystemNote(); strings.Contains(note, "ubagent") {
		t.Fatalf("said within the conversation: %q", note)
	}
	before := len(a.Messages())
	if err := a.Compact(ctx, ""); err != nil {
		t.Fatal(err)
	}
	if len(a.Messages()) >= before {
		t.Fatalf("not compacted: %d messages, %d before", len(a.Messages()), before)
	}
	told("after a compaction")
}
