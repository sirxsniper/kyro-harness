package ext

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestToolName(t *testing.T) {
	taken := map[string]bool{}
	cases := []struct{ server, tool, want string }{
		{"github", "create_issue", "github__create_issue"},
		{"my server", "odd tool!", "my_server__odd_tool_"},
		{"files.v2", "read/file", "files_v2__read_file"},
		{"dash-ok", "Mixed-Case_9", "dash-ok__Mixed-Case_9"},
	}
	for _, c := range cases {
		if got := ToolName(c.server, c.tool, taken); got != c.want {
			t.Errorf("ToolName(%q, %q) = %q, want %q", c.server, c.tool, got, c.want)
		}
	}

	long := ToolName("a-very-long-server-name-for-testing", "and_an_even_longer_tool_name_that_goes_on_and_on", taken)
	if len(long) != 64 {
		t.Fatalf("long name has %d characters: %q", len(long), long)
	}
	if again := ToolName("a-very-long-server-name-for-testing", "and_an_even_longer_tool_name_that_goes_on_and_on", taken); again != long {
		t.Fatalf("names must be stable: %q then %q", long, again)
	}
	other := ToolName("a-very-long-server-name-for-testing", "and_an_even_longer_tool_name_that_goes_on_and_on_2", taken)
	if other == long {
		t.Fatal("two long names cut to the same prefix must still differ")
	}

	// A clash after cleaning gets a hash so both stay callable.
	taken = map[string]bool{"s__a_b": true}
	got := ToolName("s", "a.b", taken)
	if got == "s__a_b" || !strings.HasPrefix(got, "s__a_b_") {
		t.Fatalf("clash not resolved: %q", got)
	}
	for _, n := range []string{long, other, got} {
		if sanitise(n) != n {
			t.Errorf("%q has characters outside [a-zA-Z0-9_-]", n)
		}
	}
}

func decode(t *testing.T, s string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestCleanSchema(t *testing.T) {
	cases := []struct {
		name, in, want string
	}{
		{"empty becomes an object", `{}`, `{"type":"object","properties":{}}`},
		{"missing properties", `{"type":"object"}`, `{"type":"object","properties":{}}`},
		{"drops refused keywords", `{"$schema":"x","$id":"y","title":"T","type":"object","properties":{"a":{"type":"string","examples":["q"]}}}`,
			`{"title":"T","type":"object","properties":{"a":{"type":"string"}}}`},
		{"inlines refs and keeps the sibling description",
			`{"type":"object","properties":{"who":{"$ref":"#/$defs/person","description":"Who it is."}},"$defs":{"person":{"type":"object","properties":{"name":{"type":"string"}}}}}`,
			`{"type":"object","properties":{"who":{"type":"object","description":"Who it is.","properties":{"name":{"type":"string"}}}}}`},
		{"old-style definitions", `{"type":"object","properties":{"n":{"$ref":"#/definitions/num"}},"definitions":{"num":{"type":"integer"}}}`,
			`{"type":"object","properties":{"n":{"type":"integer"}}}`},
		{"recursive refs stop", `{"type":"object","properties":{"tree":{"$ref":"#/$defs/node"}},"$defs":{"node":{"type":"object","properties":{"kids":{"type":"array","items":{"$ref":"#/$defs/node"}}}}}}`,
			`{"type":"object","properties":{"tree":{"type":"object","properties":{"kids":{"type":"array","items":{"type":"object"}}}}}}`},
		{"unknown ref becomes free-form", `{"type":"object","properties":{"x":{"$ref":"https://example.com/s.json"}}}`,
			`{"type":"object","properties":{"x":{}}}`},
		{"nullable type", `{"type":"object","properties":{"a":{"type":["string","null"]},"b":{"type":["null","integer"]}}}`,
			`{"type":"object","properties":{"a":{"type":"string"},"b":{"type":"integer"}}}`},
		{"nullable anyOf collapses", `{"type":"object","properties":{"a":{"anyOf":[{"type":"string","maxLength":5},{"type":"null"}],"description":"A."}}}`,
			`{"type":"object","properties":{"a":{"type":"string","maxLength":5,"description":"A."}}}`},
		{"oneOf becomes anyOf", `{"type":"object","properties":{"a":{"oneOf":[{"type":"string"},{"type":"number"}]}}}`,
			`{"type":"object","properties":{"a":{"anyOf":[{"type":"string"},{"type":"number"}]}}}`},
		{"arrays get items", `{"type":"object","properties":{"list":{"type":"array"},"tuple":{"type":"array","items":[{"type":"string"},{"type":"number"}]}}}`,
			`{"type":"object","properties":{"list":{"type":"array","items":{}},"tuple":{"type":"array","items":{"type":"string"}}}}`},
		{"required only names real properties", `{"type":"object","properties":{"a":{"type":"string"}},"required":["a","ghost"]}`,
			`{"type":"object","properties":{"a":{"type":"string"}},"required":["a"]}`},
		{"empty required goes", `{"type":"object","properties":{},"required":["ghost"]}`, `{"type":"object","properties":{}}`},
		{"nested object without type", `{"properties":{"o":{"properties":{"x":{"type":"boolean"}},"required":["x"]}}}`,
			`{"type":"object","properties":{"o":{"type":"object","properties":{"x":{"type":"boolean"}},"required":["x"]}}}`},
		{"enum values are left alone", `{"type":"object","properties":{"c":{"type":"string","enum":["$ref","null"],"default":"null"}}}`,
			`{"type":"object","properties":{"c":{"type":"string","enum":["$ref","null"],"default":"null"}}}`},
		{"boolean schemas", `{"type":"object","properties":{"any":true},"additionalProperties":false}`,
			`{"type":"object","properties":{"any":{}},"additionalProperties":false}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := decode(t, c.in)
			before, _ := json.Marshal(in)
			got := CleanSchema(in)
			after, _ := json.Marshal(in)
			if string(before) != string(after) {
				t.Fatalf("the input was changed: %s", after)
			}
			// Compare through JSON so []string and []any look the same.
			gb, _ := json.Marshal(got)
			var g, w any
			json.Unmarshal(gb, &g)
			json.Unmarshal([]byte(c.want), &w)
			if !reflect.DeepEqual(g, w) {
				t.Fatalf("got  %s\nwant %s", gb, c.want)
			}
		})
	}
}

func TestCleanSchemaDeepNestingStops(t *testing.T) {
	s := `{"type":"object","properties":{"a":` + strings.Repeat(`{"type":"object","properties":{"a":`, 60) + `{"type":"string"}` + strings.Repeat(`}}`, 60) + `}}`
	got := CleanSchema(decode(t, s))
	b, _ := json.Marshal(got)
	if strings.Count(string(b), `"properties"`) > maxSchemaDepth+2 {
		t.Fatalf("nesting was not cut off: %d levels", strings.Count(string(b), `"properties"`))
	}
}
