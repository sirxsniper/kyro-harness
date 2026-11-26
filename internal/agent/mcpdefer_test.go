package agent

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

type fakeMCP struct{ name string }

func (f fakeMCP) Name() string        { return f.name }
func (f fakeMCP) Description() string { return "Look up the weather for a city" }
func (f fakeMCP) Schema() map[string]any {
	return map[string]any{"type": "object", "properties": map[string]any{"city": map[string]any{"type": "string"}}}
}
func (f fakeMCP) Run(ctx context.Context, env *tools.Env, args map[string]any) tools.Result {
	return tools.Result{Content: fmt.Sprintf("Sunny in %v", args["city"])}
}

func TestMCPToolsOnDemand(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("mcp_search", map[string]string{"query": "weather"}),
		`<tool_call>{"name": "mcp_call", "arguments": {"tool": "wx__forecast", "arguments": {"city": "Leeds"}}}</tool_call>`,
		"It is sunny in Leeds.",
	}, &seen)
	defer srv.Close()
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	a.cfg.MCPTools = "on_demand"
	a.reg.Add(mcpSearch{reg: a.reg})
	a.reg.Add(mcpCall{})
	ft := fakeMCP{"wx__forecast"}
	if !a.hideMCP([]tools.Tool{ft}) {
		t.Fatal("on demand: hidden")
	}
	a.reg.Add(ft)
	a.reg.Hide(ft.Name())
	for _, d := range a.toolDefs() {
		if d.Function.Name == "wx__forecast" {
			t.Fatal("not in the model's list")
		}
	}
	if err := a.Run(context.Background(), "weather in Leeds?"); err != nil {
		t.Fatal(err)
	}
	found := fmt.Sprint(seen[1][len(seen[1])-1].Content)
	if !strings.Contains(found, "wx__forecast: Look up the weather") || !strings.Contains(found, `"city"`) {
		t.Fatalf("mcp_search finds it with its parameters: %q", found)
	}
	ran := fmt.Sprint(seen[2][len(seen[2])-1].Content)
	if !strings.Contains(ran, "Sunny in Leeds") {
		t.Fatalf("mcp_call runs it: %q", ran)
	}
}

func TestMCPAutoKeepsTheListOnceTheConversationStarted(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{"Hi."}, &seen)
	defer srv.Close()
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	few := []tools.Tool{fakeMCP{"wx__a"}}
	if a.hideMCP(few) {
		t.Fatal("a few tools before the conversation: listed")
	}
	a.Run(context.Background(), "hello")
	if !a.hideMCP(few) {
		t.Fatal("a server connecting mid-conversation: on demand, so the start of the requests stays the same")
	}
}
