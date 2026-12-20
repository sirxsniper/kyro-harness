package ext

import (
	"encoding/json"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/mcp"
)

// An MCP tool sends its cleaned schema on the wire, and its calls are
// checked against the server's own properties, where null and a type list
// are still as the server wrote them.
func TestMCPToolCheckSchemaKeepsServerProperties(t *testing.T) {
	var raw map[string]any
	if err := json.Unmarshal([]byte(`{"type":"object","properties":{"x":{"anyOf":[{"type":"string"},{"type":"null"}]},"y":{"type":["string","number"]}},"required":["x"]}`), &raw); err != nil {
		t.Fatal(err)
	}
	mt := newTool("srv__find", "srv", nil, mcp.Tool{Name: "find", InputSchema: raw})
	wire, _ := json.Marshal(mt.Schema()["properties"])
	if string(wire) != `{"x":{"type":"string"},"y":{"type":"string"}}` {
		t.Fatalf("the wire schema is cleaned: %s", wire)
	}
	check := mt.CheckSchema()
	got, _ := json.Marshal(check["properties"])
	want, _ := json.Marshal(raw["properties"])
	if string(got) != string(want) {
		t.Fatalf("checked against the server's properties:\n got %s\nwant %s", got, want)
	}
	if r, _ := json.Marshal(check["required"]); string(r) != `["x"]` {
		t.Fatalf("required: %s", r)
	}
	// The wire schema is not changed by the check's copy.
	if again, _ := json.Marshal(mt.Schema()["properties"]); string(again) != string(wire) {
		t.Fatalf("the wire schema changed: %s", again)
	}
	// A server that gives no properties is checked against the cleaned schema.
	bare := newTool("srv__ping", "srv", nil, mcp.Tool{Name: "ping"})
	if b, _ := json.Marshal(bare.CheckSchema()); string(b) != func() string { s, _ := json.Marshal(bare.Schema()); return string(s) }() {
		t.Fatalf("no properties: %s", b)
	}
}
