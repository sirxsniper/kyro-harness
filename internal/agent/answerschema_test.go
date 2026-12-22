package agent

import (
	"strings"
	"testing"
)

func TestAnswerSchemaChecks(t *testing.T) {
	const bugs = `{"$schema": "https://json-schema.org/draft/2020-12/schema", "title": "Bugs", "type": "object",
		"properties": {"title": {"type": "string"}, "bugs": {"type": "array", "maxItems": 3, "items": {"$ref": "#/$defs/bug"}}},
		"required": ["bugs"], "additionalProperties": false,
		"$defs": {"bug": {"type": "object", "properties": {"file": {"type": "string", "pattern": "\\.go$"}, "line": {"type": "integer", "minimum": 1},
			"level": {"enum": ["low", "high"]}}, "required": ["file", "line"]}}}`
	const tree = `{"type": "object", "properties": {"name": {"type": "string"}, "parts": {"type": "array", "items": {"$ref": "#"}}}, "required": ["name"]}`
	for _, c := range []struct {
		schema, reply string
		want          []string // a part of each line, in order; nil when it fits
	}{
		{bugs, `{"bugs": []}`, nil},
		{bugs, "```json\n{\"title\": \"x\", \"bugs\": [{\"file\": \"a.go\", \"line\": 3, \"level\": \"low\"}]}\n```", nil},
		{bugs, "Here it is:\n```json\n{\"bugs\": []}\n```", []string{"not one JSON value and nothing else"}},
		{bugs, `{"bugs": []} done`, []string{"not one JSON value"}},
		{bugs, "  ", []string{"there is no answer"}},
		{bugs, `[]`, []string{"the answer must be an object, not an array"}},
		{bugs, `{"title": null, "more": 1}`, []string{"bugs is missing", "more is not allowed", "title must be a string"}},
		{bugs, `{"bugs": [{"file": "a.py", "line": 0, "level": "mid"}, {"line": 1.5}]}`, []string{
			`bugs[0].file must match the pattern`, `bugs[0].level must be one of "low", "high"`, `bugs[0].line must be 1 or more`,
			`bugs[1].file is missing`, `bugs[1].line must be an integer, not 1.5`}},
		{bugs, `{"bugs": [{"file": "a.go", "line": 1}, {"file": "a.go", "line": 1}, {"file": "a.go", "line": 1}, {"file": "a.go", "line": 1}]}`, []string{"bugs must have 3 items or fewer, not 4"}},
		{tree, `{"name": "a", "parts": [{"name": "b", "parts": [{"name": 3}]}]}`, []string{"parts[0].parts[0].name must be a string, not 3"}},
		{`{"type": ["string", "null"], "minLength": 2, "maxLength": 3}`, `null`, nil},
		{`{"type": ["string", "null"], "minLength": 2, "maxLength": 3}`, `"é"`, []string{"must be 2 characters or more, not 1"}},
		{`{"type": "number", "exclusiveMinimum": 0, "maximum": 1000000, "multipleOf": 0.1}`, `0.3`, nil},
		{`{"type": "number", "exclusiveMinimum": 0, "maximum": 1000000, "multipleOf": 0.1}`, `2000000.05`, []string{"1000000 or less", "multiple of 0.1"}},
		{`{"const": {"ok": true}}`, `{"ok": true}`, nil},
		{`{"const": {"ok": true}}`, `{"ok": false}`, []string{`the answer must be {"ok":true}`}},
		{`{"type": "array", "uniqueItems": true, "prefixItems": [{"type": "string"}], "items": {"type": "integer"}}`, `["a", 1, 2]`, nil},
		{`{"type": "array", "uniqueItems": true, "prefixItems": [{"type": "string"}], "items": {"type": "integer"}}`, `[1, "b", "b"]`, []string{"1 and 2 are the same", "[0] must be a string", "[1] must be an integer", "[2] must be an integer"}},
		{`{"anyOf": [{"type": "string"}, {"type": "object", "required": ["a"]}]}`, `{}`, []string{"fits none of the 2 forms"}},
		{`{"oneOf": [{"minimum": 1}, {"maximum": 5}]}`, `3`, []string{"must fit one only"}},
		{`{"allOf": [{"minimum": 1}, {"maximum": 5}], "not": {"const": 4}}`, `4`, []string{"must not fit"}},
		{`{"if": {"required": ["error"]}, "then": {"maxProperties": 1}, "else": {"required": ["value"]}}`, `{"error": "x"}`, nil},
		{`{"if": {"required": ["error"]}, "then": {"maxProperties": 1}, "else": {"required": ["value"]}}`, `{}`, []string{"value is missing"}},
		{`{"patternProperties": {"^x-": {"type": "integer"}}, "additionalProperties": {"type": "string"}}`, `{"x-a": "1", "b c": 2}`, []string{`["b c"] must be a string`, "x-a must be an integer"}},
	} {
		s, err := ParseAnswerSchema([]byte(c.schema))
		if err != nil {
			t.Errorf("%s: %v", c.schema, err)
			continue
		}
		answer, wrong := s.Check(c.reply)
		ok := len(wrong) == len(c.want)
		for i := 0; ok && i < len(wrong); i++ {
			ok = strings.Contains(wrong[i], c.want[i])
		}
		if !ok {
			t.Errorf("%s\n  for %.60s: %q, want %q", c.reply, c.schema, wrong, c.want)
		}
		if len(wrong) == 0 && (len(answer) == 0 || answer[0] == '`') {
			t.Errorf("%s: the answer kept is %q", c.reply, answer)
		}
	}
	s, _ := ParseAnswerSchema([]byte(`{"items": {"type": "string"}}`))
	if _, wrong := s.Check("[" + strings.Repeat("1,", 29) + "1]"); len(wrong) != 11 || wrong[10] != "and 20 more" {
		t.Errorf("30 items wrong: %q", wrong)
	}
}

// What Kyro cannot check is said when the schema is read, before the run.
func TestAnswerSchemaRefusals(t *testing.T) {
	for _, c := range []struct{ schema, want string }{
		{`{"type": "object"`, "it is not JSON"},
		{`["string"]`, "it is not a JSON Schema"},
		{`{"type": "text"}`, `there is no type "text"`},
		{`{"properties": {"a": {"contains": {}}}}`, "the schema, properties.a, contains is a keyword Kyro Code does not check"},
		{`{"properties": {"a": "string"}}`, "a schema is an object, true or false, not a string"},
		{`{"pattern": "(?=x)"}`, "cannot be read"},
		{`{"items": [{"type": "string"}]}`, "prefixItems"},
		{`{"$ref": "other.json"}`, "not a place in this file"},
		{`{"$ref": "#/$defs/a"}`, "names nothing"},
		{`{"$ref": "#"}`, "without an end"},
		{`{"items": {"$ref": "#/$defs/a"}, "$defs": {"a": {"anyOf": [{"$ref": "#/$defs/b"}]}, "b": {"not": {"$ref": "#/$defs/a"}}}}`, "without an end"},
		{`{"required": "a"}`, "must be a list of names"},
		{`{"minLength": -1}`, "must be a whole number"},
		{`{"multipleOf": 0}`, "above 0"},
		{`{"description": "` + strings.Repeat("x", 40<<10) + `"}`, "32 KB is the most"},
	} {
		if _, err := ParseAnswerSchema([]byte(c.schema)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%.80s: %v, want %q", c.schema, err, c.want)
		}
	}
}
