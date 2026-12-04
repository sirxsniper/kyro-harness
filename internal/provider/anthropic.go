package provider

// Anthropic's Messages API, through Anthropic's own Go SDK. Kyro's messages
// stay in the OpenAI shape everywhere else; they are turned into Messages API
// turns here, and a streamed reply back into a Result.
//
// What this keeps in mind:
//   - Nothing is read from the environment or profile files: the address
//     and key are the ones the server was saved with. The SDK's own retries
//     are off; Kyro's retry loop and its notices are used instead.
//   - Thinking is adaptive, shown as a summary, and Kyro's reasoning level is
//     sent as the effort, where the model takes one. Nothing for the local
//     engine (sampling settings, reasoning_content, Kyro console headers) is
//     ever sent.
//   - The prompt is cached: the system prompt (with the tools before it) has
//     its own breakpoint, and the conversation is cached up to its last
//     block, so each step of a long agent loop reads what came before from
//     the cache. A long reply gets breakpoints of its own in between, so the
//     previous step's entry is always within the cache's reach.
//   - A reply's thinking blocks are signed. They are kept on the assistant
//     message with their place among its text and calls (Message.Blocks) and
//     sent back exactly as they came. When the server says the conversation
//     before them changed, the call is sent again once without any of them.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
	"github.com/anthropics/anthropic-sdk-go/v2/packages/param"
)

// antState is what a client of Anthropic keeps: the SDK's two services Kyro
// uses, made on first use, and the models it has read.
type antState struct {
	once     sync.Once
	messages anthropic.MessageService
	list     anthropic.ModelService
	mu       sync.Mutex
	models   map[string]ModelInfo
}

// antMaxTokens is max_tokens when neither the call nor the model says: the
// size Anthropic's documentation starts streamed replies at.
const antMaxTokens = 64000

// antInit makes the SDK's messages and models services on first use. They
// are made on their own, not through the SDK's whole client, which would
// bring every other service of the API into the binary. Made this way they
// read nothing from the environment (no ANTHROPIC_* variables, no profile
// files): only the address and key given here.
func (c *Client) antInit() {
	c.ant.once.Do(func() {
		// The SDK's paths start with v1/: the address is given without it.
		base := strings.TrimSuffix(strings.TrimRight(c.BaseURL, "/"), "/v1")
		opts := []option.RequestOption{
			option.WithBaseURL(base),
			option.WithMaxRetries(0),
			option.WithoutOpenTelemetry(),
			option.WithOpenTelemetryPropagation(false),
		}
		if c.HTTP != nil {
			opts = append(opts, option.WithHTTPClient(c.HTTP))
		}
		if c.APIKey != "" {
			opts = append(opts, option.WithAPIKey(c.APIKey), option.WithHeader("x-api-key", c.APIKey))
		}
		c.ant.messages = anthropic.NewMessageService(opts...)
		c.ant.list = anthropic.NewModelService(opts...)
	})
}

func (c *Client) antMessageService() *anthropic.MessageService { c.antInit(); return &c.ant.messages }
func (c *Client) antModelService() *anthropic.ModelService     { c.antInit(); return &c.ant.list }

// antModels lists the models the key may use, retired ones left out.
func (c *Client) antModels(ctx context.Context) ([]ModelInfo, error) {
	pager := c.antModelService().ListAutoPaging(ctx, anthropic.ModelListParams{Limit: anthropic.Int(100)})
	var out []ModelInfo
	for pager.Next() {
		m := pager.Current()
		if m.Lifecycle == anthropic.ModelInfoLifecycleRetired {
			continue
		}
		out = append(out, antInfo(m))
	}
	if err := pager.Err(); err != nil {
		return nil, c.antError(ctx, err)
	}
	c.ant.mu.Lock()
	if c.ant.models == nil {
		c.ant.models = map[string]ModelInfo{}
	}
	for _, m := range out {
		c.ant.models[m.ID] = m
	}
	c.ant.mu.Unlock()
	return out, nil
}

// antPing measures how long listing one model takes.
func (c *Client) antPing(ctx context.Context) (time.Duration, error) {
	start := time.Now()
	if _, err := c.antModelService().List(ctx, anthropic.ModelListParams{Limit: anthropic.Int(1)}); err != nil {
		return 0, c.antError(ctx, err)
	}
	return time.Since(start), nil
}

// antModel is what Kyro knows of a model: read with the list, else asked for
// once. known is false when the server would not say.
func (c *Client) antModel(ctx context.Context, id string) (info ModelInfo, known bool) {
	c.ant.mu.Lock()
	m, ok := c.ant.models[id]
	c.ant.mu.Unlock()
	if ok || id == "" {
		return m, ok
	}
	got, err := c.antModelService().Get(ctx, id, anthropic.ModelGetParams{})
	if err != nil || got == nil {
		return ModelInfo{ID: id}, false
	}
	m = antInfo(*got)
	c.ant.mu.Lock()
	if c.ant.models == nil {
		c.ant.models = map[string]ModelInfo{}
	}
	c.ant.models[id] = m
	c.ant.mu.Unlock()
	return m, true
}

