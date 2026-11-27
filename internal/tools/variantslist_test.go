package tools

import "testing"

// A variants argument with nothing in it plants nothing, so the checks run
// where the call says; text that is not a list is refused before anything
// runs. Permission reads the argument the same way.
func TestVariantsListReadsEmptyAndBadText(t *testing.T) {
	for _, none := range []any{nil, []any{}, []map[string]any{}, "", "  ", "[]", "[ ]", "[\n]", "null", " null "} {
		v, err := TryVariantsList(map[string]any{"variants": none})
		if err != nil || len(v) != 0 {
			t.Errorf("variants %q: %v, %v", none, v, err)
		}
	}
	for _, bad := range []any{"[{", `{"name": "a"}`, "minus", 3, map[string]any{"name": "a"}} {
		if _, err := TryVariantsList(map[string]any{"variants": bad}); err == nil {
			t.Errorf("variants %q is read", bad)
		}
	}
	v, err := TryVariantsList(map[string]any{"variants": `[{"name": "minus", "file_path": "calc.py", "old_string": "a + b", "new_string": "a - b"}]`})
	if err != nil || len(v) != 1 || v[0].Name != "minus" || v[0].Old != "a + b" {
		t.Errorf("one variant as text: %v, %v", v, err)
	}
}
