package fakemodel

import (
	"encoding/json"
	"strings"
)

// Request is one request the server got, as tests read it back. It never
// holds a key: only whether one was sent.
type Request struct {
	N      int    `json:"n"`   // its number, from 1
	At     int64  `json:"at"`  // Unix milliseconds
	API    string `json:"api"` // openai or anthropic
	Method string `json:"method"`
	Path   string `json:"path"`
	Model  string `json:"model,omitempty"`
	Stream bool   `json:"stream,omitempty"`
	// Tools are the names of the tools offered.
	Tools []string `json:"tools,omitempty"`
	// System is the system prompt (its text).
	System string `json:"system,omitempty"`
	// Messages is how many messages the request holds (system included).
	Messages int `json:"messages,omitempty"`
	// LastRole is the role of the last message: user, tool or assistant.
	LastRole string `json:"last_role,omitempty"`
	// User is the newest user message's text: what the user wrote, without
	// the notes Kyro adds after it (Notes).
	User string `json:"user,omitempty"`
	// Notes are the notes Kyro added at the end of the newest user message
	// (today's date, what memory knows, guidance), each in its
	// <system-reminder> block as sent.
	Notes string `json:"notes,omitempty"`
	// ToolResult and ToolName are the newest tool result's text and tool,
	// when the last message is a tool result (or results: the last one).
	ToolResult string `json:"tool_result,omitempty"`
	ToolName   string `json:"tool_name,omitempty"`
	// ToolResults are all the tool results after the last assistant
	// message, by call id.
	ToolResults map[string]string `json:"tool_results,omitempty"`
	// Images counts the pictures in the request; ImagesLast those in the
	// newest user message.
	Images     int `json:"images,omitempty"`
	ImagesLast int `json:"images_last,omitempty"`
	// Effort is the reasoning level asked for, if any.
	Effort string `json:"effort,omitempty"`
	// MaxTokens is the reply cap asked for, if any.
	MaxTokens int `json:"max_tokens,omitempty"`
	// Turn names the turn that answered ("default", or "" when none: an
	// error before any turn, a list of models).
	Turn string `json:"turn,omitempty"`
	// Status is the HTTP status sent (200 for a stream, whatever came of it).
	Status int `json:"status"`
	// Outcome: done, error, dropped, hung, gone (the client left first).
	Outcome   string `json:"outcome,omitempty"`
	UserAgent string `json:"user_agent,omitempty"`
	HasKey    bool   `json:"has_key,omitempty"`
	// Body is the request's whole body (kept when Options.KeepBodies).
	Body json.RawMessage `json:"body,omitempty"`
	// Size is the body's size in bytes.
	Size int `json:"size"`
}

// parsed is what matching needs of a request, both APIs alike.
type parsed struct {
	model      string
	stream     bool
	tools      []string
	system     string
	messages   int
	lastRole   string
	user       string
	notes      string
	toolResult string
	toolName   string
	results    map[string]string
	images     int
	imagesLast int
	effort     string
	maxTokens  int
	body       string
}