// antInfo is a model as Kyro describes models: the context window from
// max_input_tokens, the longest reply from max_tokens, and the reasoning
// levels and thinking modes it takes.
func antInfo(m anthropic.ModelInfo) ModelInfo {
	caps := m.Capabilities
	mi := ModelInfo{
		ID: m.ID, OwnedBy: "anthropic",
		Context: int(m.MaxInputTokens), MaxOutput: int(m.MaxTokens),
		Vision: caps.ImageInput.Supported, ToolsNative: true, ReasoningSeparate: true,
		AdaptiveThinking: caps.Thinking.Types.Adaptive.Supported,
	}
	switch {
	case caps.Thinking.Types.Disabled.Supported:
		mi.ThinkingOff = "disabled"
	case caps.Thinking.Types.BetweenTools.Supported:
		mi.ThinkingOff = "between_tools"
	}
	if caps.Effort.Supported {
		for _, l := range []struct {
			name string
			ok   bool
		}{{"low", caps.Effort.Low.Supported}, {"medium", caps.Effort.Medium.Supported}, {"high", caps.Effort.High.Supported},
			{"xhigh", caps.Effort.Xhigh.Supported}, {"max", caps.Effort.Max.Supported}} {
			if l.ok {
				mi.EffortLevels = append(mi.EffortLevels, l.name)
			}
		}
	}
	if len(mi.EffortLevels) > 0 {
		// The list does not say the default; the documentation does: medium
		// on Claude Opus 5.5 and Claude Haiku 5.5, high on the others.
		mi.DefaultEffort = "high"
		if strings.HasPrefix(m.ID, "claude-opus-5-5") || strings.HasPrefix(m.ID, "claude-haiku-5-5") {
			mi.DefaultEffort = "medium"
		}
	}
	if mi.AdaptiveThinking && mi.ThinkingOff != "" {
		mi.EffortLevels = append([]string{"none"}, mi.EffortLevels...)
	}
	return mi
}

// antEfforts are the reasoning levels Kyro sends as output_config effort.
var antEfforts = map[string]anthropic.OutputConfigEffort{
	"low": anthropic.OutputConfigEffortLow, "medium": anthropic.OutputConfigEffortMedium, "high": anthropic.OutputConfigEffortHigh,
	"xhigh": anthropic.OutputConfigEffortXhigh, "max": anthropic.OutputConfigEffortMax,
}

// antParams builds the request. dropThinking leaves the signed reasoning of
// earlier replies out.
func antParams(r Request, info ModelInfo, known, dropThinking bool) anthropic.MessageNewParams {
	maxTok := r.MaxTokens
	if maxTok <= 0 {
		maxTok = info.MaxOutput
	}
	if maxTok <= 0 {
		maxTok = antMaxTokens
	}
	if info.MaxOutput > 0 && maxTok > info.MaxOutput {
		maxTok = info.MaxOutput
	}
	system, msgs := antMessages(r.Messages, dropThinking)
	p := anthropic.MessageNewParams{
		Model:     r.Model,
		MaxTokens: int64(maxTok),
		Messages:  msgs,
		Tools:     antTools(r.Tools),
		// The conversation is cached up to its last block, so the next step
		// reads all of it from the cache.
		CacheControl: anthropic.NewCacheControlEphemeralParam(),
	}
	for i, s := range system {
		b := anthropic.TextBlockParam{Text: s}
		if i == len(system)-1 {
			b.CacheControl = anthropic.NewCacheControlEphemeralParam() // the tools and the system prompt
		}
		p.System = append(p.System, b)
	}
	switch {
	case r.Effort == "none" && info.ThinkingOff == "disabled":
		off := anthropic.NewThinkingConfigDisabledParam()
		p.Thinking = anthropic.ThinkingConfigParamUnion{OfDisabled: &off}
	case r.Effort == "none" && info.ThinkingOff == "between_tools":
		off := anthropic.NewThinkingConfigBetweenToolsParam()
		p.Thinking = anthropic.ThinkingConfigParamUnion{OfBetweenTools: &off}
	case info.AdaptiveThinking:
		p.Thinking = anthropic.ThinkingConfigParamUnion{OfAdaptive: &anthropic.ThinkingConfigAdaptiveParam{
			Display: anthropic.ThinkingConfigAdaptiveDisplaySummarized, // the reasoning is shown as it comes
		}}
	}
	if eff, ok := antEfforts[r.Effort]; ok && (!known || antHas(info.EffortLevels, r.Effort)) {
		p.OutputConfig = anthropic.OutputConfigParam{Effort: eff}
	}
	return p
}

