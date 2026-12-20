package provider

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// callTag is a random part for the IDs Kyro makes for tool calls written as
// text, new for each reply: an ID is then never the same as one an earlier
// reply, or another run of Kyro, made, so a session log never holds two
// calls under one ID.
func callTag() string {
	var b [4]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

var (
	reToolCall  = regexp.MustCompile(`(?s)<tool_call>\s*(.*?)\s*</tool_call>`)
	reFunction  = regexp.MustCompile(`(?s)<function=([^>\s]+)>\s*(.*?)\s*</function>`)
	reParameter = regexp.MustCompile(`(?s)<parameter=([^>\s]+)>\n?(.*?)\n?</parameter>`)
	reThink     = regexp.MustCompile(`(?s)^\s*<think>(.*?)</think>\s*`)
)

// SplitThink moves a leading <think>…</think> block out of content, for
// servers that put reasoning inside the content field.
func SplitThink(content string) (reasoning, rest string) {
	m := reThink.FindStringSubmatchIndex(content)
	if m == nil {
		// A server may drop the opening tag because the template already wrote it.
		if i := strings.Index(content, "</think>"); i >= 0 && !strings.Contains(content[:i], "<think>") && !strings.Contains(content[:i], "<tool_call>") {
			return strings.TrimSpace(content[:i]), strings.TrimSpace(content[i+len("</think>"):])
		}
		return "", content
	}
	return strings.TrimSpace(content[m[2]:m[3]]), content[m[1]:]
}

// ParseTextToolCalls reads tool calls written as text, for a reply with no
// tool_calls, whatever the model: the XML tool-call format
// (<tool_call><function=name><parameter=key>value</parameter></function></tool_call>)
// or the older JSON-in-tags form. It returns the calls and the content with
// those blocks removed. schema maps tool name to its parameter types so values
// such as numbers and booleans are decoded to the right type.
func ParseTextToolCalls(content string, schema map[string]map[string]string) ([]ToolCall, string) {
	if !strings.Contains(content, "<tool_call>") && !strings.Contains(content, "<function=") {
		return nil, content
	}
	var calls []ToolCall
	tag := callTag()
	add := func(name string, args map[string]any) {
		b, _ := json.Marshal(args)
		calls = append(calls, ToolCall{
			ID:       fmt.Sprintf("call_text_%s_%d", tag, len(calls)+1),
			Type:     "function",
			Function: FuncCall{Name: name, Arguments: string(b)},
		})
	}
	parseBody := func(body string) bool {
		if fm := reFunction.FindStringSubmatch(body); fm != nil {
			name := fm[1]
			args := map[string]any{}
			for _, pm := range reParameter.FindAllStringSubmatch(fm[2], -1) {
				args[pm[1]] = typedValue(pm[2], schema[name][pm[1]])
			}
			add(name, args)
			return true
		}
		var j struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal([]byte(strings.TrimSpace(body)), &j); err == nil && j.Name != "" {
			if j.Arguments == nil {
				j.Arguments = map[string]any{}
			}
			add(j.Name, j.Arguments)
			return true
		}
		return false
	}
	rest := reToolCall.ReplaceAllStringFunc(content, func(block string) string {
		m := reToolCall.FindStringSubmatch(block)
		if parseBody(m[1]) {
			return ""
		}
		return block
	})
	// A bare <function=…> block without the outer tags.
	if len(calls) == 0 {
		rest = reFunction.ReplaceAllStringFunc(rest, func(block string) string {
			if parseBody(block) {
				return ""
			}
			return block
		})
	}
	return calls, strings.TrimSpace(rest)
}

// typedValue decodes a parameter value using the schema type when known.
func typedValue(raw, typ string) any {
	v := raw
	switch typ {
	case "string", "":
		if typ == "" {
			t := strings.TrimSpace(v)
			if t == "true" || t == "false" {
				return t == "true"
			}
			if (strings.HasPrefix(t, "{") && strings.HasSuffix(t, "}")) || (strings.HasPrefix(t, "[") && strings.HasSuffix(t, "]")) {
				var x any
				if json.Unmarshal([]byte(t), &x) == nil {
					return x
				}
			}
		}
		return v
	case "integer", "number":
		var n json.Number
		if json.Unmarshal([]byte(strings.TrimSpace(v)), &n) == nil {
			if typ == "integer" {
				if i, err := n.Int64(); err == nil {
					return i
				}
			}
			if f, err := n.Float64(); err == nil {
				return f
			}
		}
		return v
	case "boolean":
		return strings.EqualFold(strings.TrimSpace(v), "true")
	default: // array, object
		var x any
		if json.Unmarshal([]byte(strings.TrimSpace(v)), &x) == nil {
			return x
		}
		return v
	}
}

// SchemaTypes builds the name→param→type map ParseTextToolCalls needs.
func SchemaTypes(defs []ToolDef) map[string]map[string]string {
	out := map[string]map[string]string{}
	for _, d := range defs {
		m := map[string]string{}
		if props, ok := d.Function.Parameters["properties"].(map[string]any); ok {
			for k, p := range props {
				if pm, ok := p.(map[string]any); ok {
					if t, ok := pm["type"].(string); ok {
						m[k] = t
					}
				}
			}
		}
		out[d.Function.Name] = m
	}
	return out
}

// canonJSON is a JSON object written in one canonical way, to compare calls.
func canonJSON(s string) string {
	var v any
	if json.Unmarshal([]byte(s), &v) != nil {
		return s
	}
	b, _ := json.Marshal(v)
	return string(b)
}

// trailingCalls finds tool calls that end the reasoning: the model wrote
// them in its tool-call format as the last thing before it stopped
// thinking, meaning to run them, but the server left them in the reasoning
// instead of returning them as calls. Only complete calls to known tools
// with nothing after them count; a call drafted in the middle of the
// thinking, followed by more thought, is left alone. It returns the calls
// and the reasoning without them.
func trailingCalls(reasoning string, schema map[string]map[string]string) ([]ToolCall, string) {
	r := strings.TrimRight(reasoning, " \t\r\n")
	start := len(r)
	for {
		end := strings.TrimRight(r[:start], " \t\r\n")
		if !strings.HasSuffix(end, "</tool_call>") {
			break
		}
		open := strings.LastIndex(end, "<tool_call>")
		if open < 0 {
			break
		}
		if body := end[open+len("<tool_call>") : len(end)-len("</tool_call>")]; strings.Contains(body, "</tool_call>") {
			break
		}
		start = open
	}
	if start == len(r) || strings.Count(r[:start], "```")%2 == 1 {
		return nil, reasoning
	}
	calls, rest := ParseTextToolCalls(r[start:], schema)
	if len(calls) == 0 || strings.TrimSpace(rest) != "" {
		return nil, reasoning
	}
	tag := callTag()
	for i := range calls {
		if _, ok := schema[calls[i].Function.Name]; !ok {
			return nil, reasoning
		}
		calls[i].ID = fmt.Sprintf("call_think_%s_%d", tag, i+1)
	}
	return calls, strings.TrimSpace(r[:start])
}

// leakedThink finds a closing think tag on its own line in a reply whose
// reasoning came separately, outside any code block: what comes before it is
// the end of the reasoning, what follows is the answer.
func leakedThink(content string) (tail, rest string, ok bool) {
	i := strings.Index(content, "</think>")
	if i < 0 {
		return "", content, false
	}
	before, after := content[:i], content[i+len("</think>"):]
	lineStart := strings.TrimRight(before, " \t")
	if lineStart != "" && !strings.HasSuffix(lineStart, "\n") {
		return "", content, false // the tag is part of a sentence, not a marker
	}
	if strings.Count(before, "```")%2 == 1 {
		return "", content, false // inside a code block
	}
	before = strings.Replace(before, "<think>", "", 1)
	return strings.TrimSpace(before), strings.TrimLeft(after, " \t\r\n"), true
}