// openAIRequest reads a chat completions request.
func openAIRequest(b []byte) (parsed, error) {
	var r struct {
		Model    string `json:"model"`
		Stream   bool   `json:"stream"`
		Messages []struct {
			Role       string          `json:"role"`
			Content    json.RawMessage `json:"content"`
			ToolCallID string          `json:"tool_call_id"`
			Name       string          `json:"name"`
			ToolCalls  []struct {
				ID       string `json:"id"`
				Function struct {
					Name string `json:"name"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"messages"`
		Tools []struct {
			Function struct {
				Name string `json:"name"`
			} `json:"function"`
		} `json:"tools"`
		ReasoningEffort string `json:"reasoning_effort"`
		MaxTokens       int    `json:"max_tokens"`
		MaxCompletion   int    `json:"max_completion_tokens"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return parsed{}, err
	}
	p := parsed{model: r.Model, stream: r.Stream, messages: len(r.Messages), effort: r.ReasoningEffort, body: string(b)}
	p.maxTokens = max(r.MaxTokens, r.MaxCompletion)
	for _, t := range r.Tools {
		p.tools = append(p.tools, t.Function.Name)
	}
	callName := map[string]string{}
	lastAssistant := -1
	for i, m := range r.Messages {
		text, imgs := openAIContent(m.Content)
		p.images += imgs
		switch m.Role {
		case "system", "developer":
			if p.system != "" {
				p.system += "\n"
			}
			p.system += text
		case "user":
			p.imagesLast = imgs
			p.user, p.notes = splitNotes(text)
		case "assistant":
			lastAssistant = i
			for _, c := range m.ToolCalls {
				callName[c.ID] = c.Function.Name
			}
		}
		p.lastRole = m.Role
	}
	p.results = map[string]string{}
	for i := lastAssistant + 1; i < len(r.Messages); i++ {
		m := r.Messages[i]
		if m.Role != "tool" {
			continue
		}
		text, _ := openAIContent(m.Content)
		p.results[m.ToolCallID] = text
		p.toolResult = text
		p.toolName = callName[m.ToolCallID]
		if p.toolName == "" {
			p.toolName = m.Name
		}
	}
	if p.lastRole != "tool" {
		p.toolResult, p.toolName = "", ""
	}
	return p, nil
}

// openAIContent is a message's text and how many pictures it holds: a
// string, or parts ({type: text}, {type: image_url}).
func openAIContent(raw json.RawMessage) (string, int) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", 0
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s, 0
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &parts) != nil {
		return string(raw), 0
	}
	var b strings.Builder
	imgs := 0
	for _, pt := range parts {
		switch pt.Type {
		case "text", "input_text":
			b.WriteString(partSep(b.Len(), pt.Text))
			b.WriteString(pt.Text)
		case "image_url", "input_image", "image":
			imgs++
		}
	}
	return b.String(), imgs
}

// anthropicRequest reads a Messages API request.
func anthropicRequest(b []byte) (parsed, error) {
	var r struct {
		Model     string          `json:"model"`
		Stream    bool            `json:"stream"`
		System    json.RawMessage `json:"system"`
		MaxTokens int             `json:"max_tokens"`
		Messages  []struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
		Tools []struct {
			Name string `json:"name"`
		} `json:"tools"`
		OutputConfig struct {
			Effort string `json:"effort"`
		} `json:"output_config"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return parsed{}, err
	}
	p := parsed{model: r.Model, stream: r.Stream, messages: len(r.Messages), maxTokens: r.MaxTokens, effort: r.OutputConfig.Effort, body: string(b)}
	if len(r.System) > 0 {
		p.system, _, _ = anthropicContent(r.System, nil)
		p.messages++
	}
	for _, t := range r.Tools {
		p.tools = append(p.tools, t.Name)
	}
	callName := map[string]string{}
	p.results = map[string]string{}
	for _, m := range r.Messages {
		var results []toolResult
		text, imgs, uses := anthropicContent(m.Content, &results)
		p.images += imgs
		for id, name := range uses {
			callName[id] = name
		}
		switch m.Role {
		case "user":
			if len(results) > 0 {
				p.lastRole = "tool"
				p.results = map[string]string{}
				for _, tr := range results {
					p.results[tr.id] = tr.text
					p.toolResult, p.toolName = tr.text, callName[tr.id]
				}
				if words, notes := splitNotes(text); strings.TrimSpace(words) != "" {
					// Text beside the results: a message the user added.
					p.user, p.notes = words, notes
				}
				continue
			}
			p.imagesLast, p.lastRole = imgs, "user"
			p.user, p.notes = splitNotes(text)
		case "assistant":
			p.lastRole = "assistant"
		}
	}
	if p.lastRole != "tool" {
		p.toolResult, p.toolName = "", ""
	}
	return p, nil
}

type toolResult struct{ id, text string }

// anthropicContent reads a content field: a string or blocks. It returns
// the text, the pictures, the tool_use ids and names, and puts the
// tool_result blocks in results.
func anthropicContent(raw json.RawMessage, results *[]toolResult) (string, int, map[string]string) {
	if len(raw) == 0 || string(raw) == "null" {
		return "", 0, nil
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s, 0, nil
	}
	var blocks []struct {
		Type      string          `json:"type"`
		Text      string          `json:"text"`
		ID        string          `json:"id"`
		Name      string          `json:"name"`
		ToolUseID string          `json:"tool_use_id"`
		Content   json.RawMessage `json:"content"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return string(raw), 0, nil
	}
	var b strings.Builder
	imgs := 0
	uses := map[string]string{}
	for _, bl := range blocks {
		switch bl.Type {
		case "text":
			b.WriteString(partSep(b.Len(), bl.Text))
			b.WriteString(bl.Text)
		case "image":
			imgs++
		case "tool_use":
			uses[bl.ID] = bl.Name
		case "tool_result":
			text, n, _ := anthropicContent(bl.Content, nil)
			imgs += n
			if results != nil {
				*results = append(*results, toolResult{bl.ToolUseID, text})
			}
		}
	}
	return b.String(), imgs, uses
}

// noteOpen starts a note Kyro adds at the end of a message for the model
// (provider.NoteOpen): "\n\n<system-reminder>" in its text, or a text block
// of its own that starts with it. What the user typed never starts one:
// Kyro moves such a marker in by a space.
const noteOpen = "<system-reminder>"

// partSep goes between a message's text parts: a new line, or a paragraph
// before a note in a block of its own, so the text reads as it would in one
// string.
func partSep(written int, next string) string {
	switch {
	case written == 0:
		return ""
	case strings.HasPrefix(next, noteOpen):
		return "\n\n"
	}
	return "\n"
}

// splitNotes is a user message's text as the user wrote it and the notes
// Kyro added after it, so a turn's user pattern and {{user}} see the user's
// words alone: the first message of a conversation carries today's date, a
// message naming something memory knows what it knows.
func splitNotes(s string) (words, notes string) {
	if strings.HasPrefix(s, noteOpen) {
		return "", s
	}
	i := strings.Index(s, "\n\n"+noteOpen)
	if i < 0 {
		return s, ""
	}
	return s[:i], s[i+2:]
}