func antHas(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// antTools are Kyro's tools as Messages API tools. Each schema is the bytes
// json.Marshal gives (map keys sorted), the same every call, which the
// prompt cache needs. Inputs stream as they are written; Kyro checks them
// before a tool runs.
func antTools(defs []ToolDef) []anthropic.ToolUnionParam {
	var out []anthropic.ToolUnionParam
	for _, d := range defs {
		schema := d.Function.Parameters
		if _, ok := schema["type"]; !ok {
			s := map[string]any{"type": "object"}
			for k, v := range schema {
				s[k] = v
			}
			schema = s
		}
		raw, err := json.Marshal(schema)
		if err != nil {
			raw = []byte(`{"type":"object"}`)
		}
		t := anthropic.ToolParam{
			Name:                d.Function.Name,
			InputSchema:         param.Override[anthropic.ToolInputSchemaParam](json.RawMessage(raw)),
			EagerInputStreaming: anthropic.Bool(true),
		}
		if d.Function.Description != "" {
			t.Description = anthropic.String(d.Function.Description)
		}
		out = append(out, anthropic.ToolUnionParam{OfTool: &t})
	}
	return out
}

// antMessages turns Kyro's messages into the system prompt and the Messages
// API's turns: tool results become tool_result blocks of one user turn (with
// what follows them before the next reply), turns of the same role are
// joined, empty text is left out, and every call gets a result. The notes
// Kyro added at the end of a tool's result (what the user wrote during the
// turn, guidance) are not part of what the tool returned: they go after the
// last tool_result of that turn as text blocks, each note a block of its
// own, so the user's words never read as a tool's output. The same messages
// always give the same turns, so a conversation sent again is the same
// prefix.
func antMessages(msgs []Message, dropThinking bool) ([]string, []anthropic.MessageParam) {
	type turn struct {
		user   bool
		blocks []anthropic.ContentBlockParamUnion
	}
	var (
		system  []string
		turns   []turn
		count   int                                // blocks in turns so far
		from    = -1                               // where the last reply starts in those blocks (-1: no reply)
		pending []string                           // the last reply's call ids still without a result, in order
		ids     map[string]string                  // the last reply's call ids as Kyro has them, to the ids sent
		trail   []anthropic.ContentBlockParamUnion // text that follows the tool results of this turn
		used    = map[string]bool{}
		leading = true
	)
	add := func(user bool, blocks ...anthropic.ContentBlockParamUnion) {
		if len(blocks) == 0 {
			return
		}
		count += len(blocks)
		if n := len(turns); n > 0 && turns[n-1].user == user {
			turns[n-1].blocks = append(turns[n-1].blocks, blocks...)
			return
		}
		turns = append(turns, turn{user: user, blocks: blocks})
	}
	answer := func(id string) bool {
		for i, p := range pending {
			if p == id {
				pending = append(pending[:i], pending[i+1:]...)
				return true
			}
		}
		return false
	}
	// closeResults gives every call still without a result one, then the
	// text that follows the results.
	closeResults := func() {
		for _, id := range pending {
			add(true, antToolResult(id, antNotRun))
		}
		pending, ids = nil, nil
		add(true, trail...)
		trail = nil
	}
	for i, m := range msgs {
		switch m.Role {
		case "system":
			if leading {
				if s := flatText(m.Content); strings.TrimSpace(s) != "" {
					system = append(system, s)
				}
				continue
			}
			closeResults()
			add(true, antUserBlocks("[System] "+flatText(m.Content))...)
		case "assistant":
			leading = false
			closeResults()
			blocks, sent, byKyro := antAssistant(m, i, dropThinking, used)
			from = count // the previous request ended before this reply
			add(false, blocks...)
			pending, ids = sent, byKyro
		case "tool":
			leading = false
			id, ok := ids[m.ToolCallID]
			if m.ToolCallID == "" && len(pending) > 0 {
				id, ok = pending[0], true // a result without an id answers the calls in order
			}
			if !ok || !answer(id) {
				// A result no call in the last reply asked for goes in as
				// text, after the results.
				trail = append(trail, antUserBlocks("[result of "+m.Name+"]\n"+flatText(m.Content))...)
				continue
			}
			own, notes := antSplitNotes(m.Content)
			add(true, antToolResult(id, own))
			trail = append(trail, notes...)
		default:
			// The user's words and Kyro's notes after them are blocks of
			// their own.
			leading = false
			closeResults()
			own, notes := antSplitNotes(m.Content)
			add(true, antUserBlocks(own)...)
			add(true, notes...)
		}
	}
	add(true, trail...)
	if len(turns) > 0 && !turns[0].user {
		turns = append([]turn{{user: true, blocks: antUserBlocks("[Kyro] The conversation continues.")}}, turns...)
		if from >= 0 {
			from++
		}
	}
	if from >= 0 {
		var all []*anthropic.ContentBlockParamUnion
		for ti := range turns {
			for bi := range turns[ti].blocks {
				all = append(all, &turns[ti].blocks[bi])
			}
		}
		antLookback(all[from:])
	}
	out := make([]anthropic.MessageParam, 0, len(turns))
	for _, t := range turns {
		if t.user {
			out = append(out, anthropic.NewUserMessage(t.blocks...))
		} else {
			out = append(out, anthropic.NewAssistantMessage(t.blocks...))
		}
	}
	return system, out
}

// A cache breakpoint looks for an entry written before at most 20 positions
// back, a run of tool_use blocks counting as one position and a run of
// tool_result blocks as one. The top-level breakpoint sits on the last
// block, so it misses the previous request's entry, and writes the whole
// conversation again, when the last reply and what follows it add more than
// that: a reply whose calls each come after a thinking or a text block adds
// two positions a call. Such a reply gets breakpoints of its own, the first
// within antLookbackStep positions of where the previous request ended and
// each next one as far on, on blocks that can carry one.
const (
	antLookbackStep = 15
	// antLookbackMarks is how many it may get: of the four a request may
	// have, the system prompt's and the top-level one are taken.
	antLookbackMarks = 2
)

// antLookback places those breakpoints in blocks, the last reply and what
// follows it.
func antLookback(blocks []*anthropic.ContentBlockParamUnion) {
	type position struct {
		last *anthropic.ContentBlockParamUnion // a run's last block
		run  string                            // "tool_use" or "tool_result" for a run of them
	}
	var pos []position
	for _, b := range blocks {
		run := ""
		switch {
		case b.OfToolUse != nil:
			run = "tool_use"
		case b.OfToolResult != nil:
			run = "tool_result"
		}
		if n := len(pos); n > 0 && run != "" && pos[n-1].run == run {
			pos[n-1].last = b
			continue
		}
		pos = append(pos, position{last: b, run: run})
	}
	// Position i is pos[i-1]; the previous request's last block is 0. The
	// last position is left to the top-level breakpoint.
	base := 0
	for marks := 0; marks < antLookbackMarks && len(pos)-base > antLookbackStep; marks++ {
		at := 0
		for i := base + 1; i <= base+20 && i < len(pos); i++ {
			// The furthest block within the step that can carry one (never
			// thinking), else the nearest one still within reach.
			if pos[i-1].last.GetCacheControl() != nil && (at == 0 || i <= base+antLookbackStep) {
				at = i
			}
		}
		if at == 0 {
			return
		}
		*pos[at-1].last.GetCacheControl() = anthropic.NewCacheControlEphemeralParam()
		base = at
	}
}

// antSplitNotes parts a message's content from the notes Kyro added at its
// end: the content without them, and each note as a text block.
func antSplitNotes(content any) (own any, notes []anthropic.ContentBlockParamUnion) {
	switch c := content.(type) {
	case string:
		i := NoteStart(c)
		if i < 0 {
			return c, nil
		}
		return c[:i], antNoteBlocks(c[i:])
	case []Part:
		var keep []Part
		var rest strings.Builder
		for _, p := range c {
			if p.Type == "image_url" || rest.Len() == 0 && NoteStart(p.Text) < 0 {
				keep = append(keep, p)
				continue
			}
			if rest.Len() == 0 {
				i := NoteStart(p.Text)
				if strings.TrimSpace(p.Text[:i]) != "" {
					keep = append(keep, Part{Type: p.Type, Text: p.Text[:i]})
				}
				rest.WriteString(p.Text[i:])
				continue
			}
			rest.WriteString(p.Text)
		}
		return keep, antNoteBlocks(rest.String())
	}
	return content, nil
}

// antNoteBlocks is the notes at the end of a message (s starts with the
// first one), each one a text block.
func antNoteBlocks(s string) []anthropic.ContentBlockParamUnion {
	var out []anthropic.ContentBlockParamUnion
	for _, n := range strings.Split(s, "\n\n"+NoteOpen) {
		if n = strings.TrimSpace(n); n != "" {
			out = append(out, anthropic.NewTextBlock(NoteOpen+"\n"+n))
		}
	}
	return out
}

// antNotRun answers a call that has no result in the conversation.
const antNotRun = "Not run."

// antAssistant is one reply's blocks. With its signed reasoning, the blocks
// go in the order they came: the thinking as it was given, each text block
// as it was, and each call that Kyro kept. Only the reply's last text block,
// when no thinking follows it, goes back as Kyro kept it (a suggestion taken
// out of its end); a text block in front of a thinking block is never
// changed, nor given the text of the blocks after it. sent are the call ids
// as sent, in order; byKyro maps Kyro's ids to them.
func antAssistant(m Message, idx int, dropThinking bool, used map[string]bool) (blocks []anthropic.ContentBlockParamUnion, sent []string, byKyro map[string]string) {
	byKyro = map[string]string{}
	calls := map[string]ToolCall{}
	for n, tc := range m.ToolCalls {
		id := antToolID(tc.ID)
		if id == "" {
			id = fmt.Sprintf("call_%d_%d", idx, n)
		}
		if used[id] {
			id = fmt.Sprintf("%s_%d", id, idx) // ids must be unique in the conversation
		}
		used[id] = true
		byKyro[tc.ID] = id
		calls[tc.ID] = tc
	}
	done := map[string]bool{}
	call := func(tc ToolCall) {
		if done[tc.ID] {
			return
		}
		done[tc.ID] = true
		id := byKyro[tc.ID]
		blocks = append(blocks, anthropic.NewToolUseBlock(id, antInput(tc.Function.Arguments), tc.Function.Name))
		sent = append(sent, id)
	}
	text := flatText(m.Content)
	if !dropThinking && HasThinking(m.Blocks) {
		tail, hasText := -1, false // the last text block with no thinking after it
		for i, b := range m.Blocks {
			switch b.Type {
			case BlockText:
				if strings.TrimSpace(b.Text) != "" {
					tail, hasText = i, true
				}
			case BlockThinking, BlockRedacted:
				tail = -1
			}
		}
		rest := text
		for i, b := range m.Blocks {
			switch b.Type {
			case BlockThinking:
				blocks = append(blocks, anthropic.NewThinkingBlock(b.Signature, b.Text))
			case BlockRedacted:
				blocks = append(blocks, anthropic.NewRedactedThinkingBlock(b.Data))
			case BlockText:
				// Kyro's text is the blocks joined by blank lines and trimmed;
				// a block found there whole goes back exactly as it came.
				r := strings.TrimLeft(rest, " \t\r\n")
				bt := strings.TrimSpace(b.Text)
				switch {
				case bt == "":
				case strings.HasPrefix(r, bt):
					blocks = append(blocks, anthropic.NewTextBlock(b.Text))
					rest = r[len(bt):]
				case i == tail:
					if k := strings.TrimSpace(r); k != "" {
						blocks = append(blocks, anthropic.NewTextBlock(k)) // what Kyro kept of it
					}
					rest = ""
				default:
					// Any other block goes back as it came; Kyro's text is
					// followed on from where the two part.
					blocks = append(blocks, anthropic.NewTextBlock(b.Text))
					rest = r[antSame(r, bt):]
				}
			case BlockToolUse:
				if tc, ok := calls[b.ID]; ok {
					call(tc)
				}
			}
		}
		if !hasText && strings.TrimSpace(rest) != "" {
			blocks = append(blocks, anthropic.NewTextBlock(rest))
		}
	} else if strings.TrimSpace(text) != "" {
		blocks = append(blocks, anthropic.NewTextBlock(text))
	}
	for _, tc := range m.ToolCalls {
		call(tc)
	}
	return blocks, sent, byKyro
}

// antSame is how many bytes a and b start with alike, ending on a whole
// character.
func antSame(a, b string) int {
	n := 0
	for n < len(a) && n < len(b) && a[n] == b[n] {
		n++
	}
	for n > 0 && n < len(a) && !utf8.RuneStart(a[n]) {
		n--
	}
	return n
}

// antToolID is a call id as the Messages API takes it: letters, digits, _
// and - (other servers' ids may hold more).
func antToolID(id string) string {
	return strings.Map(func(r rune) rune {
		if r == '_' || r == '-' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '_'
	}, id)
}

// antInput is a call's arguments as a tool_use input: the JSON object as it
// came, or {} for arguments that are not one (a call cut short).
func antInput(args string) json.RawMessage {
	a := strings.TrimSpace(args)
	if a == "" || a[0] != '{' || !json.Valid([]byte(a)) {
		return json.RawMessage(`{}`)
	}
	return json.RawMessage(a)
}

// antToolResult is a tool's result for call id: its text and pictures.
func antToolResult(id string, content any) anthropic.ContentBlockParamUnion {
	var parts []anthropic.ToolResultBlockParamContentUnion
	for _, b := range antUserBlocks(content) {
		switch {
		case b.OfText != nil:
			parts = append(parts, anthropic.ToolResultBlockParamContentUnion{OfText: b.OfText})
		case b.OfImage != nil:
			parts = append(parts, anthropic.ToolResultBlockParamContentUnion{OfImage: b.OfImage})
		}
	}
	return anthropic.ContentBlockParamUnion{OfToolResult: &anthropic.ToolResultBlockParam{ToolUseID: id, Content: parts}}
}

// antUserBlocks is a message's content as blocks: its text (none when blank)
// and its pictures.
func antUserBlocks(content any) []anthropic.ContentBlockParamUnion {
	var out []anthropic.ContentBlockParamUnion
	text := func(s string) {
		if strings.TrimSpace(s) != "" {
			out = append(out, anthropic.NewTextBlock(s))
		}
	}
	switch c := content.(type) {
	case nil:
	case string:
		text(c)
	case []Part:
		for _, p := range c {
			switch {
			case p.Type == "image_url" && p.ImageURL != nil:
				out = append(out, antImage(p.ImageURL.URL))
			default:
				text(p.Text)
			}
		}
	default:
		text(flatText(c))
	}
	return out
}

// antImageTypes are the picture types the Messages API reads.
var antImageTypes = map[string]bool{"image/jpeg": true, "image/png": true, "image/gif": true, "image/webp": true}

// antImage is a picture block from a data: URL or an http(s) one.
func antImage(u string) anthropic.ContentBlockParamUnion {
	if rest, ok := strings.CutPrefix(u, "data:"); ok {
		meta, data, _ := strings.Cut(rest, ",")
		mt, b64 := strings.CutSuffix(meta, ";base64")
		mt = strings.ToLower(mt)
		if b64 && antImageTypes[mt] && data != "" {
			return anthropic.NewImageBlockBase64(mt, data)
		}
		return anthropic.NewTextBlock("[a picture Kyro could not send: " + strings.TrimSpace(mt) + " is not a type the model reads]")
	}
	return anthropic.NewImageBlock(anthropic.URLImageSourceParam{URL: u})
}

// flatText is a message's content as one text.
func flatText(content any) string {
	switch c := content.(type) {
	case nil:
		return ""
	case string:
		return c
	case []Part:
		var b strings.Builder
		for _, p := range c {
			if p.Type == "text" {
				b.WriteString(p.Text)
			}
		}
		return b.String()
	case []any:
		var b strings.Builder
		for _, x := range c {
			if m, ok := x.(map[string]any); ok {
				if t, ok := m["text"].(string); ok {
					b.WriteString(t)
				}
			}
		}
		return b.String()
	}
	return fmt.Sprint(content)
}

// antStream sends a request and streams the reply into onDelta, with Kyro's
// retry rules: a drop, an overloaded or briefly failing server and a rate
// limit are tried again (the server's retry-after honoured), the request sent
// again from the start since a reply cannot be picked up where it stopped.
func (c *Client) antStream(ctx context.Context, r Request, onDelta func(Delta)) (*Result, error) {
	info, known := c.antModel(ctx, r.Model)
	dropThinking := false
	params := antParams(r, info, known, dropThinking)
	waits := StreamRetryWaits
	retries := 0
	for try := 0; ; {
		st := &antReply{blocks: map[int64]*antBlock{}, start: time.Now()}
		res, err := c.antSend(ctx, params, st, onDelta, r.OnAlive)
		if err == nil {
			res.Retries = retries
			res.DroppedThinking = dropThinking
			return res, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !dropThinking && antThinkingRefused(err) {
			// The earlier replies' thinking is bound to the conversation
			// before it, which has changed since (a resumed session, a
			// reload that dropped tools): send it again without any of it.
			dropThinking = true
			params = antParams(r, info, known, true)
			continue
		}
		if try >= len(waits) || !Transient(err) || WaitsTooLong(err) {
			return nil, err
		}
		try++
		wait := RetryWait(err, try)
		mode := "resend"
		if st.shown {
			mode = "restart"
		}
		ri := Retry{Try: try, Of: len(waits), Wait: wait, Host: c.host(), Cause: Cause(err), Mode: mode}
		var ae *APIError
		if errors.As(err, &ae) {
			ri.Status = ae.Status
		}
		if r.OnRetry != nil {
			r.OnRetry(ri)
		}
		retries++
		paused := time.Now()
		select {
		case <-time.After(wait):
			r.paused(ri, paused)
		case <-ctx.Done():
			r.paused(ri, paused)
			return nil, ctx.Err()
		}
	}
}

// antThinkingRefused reports the server's refusal of a thinking block's
// signature: the conversation before the block changed, or the block did.
func antThinkingRefused(err error) bool {
	var ae *APIError
	if !errors.As(err, &ae) || ae.Status != http.StatusBadRequest {
		return false
	}
	msg := strings.ToLower(ae.Message())
	return strings.Contains(msg, "signature") && strings.Contains(msg, "thinking")
}

// antSend makes one try: it posts the request and reads the reply's events
// until message_stop.
func (c *Client) antSend(ctx context.Context, params anthropic.MessageNewParams, st *antReply, onDelta func(Delta), alive func(string)) (*Result, error) {
	rctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	idle := c.IdleTimeout
	if idle <= 0 {
		idle = DefaultIdle
	}
	w := &antWatch{idle: idle, cancel: cancel, alive: alive, st: st}
	defer w.stop()
	var header http.Header
	mw := func(req *http.Request, next option.MiddlewareNext) (*http.Response, error) {
		resp, err := next(req)
		if err != nil || resp == nil || resp.StatusCode/100 != 2 {
			return resp, err
		}
		header = resp.Header
		if alive != nil {
			alive("headers")
		}
		resp.Body = &antBody{ReadCloser: resp.Body, w: w}
		w.start()
		return resp, nil
	}
	stream := c.antMessageService().NewStreaming(rctx, params, option.WithMiddleware(mw))
	defer stream.Close()
	for !st.done && stream.Next() {
		st.apply(stream.Current(), onDelta)
	}
	if st.done {
		res := st.result()
		res.Week = WeekFromHeaders(header, time.Now())
		return res, nil
	}
	err := stream.Err()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var ie *IdleError
	if errors.As(context.Cause(rctx), &ie) {
		return nil, ie
	}
	if err != nil {
		var ae *anthropic.Error
		if errors.As(err, &ae) {
			return nil, c.antAPIError(ae)
		}
		if header == nil {
			return nil, c.antError(ctx, err)
		}
		return nil, &BrokenError{Err: err}
	}
	return nil, ErrStreamCut // the stream ended before message_stop
}

// antWatch is the idle watchdog of one try: the answer's body must keep
// sending something (Anthropic sends ping events while it thinks). Before the
// first byte the wait is longer, as for any server (FirstLineIdle).
type antWatch struct {
	mu     sync.Mutex
	timer  *time.Timer
	idle   time.Duration
	seen   bool
	cancel context.CancelCauseFunc
	alive  func(string)
	st     *antReply
	tail   []byte
}

func (w *antWatch) start() {
	first := max(w.idle, FirstLineIdle)
	w.mu.Lock()
	defer w.mu.Unlock()
	w.timer = time.AfterFunc(first, func() { w.cancel(&IdleError{After: first}) })
}

func (w *antWatch) stop() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.timer != nil {
		w.timer.Stop()
	}
}

// touch is told of every piece of the body that arrives.
func (w *antWatch) touch(p []byte) {
	w.mu.Lock()
	if w.timer != nil {
		if !w.seen {
			w.timer.Stop()
			idle := w.idle
			w.timer = time.AfterFunc(idle, func() { w.cancel(&IdleError{After: idle}) })
		} else {
			w.timer.Reset(w.idle)
		}
	}
	w.seen = true
	// A ping event may be split between two reads: the last bytes of the
	// one before are looked at with the start of this one.
	ping := bytes.Contains(p, pingMark)
	if !ping && len(w.tail) > 0 {
		j := append(append([]byte(nil), w.tail...), p[:min(len(p), len(pingMark))]...)
		ping = bytes.Contains(j, pingMark)
	}
	if len(p) >= len(pingMark) {
		w.tail = append(w.tail[:0], p[len(p)-len(pingMark):]...)
	} else {
		w.tail = append(w.tail, p...)
		if len(w.tail) > len(pingMark) {
			w.tail = append([]byte(nil), w.tail[len(w.tail)-len(pingMark):]...)
		}
	}
	w.mu.Unlock()
	if ping && w.alive != nil && !w.st.shown {
		w.alive("ping")
	}
}

var pingMark = []byte("event: ping")

// antBody tells the watchdog of what the answer's body sends.
type antBody struct {
	io.ReadCloser
	w *antWatch
}

func (b *antBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if n > 0 {
		b.w.touch(p[:n])
	}
	return n, err
}

// antReply is one reply as its events arrive.
type antReply struct {
	blocks             map[int64]*antBlock // by the event's index: deltas of parallel calls may interleave
	order              []int64
	content, reasoning strings.Builder
	start, first, last time.Time
	chunks             int
	shown, done        bool
	stop               anthropic.StopReason
	details            anthropic.RefusalStopDetails
	input, created     int64 // prompt tokens read afresh, and written to the cache
	cached, output     int64 // prompt tokens read from the cache; reply tokens
}

type antBlock struct {
	typ, text, sig, data string
	id, name             string
	input                strings.Builder
	gotInput             bool
	startInput           string // the input the block started with (a call with no arguments)
	begun                bool   // its first text was shown
}

// apply adds one event to the reply.
func (st *antReply) apply(ev anthropic.MessageStreamEventUnion, onDelta func(Delta)) {
	switch ev.Type {
	case "message_start":
		u := ev.Message.Usage
		st.input, st.created, st.cached, st.output = u.InputTokens, u.CacheCreationInputTokens, u.CacheReadInputTokens, u.OutputTokens
	case "content_block_start":
		cb := ev.ContentBlock
		b := &antBlock{typ: cb.Type, sig: cb.Signature, data: cb.Data, id: cb.ID, name: cb.Name}
		if _, seen := st.blocks[ev.Index]; !seen {
			st.order = append(st.order, ev.Index)
		}
		st.blocks[ev.Index] = b
		switch cb.Type {
		case "text":
			st.text(b, cb.Text, onDelta)
		case "thinking":
			st.thought(b, cb.Thinking, onDelta)
		case "tool_use":
			b.startInput = cb.JSON.Input.Raw()
			st.emit(Delta{ToolName: cb.Name}, onDelta)
		}
	case "content_block_delta":
		b := st.blocks[ev.Index]
		if b == nil {
			return
		}
		d := ev.Delta
		switch d.Type {
		case "text_delta":
			st.text(b, d.Text, onDelta)
		case "thinking_delta":
			st.thought(b, d.Thinking, onDelta)
		case "signature_delta":
			b.sig += d.Signature
		case "input_json_delta":
			b.input.WriteString(d.PartialJSON)
			b.gotInput = true
			if d.PartialJSON != "" {
				st.emit(Delta{Args: d.PartialJSON}, onDelta)
			}
		}
	case "message_delta":
		st.stop, st.details = ev.Delta.StopReason, ev.Delta.StopDetails
		// The counts here are totals for the whole reply: they replace, and
		// the ones left out keep what message_start said.
		u := ev.Usage
		st.output = u.OutputTokens
		if u.JSON.InputTokens.Valid() {
			st.input = u.InputTokens
		}
		if u.JSON.CacheCreationInputTokens.Valid() {
			st.created = u.CacheCreationInputTokens
		}
		if u.JSON.CacheReadInputTokens.Valid() {
			st.cached = u.CacheReadInputTokens
		}
	case "message_stop":
		st.done = true
	}
}

// text adds a piece of a text block; a new block is set apart from the
// text before it by a blank line on the screen.
func (st *antReply) text(b *antBlock, s string, onDelta func(Delta)) {
	if s == "" {
		return
	}
	b.text += s
	if !b.begun {
		b.begun = true
		if t := st.content.String(); t != "" && !strings.HasSuffix(t, "\n") {
			s = "\n\n" + s
		}
	}
	st.emit(Delta{Content: s}, onDelta)
}

// thought adds a piece of a thinking block, set apart like text.
func (st *antReply) thought(b *antBlock, s string, onDelta func(Delta)) {
	if s == "" {
		return
	}
	b.text += s
	if !b.begun {
		b.begun = true
		if t := st.reasoning.String(); t != "" && !strings.HasSuffix(t, "\n") {
			s = "\n\n" + s
		}
	}
	st.emit(Delta{Reasoning: s}, onDelta)
}

func (st *antReply) emit(d Delta, onDelta func(Delta)) {
	now := time.Now()
	if st.first.IsZero() {
		st.first = now
	}
	st.last = now
	st.chunks++
	st.content.WriteString(d.Content)
	st.reasoning.WriteString(d.Reasoning)
	if onDelta != nil {
		st.shown = true
		onDelta(d)
	}
}

// result turns the reply into a Result.
func (st *antReply) result() *Result {
	res := &Result{
		Content: st.content.String(), Reasoning: st.reasoning.String(), Chunks: st.chunks,
		// The prompt is all three counts; what the cache served is not read
		// afresh, what was written to it is.
		Usage: Usage{PromptTokens: int(st.input + st.created + st.cached), CompletionTokens: int(st.output), CachedTokens: int(st.cached)},
	}
	if !st.first.IsZero() {
		res.TTFT = st.first.Sub(st.start)
		res.GenTime = st.last.Sub(st.first)
	}
	order := append([]int64(nil), st.order...)
	sort.Slice(order, func(i, j int) bool { return order[i] < order[j] })
	var blocks []Block
	for n, i := range order {
		b := st.blocks[i]
		switch b.typ {
		case "thinking":
			blocks = append(blocks, Block{Type: BlockThinking, Text: b.text, Signature: b.sig})
		case "redacted_thinking":
			blocks = append(blocks, Block{Type: BlockRedacted, Data: b.data})
		case "text":
			blocks = append(blocks, Block{Type: BlockText, Text: b.text})
		case "tool_use":
			args := b.startInput
			if b.gotInput {
				args = b.input.String() // as it came, so a call cut short stays incomplete JSON
			}
			if strings.TrimSpace(args) == "" {
				args = "{}"
			}
			id := b.id
			if id == "" {
				id = fmt.Sprintf("call_anthropic_%d", n)
			}
			res.ToolCalls = append(res.ToolCalls, ToolCall{ID: id, Type: "function", Function: FuncCall{Name: b.name, Arguments: args}})
			blocks = append(blocks, Block{Type: BlockToolUse, ID: id})
		}
	}
	if HasThinking(blocks) {
		res.Blocks = blocks
	}
	switch st.stop {
	case anthropic.StopReasonToolUse:
		res.FinishReason = "tool_calls"
	case anthropic.StopReasonMaxTokens:
		res.FinishReason = "length"
	case anthropic.StopReasonModelContextWindowExceeded:
		// The conversation filled the context window, not the reply its own
		// cap: the conversation has to be made shorter, not the reply.
		res.FinishReason = "context"
	case anthropic.StopReasonPauseTurn:
		res.FinishReason = "pause_turn"
	case anthropic.StopReasonRefusal:
		// What was written before the refusal is not a reply, and its calls
		// may be cut short: none of it is kept.
		res.FinishReason = "refusal"
		res.Refusal = refusalLine(st.details)
		res.Content, res.ToolCalls, res.Blocks = "", nil, nil
	default:
		res.FinishReason = "stop"
	}
	return res
}

// refusalLine says in one line why the model declined.
func refusalLine(d anthropic.RefusalStopDetails) string {
	line := "The model declined to answer"
	if c := strings.TrimSpace(string(d.Category)); c != "" {
		line += " (" + strings.ReplaceAll(c, "_", " ") + ")"
	}
	if e := strings.Join(strings.Fields(d.Explanation), " "); e != "" {
		return line + ": " + e
	}
	return line + "."
}

// antTypeStatus is the status an error event in the middle of a stream
// stands for: the stream itself was answered with 200.
var antTypeStatus = map[string]int{
	"invalid_request_error": 400, "authentication_error": 401, "billing_error": 402, "permission_error": 403,
	"not_found_error": 404, "request_too_large": 413, "rate_limit_error": 429, "api_error": 500,
	"timeout_error": 504, "overloaded_error": 529,
}

// antError turns what the SDK returned into Kyro's errors: an answer with an
// error status into *APIError, a request that got no answer into *ConnError.
func (c *Client) antError(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var ae *anthropic.Error
	if errors.As(err, &ae) {
		return c.antAPIError(ae)
	}
	var ue *url.Error
	var ne net.Error
	if errors.As(err, &ue) || errors.As(err, &ne) {
		return &ConnError{URL: c.BaseURL, Err: err}
	}
	return err
}

// antAPIError is an Anthropic error as an *APIError: its status (an error
// event's from its type), its body and headers, whether a new try may work,
// and one plain line that says it.
func (c *Client) antAPIError(ae *anthropic.Error) *APIError {
	typ := string(ae.Type())
	status := ae.StatusCode
	if status/100 == 2 || status == 0 {
		status = antTypeStatus[typ]
		if status == 0 {
			status = http.StatusInternalServerError
		}
	}
	e := &APIError{Status: status, Body: ae.RawJSON(), Host: c.host()}
	if ae.Response != nil {
		e.Header = ae.Response.Header.Clone()
	}
	if e.Header == nil {
		e.Header = http.Header{}
	}
	if e.Body == "" && ae.Message != "" {
		b, _ := json.Marshal(map[string]any{"type": "error", "error": map[string]string{"type": typ, "message": ae.Message}})
		e.Body = string(b)
	}
	code := ae.ErrorCode()
	switch {
	case code == anthropic.ErrorCodeEnforcedSpendLimitReached:
		// A 429 of type rate_limit_error, but the organisation crossed the
		// monthly usage threshold of its API tier: no wait clears that, so
		// neither the call nor a goal tries it again.
		e.Final = true
	case typ == "overloaded_error", typ == "api_error", typ == "rate_limit_error", typ == "timeout_error":
		e.Retryable = true
	}
	if typ != "" || e.gatewayMeaning() == "" {
		e.Line = antLine(e, typ, code, ae.Message)
	}
	return e
}

// antLine is an Anthropic error in one plain line: what happened and what to
// do, never the raw body. code is the answer's error.details.error_code,
// which the SDK says to go by rather than the message.
func antLine(e *APIError, typ string, code anthropic.ErrorCode, msg string) string {
	msg = cutRunes(strings.Join(strings.Fields(msg), " "), 300)
	with := func(s string) string {
		if msg == "" {
			return s
		}
		return s + ": " + msg
	}
	head := fmt.Sprintf("HTTP %d: ", e.Status)
	// when says when to try again: the server's retry-after when it gave
	// one (a call ends at once on a long one, see WaitsTooLong), else soon.
	when := func(soon string) string {
		if at := e.RetryAfter(time.Now()); !at.IsZero() {
			return "try again in " + durationWords(time.Until(at).Round(time.Second))
		}
		return soon
	}
	switch {
	case code == anthropic.ErrorCodeEnforcedSpendLimitReached:
		return head + "the organisation has reached its monthly API usage limit for its tier; raise it under Limits in the Anthropic Console"
	case strings.Contains(strings.ToLower(msg), "credit balance"):
		return head + "the account's credit balance is too low; add credit under Plans & Billing in the Anthropic Console"
	case e.Status == 401 || typ == "authentication_error":
		return head + "the API key was refused; check it, or make a new one in the Anthropic Console"
	case e.Status == 402 || typ == "billing_error":
		return head + with("a billing problem on the account")
	case e.Status == 403 || typ == "permission_error":
		return head + with("this key is not allowed to do that")
	case e.Status == 404 && strings.HasPrefix(msg, "model:"):
		return head + "no such model, or this key cannot use it (" + msg + ")"
	case e.Status == 413:
		return head + with("the request is too large")
	case e.Status == 429:
		return head + "rate limit reached; " + when("try again shortly")
	case e.Status == 529 || typ == "overloaded_error":
		return head + "Anthropic is overloaded; " + when("try again shortly")
	case e.Status == 500 || typ == "api_error":
		return head + "Anthropic had an internal error; " + when("try again")
	case msg != "":
		return head + msg
	case typ != "":
		return head + strings.ReplaceAll(typ, "_", " ")
	}
	return head + http.StatusText(e.Status)
}
