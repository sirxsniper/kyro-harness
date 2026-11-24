package ext

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// maxToolName is the longest function name OpenAI-style APIs accept.
const maxToolName = 64

// sanitise keeps [a-zA-Z0-9_-] and turns everything else into "_".
func sanitise(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}

// ToolName is the name a server's tool is registered under:
// <server>__<tool>, cleaned to [a-zA-Z0-9_-] and at most 64 characters. A name
// that is too long, or already taken, ends in a short hash of the original
// names so it stays unique and stable.
func ToolName(server, tool string, taken map[string]bool) string {
	name := sanitise(server) + "__" + sanitise(tool)
	if len(name) <= maxToolName && !taken[name] {
		return name
	}
	h := sha256.Sum256([]byte(server + "\x00" + tool))
	suffix := "_" + hex.EncodeToString(h[:4])
	if len(name) > maxToolName-len(suffix) {
		name = name[:maxToolName-len(suffix)]
	}
	return name + suffix
}

// maxSchemaDepth bounds how deep a schema is followed (and how often a
// $ref is expanded).
const maxSchemaDepth = 24

// dropKeys are JSON Schema keywords some OpenAI-style servers refuse or that
// only cost tokens.
var dropKeys = map[string]bool{
	"$schema": true, "$id": true, "$comment": true, "$defs": true, "definitions": true,
	"$anchor": true, "$dynamicRef": true, "$dynamicAnchor": true, "examples": true,
	"prefixItems": true, "unevaluatedProperties": true, "unevaluatedItems": true,
	"dependentSchemas": true, "dependentRequired": true, "if": true, "then": true, "else": true,
	"contentEncoding": true, "contentMediaType": true, "readOnly": true, "writeOnly": true,
}

// CleanSchema turns a tool's input schema into one that OpenAI-style
// function definitions accept: an object with properties at the top, local
// $refs inlined (recursion cut off), nullable types made plain, oneOf
// written as anyOf, arrays given items, required limited to real
// properties, and keywords such servers refuse removed. The input is not
// changed.
func CleanSchema(in map[string]any) map[string]any {
	defs := map[string]any{}
	for _, k := range []string{"definitions", "$defs"} {
		if d, ok := in[k].(map[string]any); ok {
			for name, v := range d {
				defs[k+"/"+name] = v
			}
		}
	}
	c := cleaner{defs: defs}
	out, _ := c.node(in, 0, nil).(map[string]any)
	if out == nil {
		out = map[string]any{}
	}
	out["type"] = "object" // function parameters are always an object
	if _, ok := out["properties"].(map[string]any); !ok {
		out["properties"] = map[string]any{}
	}
	fixRequired(out)
	return out
}

type cleaner struct {
	defs map[string]any
}

