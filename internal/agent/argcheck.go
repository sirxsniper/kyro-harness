package agent

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
)

// A call's arguments are checked against its tool's own schema before it
// runs, whatever the server: the engine that read the call may not have.
// They are checked once fitArgs has made fit what it can (a familiar name
// for an argument, "3" for a number).

// argsMisfits names what in a call's arguments does not fit its tool's
// schema: a required argument missing, one of another type than its own,
// and, where the schema allows no others, one it does not name. Nil when
// they fit. An optional argument sent as null counts as not sent.
func argsMisfits(tool string, args, schema map[string]any) []string {
	props, _ := schema["properties"].(map[string]any)
	var out []string
	for _, name := range nameList(schema["required"]) {
		if readsItself[tool+"."+name] {
			continue
		}
		if v, has := args[name]; !has || v == nil && !allowsNull(props[name]) {
			out = append(out, name+" is missing")
		}
	}
	for _, k := range slices.Sorted(maps.Keys(args)) {
		p, named := props[k]
		if !named {
			if schema["additionalProperties"] == false {
				out = append(out, k+" is not one of its parameters")
			}
			continue
		}
		v := args[k]
		ps, _ := p.(map[string]any)
		if want := typeNames(ps["type"]); v != nil && !readsItself[tool+"."+k] && len(want) > 0 && !fitsType(v, want) {
			out = append(out, fmt.Sprintf("%s must be %s, not %s", k, typesWords(want), valueWords(v)))
		}
	}
	return out
}

// misfitText is the result of a call whose arguments do not fit.
func misfitText(name string, misfits []string) string {
	return fmt.Sprintf("The arguments do not fit %s, so it was not run: %s. Send the call again with arguments that fit its parameters.", name, strings.Join(misfits, "; "))
}

// nameList reads a list of names, such as a schema's required list.
func nameList(v any) []string {
	switch l := v.(type) {
	case []string:
		return l
	case []any:
		var out []string
		for _, x := range l {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// typeNames reads a schema's type: one name or a list of them.
func typeNames(v any) []string {
	if t, ok := v.(string); ok {
		return []string{t}
	}
	return nameList(v)
}

// fitsType reports a value of one of the types named. A type Kyro does
// not know fits anything.
func fitsType(v any, types []string) bool {
	for _, t := range types {
		switch t {
		case "string":
			if _, ok := v.(string); ok {
				return true
			}
		case "integer":
			if f, ok := number(v); ok && f == math.Trunc(f) && !math.IsInf(f, 0) {
				return true
			}
		case "number":
			if _, ok := number(v); ok {
				return true
			}
		case "boolean":
			if _, ok := v.(bool); ok {
				return true
			}
		case "array":
			if _, ok := v.([]any); ok {
				return true
			}
		case "object":
			if _, ok := v.(map[string]any); ok {
				return true
			}
		case "null":
			if v == nil {
				return true
			}
		default:
			return true
		}
	}
	return false
}

func number(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	}
	return 0, false
}

// typesWords names types as a sentence does: "a string or null".
func typesWords(types []string) string {
	words := make([]string, len(types))
	for i, t := range types {
		switch t {
		case "integer", "array", "object":
			words[i] = "an " + t
		case "null":
			words[i] = t
		default:
			words[i] = "a " + t
		}
	}
	return strings.Join(words, " or ")
}

// valueWords names what a value is: a number or true and false as it
// came, anything else by its type.
func valueWords(v any) string {
	switch x := v.(type) {
	case string:
		return "a string"
	case []any:
		return "an array"
	case map[string]any:
		return "an object"
	case bool:
		return fmt.Sprint(x)
	}
	if f, ok := number(v); ok {
		return fmt.Sprint(f)
	}
	return fmt.Sprintf("%T", v)
}

// readsItself are a built-in tool's arguments it reads in more forms than
// its schema names, left to its own reader: jobs' id as "all" or "job 3",
// workflow's confirmed as one item a line, web_fetch's url from its prompt.
var readsItself = map[string]bool{"jobs.id": true, "workflow.confirmed": true, "web_fetch.url": true}

// allowsNull reports a property schema that allows null.
func allowsNull(p any) bool {
	s, _ := p.(map[string]any)
	if s["nullable"] == true || slices.Contains(typeNames(s["type"]), "null") {
		return true
	}
	for _, k := range []string{"anyOf", "oneOf"} {
		if l, ok := s[k].([]any); ok && slices.ContainsFunc(l, allowsNull) {
			return true
		}
	}
	return false
}

// checkSchema is the schema a tool's calls are checked against: an MCP
// tool's own properties where it gives them, else its schema.
func checkSchema(t interface{ Schema() map[string]any }) map[string]any {
	if c, ok := t.(interface{ CheckSchema() map[string]any }); ok {
		return c.CheckSchema()
	}
	return t.Schema()
}
