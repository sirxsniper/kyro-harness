package agent

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// AnswerSchema is the JSON Schema the last message of a one-task run must
// fit (kyro -p --schema). Kyro checks it itself, whatever the server, so it
// reads the keywords that say what a value is; one it does not know is
// refused when the schema is read, never passed over as if it had been
// checked.
type AnswerSchema struct {
	root  any
	text  string                    // compact, for the prompt
	parts []map[string]any          // every schema in it
	refs  map[string]any            // what each $ref names
	res   map[string]*regexp.Regexp // the patterns, compiled
}

// maxAnswerSchema is the longest schema, which goes in the system prompt.
const maxAnswerSchema = 32 << 10

// schemaNotes are the keywords that say nothing a check could fail on.
var schemaNotes = map[string]bool{"$schema": true, "$id": true, "$comment": true, "title": true, "description": true, "default": true,
	"examples": true, "format": true, "deprecated": true, "readOnly": true, "writeOnly": true, "contentMediaType": true, "contentEncoding": true}

// The keywords checked, by what their value holds.
var (
	schemaOne   = []string{"not", "if", "then", "else", "items", "additionalProperties"}
	schemaLists = []string{"anyOf", "oneOf", "allOf", "prefixItems"}
	schemaMaps  = []string{"properties", "patternProperties", "$defs", "definitions"}
	schemaNums  = []string{"minimum", "maximum", "exclusiveMinimum", "exclusiveMaximum", "multipleOf"}
	schemaSizes = []string{"minLength", "maxLength", "minItems", "maxItems", "minProperties", "maxProperties"}
	schemaTypes = []string{"string", "integer", "number", "boolean", "array", "object", "null"}
)

// ParseAnswerSchema reads a schema, or says what in it Kyro cannot check.
func ParseAnswerSchema(b []byte) (*AnswerSchema, error) {
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	s := &AnswerSchema{refs: map[string]any{}, res: map[string]*regexp.Regexp{}}
	if err := json.Unmarshal(b, &s.root); err != nil {
		return nil, fmt.Errorf("it is not JSON: %v", err)
	}
	if _, ok := s.root.(map[string]any); !ok {
		return nil, errors.New(`it is not a JSON Schema: that is an object, such as {"type": "object"}`)
	}
	var c bytes.Buffer
	json.Compact(&c, b)
	if s.text = c.String(); len(s.text) > maxAnswerSchema {
		return nil, fmt.Errorf("it is %d KB long, and the model is given all of it: %d KB is the most", len(s.text)>>10, maxAnswerSchema>>10)
	}
	if err := s.read(s.root, "the schema"); err != nil {
		return nil, err
	}
	for _, m := range s.parts {
		if s.circles(m, nil) {
			return nil, errors.New("it refers back to itself without an end: a $ref to a schema it stands in must be for a part of the value, such as its items")
		}
	}
	return s, nil
}

// read goes through a schema and those in it: every keyword is one Kyro
// knows, with a value of the kind it takes. where names the place.
func (s *AnswerSchema) read(v any, where string) error {
	if _, ok := v.(bool); ok {
		return nil
	}
	m, ok := v.(map[string]any)
	if !ok {
		return fmt.Errorf("%s: a schema is an object, true or false, not %s", where, valueWords(v))
	}
	s.parts = append(s.parts, m)
	for _, k := range slices.Sorted(maps.Keys(m)) {
		if err := s.readKeyword(k, m[k], where+", "+k); err != nil {
			return err
		}
	}
	return nil
}

