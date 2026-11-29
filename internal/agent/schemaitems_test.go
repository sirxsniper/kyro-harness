package agent

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// Every array in a tool's parameters says what its elements are: some
// servers refuse a request whose tools hold an array without items, and
// the model is told the shape of each element.
func TestToolArraysHaveItems(t *testing.T) {
	a, _ := newTestAgent(t, "http://127.0.0.1:1", permission.Full, &recUI{}, true)
	defs := a.toolDefs()
	if len(defs) == 0 {
		t.Fatal("no tools")
	}
	var walk func(path string, v any)
	walk = func(path string, v any) {
		switch x := v.(type) {
		case map[string]any:
			if x["type"] == "array" {
				if _, ok := x["items"].(map[string]any); !ok {
					t.Errorf("%s is an array without items", path)
				}
			}
			for k, sub := range x {
				walk(path+"."+k, sub)
			}
		case []any:
			for i, sub := range x {
				walk(fmt.Sprintf("%s[%d]", path, i), sub)
			}
		}
	}
	for _, d := range defs {
		b, err := json.Marshal(d.Function.Parameters)
		if err != nil {
			t.Fatal(err)
		}
		var params any
		json.Unmarshal(b, &params)
		walk(d.Function.Name, params)
	}
}