// node cleans one schema; refs is the chain of $refs being expanded.
func (c cleaner) node(v any, depth int, refs []string) any {
	m, ok := v.(map[string]any)
	if !ok {
		if b, isBool := v.(bool); isBool {
			if b {
				return map[string]any{}
			}
			return map[string]any{"not": map[string]any{}}
		}
		return map[string]any{}
	}
	if depth > maxSchemaDepth {
		return map[string]any{}
	}
	if ref, ok := m["$ref"].(string); ok {
		return c.ref(m, ref, depth, refs)
	}
	out := map[string]any{}
	for k, val := range m {
		if dropKeys[k] {
			continue
		}
		switch k {
		case "properties", "patternProperties":
			props, ok := val.(map[string]any)
			if !ok {
				continue
			}
			np := make(map[string]any, len(props))
			for name, p := range props {
				np[name] = c.node(p, depth+1, refs)
			}
			out[k] = np
		case "items":
			if list, ok := val.([]any); ok { // tuple form: keep the first
				if len(list) > 0 {
					out[k] = c.node(list[0], depth+1, refs)
				}
				continue
			}
			out[k] = c.node(val, depth+1, refs)
		case "additionalProperties":
			if b, ok := val.(bool); ok {
				out[k] = b
			} else {
				out[k] = c.node(val, depth+1, refs)
			}
		case "not", "contains", "propertyNames":
			out[k] = c.node(val, depth+1, refs)
		case "anyOf", "oneOf", "allOf":
			list, ok := val.([]any)
			if !ok {
				continue
			}
			var keep []any
			for _, branch := range list {
				if raw, ok := branch.(map[string]any); ok && k != "allOf" && isNullType(raw) {
					continue
				}
				keep = append(keep, c.node(branch, depth+1, refs))
			}
			key := k
			if k == "oneOf" {
				key = "anyOf"
			}
			if len(keep) > 0 {
				if prev, ok := out[key].([]any); ok {
					keep = append(prev, keep...)
				}
				out[key] = keep
			}
		case "type":
			if t := plainType(val); t != "" {
				out[k] = t
			}
		default:
			out[k] = val
		}
	}
	// A single remaining branch is the schema itself.
	for _, k := range []string{"anyOf", "allOf"} {
		if list, ok := out[k].([]any); ok && len(list) == 1 {
			delete(out, k)
			for bk, bv := range list[0].(map[string]any) {
				if _, has := out[bk]; !has {
					out[bk] = bv
				}
			}
		}
	}
	if _, has := out["type"]; !has {
		if _, ok := out["properties"]; ok {
			out["type"] = "object"
		} else if _, ok := out["items"]; ok {
			out["type"] = "array"
		}
	}
	if out["type"] == "array" {
		if _, ok := out["items"]; !ok {
			out["items"] = map[string]any{}
		}
	}
	fixRequired(out)
	return out
}

// ref inlines a local $ref; siblings of the $ref (a description, say) win.
func (c cleaner) ref(m map[string]any, ref string, depth int, refs []string) any {
	key := ""
	for _, p := range []string{"#/$defs/", "#/definitions/"} {
		if name, ok := strings.CutPrefix(ref, p); ok {
			key = strings.TrimPrefix(p, "#/") + name
		}
	}
	var out map[string]any
	target, found := c.defs[key]
	recursive := false
	for _, r := range refs {
		if r == key {
			recursive = true
		}
	}
	switch {
	case !found:
		out = map[string]any{}
	case recursive || len(refs) >= 8:
		out = map[string]any{"type": "object"}
	default:
		out, _ = c.node(target, depth+1, append(refs, key)).(map[string]any)
		if out == nil {
			out = map[string]any{}
		}
	}
	siblings := map[string]any{}
	for k, v := range m {
		if k != "$ref" {
			siblings[k] = v
		}
	}
	if len(siblings) > 0 {
		cleaned := c.node(siblings, depth+1, refs).(map[string]any)
		for k, v := range cleaned {
			out[k] = v
		}
	}
	return out
}

// plainType turns ["string","null"] into "string"; "null" alone is dropped.
func plainType(v any) string {
	switch t := v.(type) {
	case string:
		if t == "null" {
			return ""
		}
		return t
	case []any:
		for _, x := range t {
			if s, ok := x.(string); ok && s != "null" {
				return s
			}
		}
	case []string:
		for _, s := range t {
			if s != "null" {
				return s
			}
		}
	}
	return ""
}

// isNullType reports whether a schema allows only null.
func isNullType(m map[string]any) bool {
	t, ok := m["type"]
	return ok && plainType(t) == "" && t != nil
}

// fixRequired keeps only required names that are real properties.
func fixRequired(m map[string]any) {
	raw, ok := m["required"]
	if !ok {
		return
	}
	props, _ := m["properties"].(map[string]any)
	var keep []any
	add := func(s string) {
		if _, ok := props[s]; ok {
			keep = append(keep, s)
		}
	}
	switch r := raw.(type) {
	case []any:
		for _, x := range r {
			if s, ok := x.(string); ok {
				add(s)
			}
		}
	case []string:
		for _, s := range r {
			add(s)
		}
	}
	if len(keep) == 0 {
		delete(m, "required")
		return
	}
	m["required"] = keep
}