func (s *AnswerSchema) readKeyword(k string, x any, at string) error {
	switch {
	case schemaNotes[k], k == "const":
	case k == "type":
		names := typeNames(x)
		if len(names) == 0 {
			return fmt.Errorf("%s names no type", at)
		}
		for _, n := range names {
			if !slices.Contains(schemaTypes, n) {
				return fmt.Errorf("%s: there is no type %q, only %s", at, n, strings.Join(schemaTypes, ", "))
			}
		}
	case k == "enum":
		if l, ok := x.([]any); !ok || len(l) == 0 {
			return fmt.Errorf("%s must be a list of values", at)
		}
	case k == "required":
		if l, ok := x.([]any); !ok || len(nameList(l)) != len(l) {
			return fmt.Errorf("%s must be a list of names", at)
		}
	case k == "uniqueItems":
		if _, ok := x.(bool); !ok {
			return fmt.Errorf("%s must be true or false", at)
		}
	case slices.Contains(schemaNums, k):
		if n, ok := x.(float64); !ok || k == "multipleOf" && n <= 0 {
			return fmt.Errorf("%s must be a number (above 0 for multipleOf)", at)
		}
	case slices.Contains(schemaSizes, k):
		if n, ok := x.(float64); !ok || n < 0 || n != math.Trunc(n) {
			return fmt.Errorf("%s must be a whole number", at)
		}
	case k == "pattern":
		p, ok := x.(string)
		if !ok {
			return fmt.Errorf("%s must be a string", at)
		}
		return s.readPattern(p, at)
	case k == "$ref":
		r, _ := x.(string)
		if _, done := s.refs[r]; done {
			return nil
		}
		t, err := s.named(r)
		if err != nil {
			return fmt.Errorf("%s: %v", at, err)
		}
		s.refs[r] = t
		return s.read(t, r) // it may stand outside $defs
	case slices.Contains(schemaOne, k):
		if _, list := x.([]any); list && k == "items" {
			return fmt.Errorf("%s: a schema for each place in the list is written prefixItems", at)
		}
		return s.read(x, at)
	case slices.Contains(schemaLists, k):
		l, ok := x.([]any)
		if !ok || len(l) == 0 {
			return fmt.Errorf("%s must be a list of schemas", at)
		}
		for i, e := range l {
			if err := s.read(e, fmt.Sprintf("%s[%d]", at, i)); err != nil {
				return err
			}
		}
	case slices.Contains(schemaMaps, k):
		o, ok := x.(map[string]any)
		if !ok {
			return fmt.Errorf("%s must be an object of schemas", at)
		}
		for _, n := range slices.Sorted(maps.Keys(o)) {
			if k == "patternProperties" {
				if err := s.readPattern(n, at); err != nil {
					return err
				}
			}
			if err := s.read(o[n], at+"."+n); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("%s is a keyword Kyro Code does not check: leave it out", at)
	}
	return nil
}

func (s *AnswerSchema) readPattern(p, at string) error {
	if s.res[p] != nil {
		return nil
	}
	re, err := regexp.Compile(p)
	if err != nil {
		return fmt.Errorf("%s: the pattern %q cannot be read: %v", at, p, err)
	}
	s.res[p] = re
	return nil
}

// named is the part of the schema a $ref names: "#", or "#/$defs/item".
func (s *AnswerSchema) named(ref string) (any, error) {
	p, ok := strings.CutPrefix(ref, "#")
	if !ok || p != "" && !strings.HasPrefix(p, "/") {
		return nil, fmt.Errorf("%q is not a place in this file: write \"#/$defs/<name>\"", ref)
	}
	at := s.root
	for _, k := range strings.Split(p, "/")[1:] {
		k = strings.ReplaceAll(strings.ReplaceAll(k, "~1", "/"), "~0", "~")
		var next any
		found := false
		switch x := at.(type) {
		case map[string]any:
			next, found = x[k]
		case []any:
			if i, err := strconv.Atoi(k); err == nil && i >= 0 && i < len(x) {
				next, found = x[i], true
			}
		}
		if !found {
			return nil, fmt.Errorf("%q names nothing in the schema", ref)
		}
		at = next
	}
	return at, nil
}

// circles reports a schema that leads back to one of those on the way to it
// (path) for the same value, as {"$ref": "#"} does: no check would end. One
// that names itself for a part of the value, a tree, is fine: values end.
func (s *AnswerSchema) circles(v any, path []uintptr) bool {
	m, ok := v.(map[string]any)
	if !ok {
		return false
	}
	id := reflect.ValueOf(m).Pointer()
	if slices.Contains(path, id) {
		return true
	}
	path = append(path[:len(path):len(path)], id)
	if r, ok := m["$ref"].(string); ok && s.circles(s.refs[r], path) {
		return true
	}
	for _, k := range []string{"not", "if", "then", "else"} {
		if s.circles(m[k], path) {
			return true
		}
	}
	for _, k := range []string{"anyOf", "oneOf", "allOf"} {
		l, _ := m[k].([]any)
		if slices.ContainsFunc(l, func(e any) bool { return s.circles(e, path) }) {
			return true
		}
	}
	return false
}

// Prompt is the section of the system prompt that asks for the answer.
func (s *AnswerSchema) Prompt() string {
	return "\n\n# The answer of this run\n\nA script reads this run. Work as usual, then make your last message one JSON value and nothing else: no words before or after it, no code fence. It must fit this JSON Schema:\n\n" +
		s.text + "\n\nThis is for your last message only: a subagent answers as its own task asks."
}

// reFence is an answer that is one code block.
var reFence = regexp.MustCompile("(?s)^```[A-Za-z]*[ \t]*\r?\n(.*?)\r?\n?[ \t]*```$")

// Check reads the answer in a reply: the JSON as it came, without a code
// fence around all of it, and what in it does not fit the schema (nil when
// it fits). The JSON is nil when the reply is not JSON.
func (s *AnswerSchema) Check(reply string) (json.RawMessage, []string) {
	reply = strings.TrimSpace(reply)
	if reply == "" {
		return nil, []string{"there is no answer"}
	}
	if m := reFence.FindStringSubmatch(reply); m != nil {
		reply = strings.TrimSpace(m[1])
	}
	var v any
	if err := json.Unmarshal([]byte(reply), &v); err != nil {
		return nil, []string{"the answer is not one JSON value and nothing else: " + err.Error()}
	}
	wrong := s.misfits(s.root, v, "")
	if n := len(wrong) - 10; n > 0 {
		wrong = append(wrong[:10:10], fmt.Sprintf("and %d more", n))
	}
	return json.RawMessage(reply), wrong
}

// misfits names what in a value does not fit a schema; at is where the
// value is in the answer ("" for all of it).
func (s *AnswerSchema) misfits(schema, v any, at string) []string {
	if ok, plain := schema.(bool); plain {
		if ok {
			return nil
		}
		return []string{placeWords(at) + " is not allowed"}
	}
	m, _ := schema.(map[string]any)
	var out []string
	say := func(format string, args ...any) {
		out = append(out, placeWords(at)+" "+fmt.Sprintf(format, args...))
	}
	if r, ok := m["$ref"].(string); ok {
		out = append(out, s.misfits(s.refs[r], v, at)...)
	}
	if want := typeNames(m["type"]); len(want) > 0 && !fitsType(v, want) {
		say("must be %s, not %s", typesWords(want), valueWords(v))
		return out // the rest would only say it again
	}
	if l, ok := m["enum"].([]any); ok && !slices.ContainsFunc(l, func(e any) bool { return reflect.DeepEqual(e, v) }) {
		say("must be one of %s", valuesText(l))
	}
	if c, ok := m["const"]; ok && !reflect.DeepEqual(c, v) {
		say("must be %s", valuesText([]any{c}))
	}
	// limit says words with the keyword's number when over holds for it.
	limit := func(k string, over func(n float64) bool, words string) {
		if n, ok := m[k].(float64); ok && over(n) {
			say(words, numText(n))
		}
	}
	switch x := v.(type) {
	case float64:
		limit("minimum", func(n float64) bool { return x < n }, "must be %s or more")
		limit("maximum", func(n float64) bool { return x > n }, "must be %s or less")
		limit("exclusiveMinimum", func(n float64) bool { return x <= n }, "must be more than %s")
		limit("exclusiveMaximum", func(n float64) bool { return x >= n }, "must be less than %s")
		limit("multipleOf", func(n float64) bool { return !wholeTimes(x, n) }, "must be a multiple of %s")
	case string:
		size := float64(utf8.RuneCountInString(x))
		limit("minLength", func(n float64) bool { return size < n }, "must be %s characters or more, not "+numText(size))
		limit("maxLength", func(n float64) bool { return size > n }, "must be %s characters or fewer, not "+numText(size))
		if p, ok := m["pattern"].(string); ok && !s.res[p].MatchString(x) {
			say("must match the pattern %s", p)
		}
	case []any:
		size := float64(len(x))
		limit("minItems", func(n float64) bool { return size < n }, "must have %s items or more, not "+numText(size))
		limit("maxItems", func(n float64) bool { return size > n }, "must have %s items or fewer, not "+numText(size))
		if m["uniqueItems"] == true {
			for i := range x {
				if j := slices.IndexFunc(x[:i], func(e any) bool { return reflect.DeepEqual(e, x[i]) }); j >= 0 {
					say("must not hold the same item twice: %d and %d are the same", j, i)
					break
				}
			}
		}
		first, _ := m["prefixItems"].([]any)
		rest, hasRest := m["items"]
		for i, e := range x {
			p := fmt.Sprintf("%s[%d]", at, i)
			if i < len(first) {
				out = append(out, s.misfits(first[i], e, p)...)
			} else if hasRest {
				out = append(out, s.misfits(rest, e, p)...)
			}
		}
	case map[string]any:
		size := float64(len(x))
		limit("minProperties", func(n float64) bool { return size < n }, "must have %s properties or more, not "+numText(size))
		limit("maxProperties", func(n float64) bool { return size > n }, "must have %s properties or fewer, not "+numText(size))
		out = append(out, s.propMisfits(m, x, at)...)
	}
	return append(out, s.groupMisfits(m, v, at)...)
}

// propMisfits is misfits for the keywords about an object's properties.
func (s *AnswerSchema) propMisfits(m, x map[string]any, at string) []string {
	var out []string
	for _, name := range nameList(m["required"]) {
		if _, has := x[name]; !has {
			out = append(out, propAt(at, name)+" is missing")
		}
	}
	props, _ := m["properties"].(map[string]any)
	pats, _ := m["patternProperties"].(map[string]any)
	other, hasOther := m["additionalProperties"]
	for _, k := range slices.Sorted(maps.Keys(x)) {
		p, named := props[k]
		if named {
			out = append(out, s.misfits(p, x[k], propAt(at, k))...)
		}
		for _, re := range slices.Sorted(maps.Keys(pats)) {
			if s.res[re].MatchString(k) {
				named = true
				out = append(out, s.misfits(pats[re], x[k], propAt(at, k))...)
			}
		}
		if !named && hasOther {
			out = append(out, s.misfits(other, x[k], propAt(at, k))...)
		}
	}
	return out
}

// groupMisfits is misfits for the keywords that put schemas together.
func (s *AnswerSchema) groupMisfits(m map[string]any, v any, at string) []string {
	var out []string
	all, _ := m["allOf"].([]any)
	for _, e := range all {
		out = append(out, s.misfits(e, v, at)...)
	}
	for _, k := range []string{"anyOf", "oneOf"} {
		l, ok := m[k].([]any)
		if !ok {
			continue
		}
		fit := 0
		var near []string // what is wrong with the form it is closest to
		for _, e := range l {
			w := s.misfits(e, v, at)
			if len(w) == 0 {
				fit++
			} else if near == nil || len(w) < len(near) {
				near = w
			}
		}
		switch {
		case fit == 0:
			out = append(out, fmt.Sprintf("%s fits none of the %d forms it may have (for the closest: %s)", placeWords(at), len(l), strings.Join(near[:min(3, len(near))], "; ")))
		case fit > 1 && k == "oneOf":
			out = append(out, fmt.Sprintf("%s fits %d of the forms it may have, and must fit one only", placeWords(at), fit))
		}
	}
	if n, ok := m["not"]; ok && len(s.misfits(n, v, at)) == 0 {
		out = append(out, placeWords(at)+" must not fit "+valuesText([]any{n}))
	}
	if c, ok := m["if"]; ok {
		next, has := m["then"]
		if len(s.misfits(c, v, at)) > 0 {
			next, has = m["else"]
		}
		if has {
			out = append(out, s.misfits(next, v, at)...)
		}
	}
	return out
}

// wholeTimes reports x as a whole number of times n, as decimals are
// written: 0.3 is three times 0.1.
func wholeTimes(x, n float64) bool {
	q := x / n
	return math.Abs(q-math.Round(q)) <= 1e-9*math.Max(1, math.Abs(q))
}

func numText(n float64) string { return strconv.FormatFloat(n, 'f', -1, 64) }

// placeWords is a place in the answer at the start of a sentence.
func placeWords(at string) string {
	if at == "" {
		return "the answer"
	}
	return at
}

var rePlainName = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$-]*$`)

// propAt is the place of a property of the value at at.
func propAt(at, name string) string {
	switch {
	case !rePlainName.MatchString(name):
		return at + "[" + strconv.Quote(name) + "]"
	case at == "":
		return name
	}
	return at + "." + name
}

// valuesText lists values as JSON writes them, the first 300 characters.
func valuesText(l []any) string {
	words := make([]string, len(l))
	for i, v := range l {
		b, _ := json.Marshal(v)
		words[i] = string(b)
	}
	r := []rune(strings.Join(words, ", "))
	if len(r) > 300 {
		return string(r[:300]) + "..."
	}
	return string(r)
}
