package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
)

const (
	reserveTokens = 16384 // compact this many tokens before the window ends
	keepTokens    = 20000 // the latest turns kept word for word
)

func msgChars(m provider.Message) int {
	n := len(m.ReasoningContent)
	switch c := m.Content.(type) {
	case string:
		n += len(c)
	case []provider.Part:
		for _, p := range c {
			n += len(p.Text)
			if p.ImageURL != nil {
				n += 3000 // an image costs roughly this many characters' worth
			}
		}
	}
	for _, tc := range m.ToolCalls {
		n += len(tc.Function.Name) + len(tc.Function.Arguments)
	}
	return n
}

func estTokens(chars int) int { return chars * 10 / 35 } // about 3.5 characters per token

// tailTokens estimates new text with the ratio measured on the last call,
// which varies a lot (code, prose and numbers tokenise very differently).
// The caller holds a.mu.
func (a *Agent) tailTokens(chars int) int {
	if a.charsPer > 0 {
		return int(float64(chars) / a.charsPer)
	}
	return estTokens(chars)
}

// isOverflow tells a server's "prompt too long" refusal from other errors.
func isOverflow(err error) bool {
	if quotaError(err) != nil {
		return false // a weekly limit is not a prompt too long
	}
	s := strings.ToLower(err.Error())
	for _, k := range []string{"context length", "context_length", "maximum context", "context window", "too many tokens",
		"prompt is too long", "input is too long", "exceeds the context", "exceed_context", "n_ctx", "reduce the length", "too long for the context"} {
		if strings.Contains(s, k) {
			return true
		}
	}
	return false
}

// tooLarge tells a request refused for its size (HTTP 413, Anthropic's
// request_too_large, also when an error event names it: too long a history,
// too many or too large pictures) from other errors. Its fix is a smaller
// request, which a compaction makes; it says nothing about the context
// window.
func tooLarge(err error) bool {
	var ae *provider.APIError
	return errors.As(err, &ae) && ae.Status == http.StatusRequestEntityTooLarge
}

// statedLimit reads the real window from a refusal, when the server says it:
// "maximum context length is 9000 tokens", "available context size (16384
// tokens)", "n_ctx: 16384", "context length of 32768", "prompt is too long:
// 1000123 tokens > 1000000 maximum".
func statedLimit(err error) int {
	m := reStated.FindStringSubmatch(strings.ToLower(err.Error()))
	if m == nil {
		return 0
	}
	for _, g := range m[1:] {
		if n, e := strconv.Atoi(g); e == nil && n > 0 {
			return n
		}
	}
	return 0
}

var reStated = regexp.MustCompile(`(?:maximum context length is|context length of|context size \(|context window of|n_ctx[ :=]*|n_ctx_slot[ :=]*)\s*(\d{4,7})|tokens > (\d{4,8}) maximum`)

// learnWindow shrinks the window to a little under what the server holds:
// the limit it stated, else a size it refused.
func (a *Agent) learnWindow(refused, stated int) {
	n := refused * 85 / 100
	if stated > 0 {
		n = stated * 95 / 100
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if n > 4096 && (a.learned == 0 || n < a.learned) {
		a.learned = n
		a.lastStats.CtxMax = windowOf(a.reportedLocked(), a.limitLocked())
	}
}

// limitLocked is the tighter of the setting and what the server proved.
func (a *Agent) limitLocked() int {
	switch {
	case a.learned == 0:
		return a.cfg.ContextLimit
	case a.cfg.ContextLimit == 0 || a.learned < a.cfg.ContextLimit:
		return a.learned
	}
	return a.cfg.ContextLimit
}

// estimate is the expected prompt size of the next call.
func (a *Agent) estimate() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.lastPrompt > 0 {
		// last measured size plus whatever was added since then is unknown
		// precisely; the tail after the last assistant message is new.
		extra := 0
		for i := len(a.msgs) - 1; i >= 0 && a.msgs[i].Role != "assistant"; i-- {
			extra += msgChars(a.msgs[i])
		}
		return a.lastPrompt + a.tailTokens(extra)
	}
	total := len(a.cfg.System) + a.toolChars()
	for _, m := range a.msgs {
		total += msgChars(m)
	}
	return estTokens(total)
}

// window is the context Kyro works within: what the server reports (32k when
// it says nothing; a chat's own window when it says how many chats it runs),
// capped by the Context window setting.
func (a *Agent) window() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return windowOf(a.reportedLocked(), a.limitLocked())
}

// Window is the context window Kyro works within.
func (a *Agent) Window() int { return a.window() }

func windowOf(reported, limit int) int {
	w := reported
	if w <= 0 {
		w = 32768
	}
	if limit > 0 && limit < w {
		w = limit
	}
	return w
}

// compactAt is the context size at which Kyro compacts. On a model whose
// window comes from its card it is where the next request and the room
// kept for its reply would pass 90% of the window, or of the agent's share
// of the budget where the model's chats share a pool and that is smaller.
func (a *Agent) compactAt() int {
	w := a.window()
	if a.fromCard() {
		if s := a.poolShare(); s > 0 && s < w {
			w = s
		}
		return w*cardShare/10 - cardReplyRoom(w)
	}
	reserve := reserveTokens
	if w < 65536 {
		reserve = w / 4
	}
	return w - reserve - min(replyRoom, w/16)
}

// replyRoom is room kept in the window for the next reply when deciding to
// compact (not a cap: the reply may be as long as the server allows).
const replyRoom = 8192

// summaryRoom is room kept in the window for the summary a compaction asks
// for (asked to be brief, never capped).
const summaryRoom = 4096

func (a *Agent) maybeCompact(ctx context.Context) error {
	if a.weekClosed() {
		return nil // the summary would be refused too
	}
	// Nothing earlier in the conversation is ever rewritten to save room
	// (it would make the server read all of it again); long tool output is
	// cut when it arrives, and compaction does the rest.
	if a.estimate() < a.compactAt() && !a.poolCompactDue() {
		return nil
	}
	return a.CompactAuto(ctx)
}

// makeRoom compacts the conversation at once after a reply that filled the
// context window: the next request would not fit either.
func (a *Agent) makeRoom(ctx context.Context) {
	if err := a.CompactAuto(ctx); err != nil && ctx.Err() == nil {
		a.ui.Event(Event{Kind: EvNotice, Text: "Could not compact the context: " + err.Error(), Level: "warn", Sub: a.sub})
	}
}

// Compact summarises older turns and keeps the latest ones word for word,
// as /compact asks for it.
func (a *Agent) Compact(ctx context.Context, focus string) error {
	_, err := a.compact(ctx, focus, "manual")
	return err
}

// CompactResult is what a compaction asked for did: Nothing when the
// conversation is too short to compact (fewer than 4 messages), the
// context's estimated size Before and After, and Refused, the line that
// says why the server would not write a summary (the week's limit) when it
// refused.
type CompactResult struct {
	Nothing       bool
	Before, After int
	Refused       string
}

// CompactReport is Compact with what it did.
func (a *Agent) CompactReport(ctx context.Context, focus string) (CompactResult, error) {
	return a.compact(ctx, focus, "manual")
}

// CompactAuto is Compact when nobody asked for it: the window fills up, or
// Kyro sits idle.
func (a *Agent) CompactAuto(ctx context.Context) error {
	_, err := a.compact(ctx, "", "auto")
	return err
}

func (a *Agent) compact(ctx context.Context, focus, trigger string) (CompactResult, error) {
	if a.weekClosed() {
		line := "Not compacted: " + WeekLine(a.Week()) + "."
		a.ui.Event(Event{Kind: EvNotice, Text: line, Level: "limit"})
		return CompactResult{Refused: line}, nil
	}
	msgs := a.Messages()
	if len(msgs) < 4 {
		return CompactResult{Nothing: true}, nil
	}
	// Find the cut: keep about keepTokens at the end, starting at a user message
	// that is not a tool result, so tool calls stay paired with their results.
	w := a.window()
	keepMax := min(keepTokens, w/4)
	a.mu.Lock()
	cp := a.charsPer
	a.mu.Unlock()
	tok := func(chars int) int { // with the ratio measured on this conversation
		if cp > 0 {
			return int(float64(chars) / cp)
		}
		return estTokens(chars)
	}
	keep := 0
	cut := -1
	for i := len(msgs) - 1; i > 0; i-- {
		keep += tok(msgChars(msgs[i]))
		if keep > keepMax && msgs[i].Role == "user" {
			cut = i
			break
		}
	}
	// One long request (many steps on one task) has no later user message
	// to cut at, or only its own, which would keep the whole long turn and
	// free nothing: cut before one of its steps instead, so a tool call is
	// never parted from its result, and carry the request over word for word.
	if cut <= 0 || keep > 2*keepMax {
		k := 0
		for i := len(msgs) - 1; i > max(cut, 0); i-- {
			k += tok(msgChars(msgs[i]))
			if k > keepMax && msgs[i].Role == "assistant" {
				cut = i
				break
			}
		}
	}
	if cut <= 0 {
		for i := len(msgs) - 1; i > 0; i-- {
			if msgs[i].Role == "user" || msgs[i].Role == "assistant" {
				cut = i
				break
			}
		}
	}
	if cut <= 0 {
		return CompactResult{Nothing: true}, nil
	}
	if r := roundInFlight(msgs); r >= cut && provider.HasThinking(msgs[r].Blocks) {
		// The reply whose calls the next request answers would be kept
		// without its signed thinking, which is refused once the summary
		// replaces what came before it, and must not be left out while its
		// calls wait for their results. That round goes into the summary
		// as well: the next request is the summary alone.
		cut = len(msgs)
	}
	request := ""
	if cut == len(msgs) || msgs[cut].Role == "assistant" {
		request = a.requestBefore(msgs, cut)
	}
	old := msgs[:cut]
	phase := &Compaction{Phase: "start", Auto: trigger == "auto", Before: a.estimate()}
	a.ui.Event(Event{Kind: EvCompaction, Compaction: phase, Sub: a.sub})
	failed := func(err error) (CompactResult, error) {
		f := *phase
		f.Phase, f.Err = "failed", err.Error()
		if ctx.Err() != nil {
			f.Err = "stopped"
		}
		a.ui.Event(Event{Kind: EvCompaction, Compaction: &f, Sub: a.sub})
		return CompactResult{Before: phase.Before}, err
	}
	res, err := a.summarise(ctx, msgs, cut, a.preCompactFocus(ctx, focus, trigger))
	if !a.inTurn.Load() {
		a.turnDone() // asked between turns (when idle, /compact): others need not wait out its lease
	}
	if err != nil {
		if ae := quotaError(err); ae != nil {
			a.refused(ae)
			f := *phase
			f.Phase, f.Err = "failed", ae.Error()
			a.ui.Event(Event{Kind: EvCompaction, Compaction: &f, Sub: a.sub})
			return CompactResult{Before: phase.Before, Refused: ae.Error()}, nil
		}
		return failed(err)
	}
	a.noteWeek(res.Week)
	if res.LastTurn {
		// The summary was the week's last turn: use it, and say so.
		defer a.lastTurn()
	}
	if res.FinishReason == "refusal" {
		return failed(errors.New(refusalText(res)))
	}
	_, summary := takeNext(res.Content)
	summary = strings.TrimSpace(summary)
	if summary == "" {
		return failed(fmt.Errorf("the summary came back empty"))
	}
	before := a.estimate()
	head := summaryHead + summary
	if request != "" {
		head += requestHead + request
	}
	head += a.filesNow(old) + a.trackingNow()
	newMsgs := append([]provider.Message{{Role: "user", Content: head}}, msgs[cut:]...)
	// The kept replies' signed thinking was written with the whole history
	// before it, which the summary replaces: the server would refuse it.
	// It is left out, as the log records, so every later call sends the same.
	newMsgs = provider.DropThinking(newMsgs)
	a.mu.Lock()
	a.msgs = newMsgs
	shiftTurns(a.turns, cut)
	a.lastPrompt = 0
	// None of it was sent in this form: a note (today's date, told again
	// since the summary replaced the message that said it) goes on its last
	// message, not in a message of its own.
	a.sentLen = 0
	a.freshSystemLocked() // the server reads everything afresh anyway
	a.startAgainLocked("compact")
	a.nestedSeen = nil // a folder's instructions may be in the summarised part
	a.mu.Unlock()
	a.forgetSubagentsNote()
	if a.sub == "" { // a subagent's conversation is not the session's
		a.cfg.Log.Reset(newMsgs)
	}
	after := a.estimate()
	// The status bar shows what the server measured on the last call, which
	// was before the summary: show the new size until the next call measures it.
	a.mu.Lock()
	a.lastStats.CtxUsed = after
	a.mu.Unlock()
	if a.sub == "" {
		a.ui.Event(Event{Kind: EvStats, Stats: a.stats()})
	}
	what := "the earlier part of this task"
	switch n := countUser(old); {
	case n == 1:
		what = "1 earlier turn"
	case n > 1:
		what = fmt.Sprintf("%d earlier turns", n)
	}
	text := fmt.Sprintf("At %s of %s context: %s summarised into %s tokens; the last %s tokens kept word for word.",
		kTok(before), kTok(w), what, kTok(estTokens(len(summary))), kTok(max(after-estTokens(len(summary)), 0)))
	if cut == len(msgs) {
		text = fmt.Sprintf("At %s of %s context: %s summarised into %s tokens.", kTok(before), kTok(w), what, kTok(estTokens(len(summary))))
		if request != "" {
			text = strings.TrimSuffix(text, ".") + ", the request kept word for word."
		}
	}
	end := *phase
	end.Phase, end.Before, end.After = "end", before, after
	a.ui.Event(Event{Kind: EvCompaction, Compaction: &end, Sub: a.sub})
	a.ui.Event(Event{Kind: EvCompacted, Text: text, Output: summary, Summary: request})
	return CompactResult{Before: before, After: after}, nil
}

// roundInFlight is the index of the reply whose tool calls the next request
// answers: the last reply, when it called tools (-1 when there is none).
func roundInFlight(msgs []provider.Message) int {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "assistant" {
			if len(msgs[i].ToolCalls) > 0 {
				return i
			}
			return -1
		}
	}
	return -1
}

const (
	summaryHead = "[Summary of the earlier conversation]\n"
	requestHead = "\n\n[The request being worked on, word for word]\n"
)

// requestBefore is the request whose turn msgs[cut] is part of, as the
// model read it (Kyro's notes left out), for a cut inside that turn. It is
// the user's message the turn started with (a command's prompt such as
// "[/goal] …" included); when an earlier compaction already cut inside the
// same turn, it is the request that compaction carried over.
func (a *Agent) requestBefore(msgs []provider.Message, cut int) string {
	a.mu.Lock()
	turns := append([]Turn(nil), a.turns...)
	a.mu.Unlock()
	for i := len(turns) - 1; i >= 0; i-- {
		t := turns[i]
		if t.Msg >= cut || t.Msg >= len(msgs) {
			continue
		}
		if t.Msg >= 0 {
			return requestText(msgs[t.Msg])
		}
		break // summarised already: its request is in the summary, if anywhere
	}
	if s, ok := msgs[0].Content.(string); ok && strings.HasPrefix(s, summaryHead) {
		if _, req, found := strings.Cut(s, requestHead); found {
			// A note Kyro added to the summary since (today's date) is
			// not part of the request, which holds none of its own
			// (requestText).
			req = session.StripNotes(req)
			// Kyro's own blocks follow the request, in the reverse of this
			// order: each is cut from the end.
			for _, tail := range []string{"[The goal now]", "[The workflow now]", "[The task list now]", readHead, changedHead} {
				if i := strings.LastIndex(req, "\n\n"+tail+"\n"); i >= 0 {
					req = req[:i]
				}
			}
			return req
		}
	}
	if len(turns) > 0 {
		return ""
	}
	// No turns are kept (a subagent's conversation): its task is the last
	// message it was given before the cut.
	for i := cut - 1; i >= 0; i-- {
		if s, ok := session.TypedText(msgs[i].Content); ok && msgs[i].Role == "user" {
			return s
		}
	}
	return ""
}

// requestText is a user's message as the model read it, without the notes
// Kyro added at its end and without attachments in front of it.
func requestText(m provider.Message) string {
	if s, ok := session.TypedText(m.Content); ok {
		return s
	}
	return strings.TrimSpace(session.StripNotes(session.FlatText(m.Content)))
}

// minFitTokens is the least fitTokens keeps, whatever budget it is given.
const minFitTokens = 256

// fitTokens keeps the latest messages that fit in budget tokens; what is
// left out at the start is replaced by a note. A summary request must never
// be larger than the window it is meant to free.
func fitTokens(msgs []provider.Message, budget int) []provider.Message {
	budget = max(budget, minFitTokens)
	total := 0
	for _, m := range msgs {
		total += estTokens(msgChars(m))
	}
	if total <= budget || len(msgs) == 0 {
		return msgs
	}
	start := len(msgs)
	used := 0
	for start > 0 {
		n := estTokens(msgChars(msgs[start-1]))
		if used+n > budget {
			break
		}
		used += n
		start--
	}
	if start == len(msgs) { // even the last message is too long: keep its end
		last := msgs[len(msgs)-1]
		s := fmt.Sprint(last.Content)
		if keep := budget * 35 / 10; keep < len(s) {
			from := len(s) - keep
			for from < len(s) && !utf8.RuneStart(s[from]) {
				from++ // never start inside a character
			}
			last.Content = "[…]\n" + s[from:]
		}
		return []provider.Message{last}
	}
	out := append([]provider.Message{{Role: "user", Content: fmt.Sprintf("[%d earlier messages left out: the conversation was too long to summarise in one go]", start)}}, msgs[start:]...)
	if len(out) > 1 && out[1].Role == "user" { // keep roles alternating
		out[1].Content = fmt.Sprint(out[0].Content) + "\n\n" + fmt.Sprint(out[1].Content)
		out = out[1:]
	}
	return out
}

// flatten turns tool traffic into plain text so the summary call needs no tools.
func flatten(msgs []provider.Message) []provider.Message {
	var out []provider.Message
	for _, m := range msgs {
		switch m.Role {
		case "tool":
			s, _ := m.Content.(string)
			if len(s) > 2000 {
				s = s[:1400] + "\n[…]\n" + s[len(s)-400:]
			}
			out = append(out, provider.Message{Role: "user", Content: "[result of " + m.Name + "]\n" + s})
		case "assistant":
			var b strings.Builder
			if s, ok := m.Content.(string); ok {
				b.WriteString(s)
			}
			for _, tc := range m.ToolCalls {
				args := tc.Function.Arguments
				if len(args) > 600 {
					args = args[:600] + "…"
				}
				fmt.Fprintf(&b, "\n[called %s %s]", tc.Function.Name, args)
			}
			out = append(out, provider.Message{Role: "assistant", Content: b.String()})
		default:
			if parts, ok := m.Content.([]provider.Part); ok {
				var b strings.Builder
				for _, p := range parts {
					if p.Type == "text" {
						b.WriteString(p.Text + "\n")
					} else {
						b.WriteString("[image]\n")
					}
				}
				out = append(out, provider.Message{Role: m.Role, Content: b.String()})
				continue
			}
			out = append(out, provider.Message{Role: m.Role, Content: m.Content})
		}
	}
	// merge consecutive same-role messages; some templates require alternation
	var merged []provider.Message
	for _, m := range out {
		if n := len(merged); n > 0 && merged[n-1].Role == m.Role {
			merged[n-1].Content = fmt.Sprint(merged[n-1].Content) + "\n\n" + fmt.Sprint(m.Content)
			continue
		}
		merged = append(merged, m)
	}
	return merged
}

func countUser(msgs []provider.Message) int {
	n := 0
	for _, m := range msgs {
		if m.Role == "user" {
			if _, ok := session.TypedText(m.Content); ok {
				n++
			}
		}
	}
	return n
}

func kTok(n int) string {
	switch {
	case n >= 1000000:
		return fmt.Sprintf("%.1fM", float64(n)/1000000)
	case n >= 1000:
		return fmt.Sprintf("%.1fk", float64(n)/1000)
	}
	return fmt.Sprint(n)
}

// ContextReport breaks down what fills the context.
type ContextReport struct {
	Window, Used, CompactAt                         int
	System, Summary, Conversation, ToolOutput, Free int
	CachePct                                        int
	Largest                                         []string
	// Items are the largest tool outputs and messages typed, the largest
	// first (at most 3), for a window that names them its own way.
	Items []ContextItem
}

// ContextItem is one of the largest things in the context: a tool's output
// (Tool, with its call as the screen sums it up) or a message the user
// typed (User: its place among them, 1 for the first).
type ContextItem struct {
	Tool, Summary string
	User          int
	Tokens        int
}

// Context reports what fills the context window.
func (a *Agent) Context() ContextReport {
	msgs := a.Messages()
	r := ContextReport{Window: a.window(), CompactAt: a.compactAt()}
	r.System = estTokens(len(a.cfg.System) + a.toolChars())
	type item struct {
		name string
		n    int
	}
	var items []item
	var shown []ContextItem
	calls := map[string]provider.FuncCall{}
	typed := 0
	for _, m := range msgs {
		n := estTokens(msgChars(m))
		for _, tc := range m.ToolCalls {
			calls[tc.ID] = tc.Function
		}
		switch {
		case m.Role == "tool":
			r.ToolOutput += n
			items = append(items, item{m.Name + " output", n})
			it := ContextItem{Tool: m.Name, Tokens: n}
			if c, ok := calls[m.ToolCallID]; ok {
				var args map[string]any
				if json.Unmarshal([]byte(c.Arguments), &args) == nil {
					it.Summary = SummariseIn(a.cfg.Root, m.Name, args)
				}
			}
			shown = append(shown, it)
		case m.Role == "user":
			if s, ok := m.Content.(string); ok && strings.HasPrefix(s, "[Summary of the earlier conversation]") {
				r.Summary += n
				continue
			}
			r.Conversation += n
			if _, ok := session.TypedText(m.Content); ok {
				typed++
				shown = append(shown, ContextItem{User: typed, Tokens: n})
			}
		default:
			r.Conversation += n
		}
	}
	r.Used = r.System + r.Summary + r.Conversation + r.ToolOutput
	st := a.stats()
	if st.CtxUsed > 0 {
		// The rows are estimates; the server measured the total. Scale the
		// rows so they add up to it.
		if est := r.Used; est > 0 {
			scale := func(n int) int { return n * st.CtxUsed / est }
			r.System, r.Summary, r.ToolOutput = scale(r.System), scale(r.Summary), scale(r.ToolOutput)
			r.Conversation = st.CtxUsed - r.System - r.Summary - r.ToolOutput
			for i := range items {
				items[i].n = scale(items[i].n)
			}
			for i := range shown {
				shown[i].Tokens = scale(shown[i].Tokens)
			}
		}
		r.Used = st.CtxUsed
		r.CachePct = st.CachePct
	}
	r.Free = max(r.Window-r.Used, 0)
	for i := 0; i < len(items); i++ {
		for j := i + 1; j < len(items); j++ {
			if items[j].n > items[i].n {
				items[i], items[j] = items[j], items[i]
			}
		}
	}
	for i := 0; i < len(items) && i < 3; i++ {
		r.Largest = append(r.Largest, fmt.Sprintf("%s · %s", items[i].name, kTok(items[i].n)))
	}
	slices.SortStableFunc(shown, func(x, y ContextItem) int { return y.Tokens - x.Tokens })
	r.Items = shown[:min(len(shown), 3)]
	return r
}

// trackingNow is the task list or workflow as it is now, for the summary:
// the calls that set them up may be among the turns summarised away.
func (a *Agent) trackingNow() string {
	todos, wf := a.state.Snapshot()
	if a.sub != "" { // a subagent's own list, never the main agent's
		todos = nil
		if a.todos != nil {
			todos, _ = a.todos.Snapshot()
		}
	}
	var b strings.Builder
	if len(todos) > 0 {
		b.WriteString("\n\n[The task list now]")
		for _, t := range todos {
			mark := map[string]string{"completed": "[x]", "in_progress": "[~]"}[t.Status]
			if mark == "" {
				mark = "[ ]"
			}
			b.WriteString("\n" + mark + " " + t.Content)
		}
	}
	if wf != nil && wf.Phase != "done" {
		fmt.Fprintf(&b, "\n\n[The workflow now]\nGoal: %s\nPhase: %s", wf.Goal, wf.Phase)
	}
	b.WriteString(a.goalNow())
	return b.String()
}

// IdleCompactWorth reports whether a quiet conversation is worth compacting:
// it fills at least pct percent of the window and holds clearly more than
// the part compaction keeps word for word.
func (a *Agent) IdleCompactWorth(pct int) bool {
	w := a.window()
	if w <= 0 || len(a.Messages()) < 4 || a.weekClosed() {
		return false
	}
	est := a.estimate()
	keep := min(keepTokens, w/4)
	return est*100 >= w*pct && est > keep+keep/2
}

// summaryAsk asks for a summary of the conversation before the part kept
// word for word, which starts with kept.
func summaryAsk(focus, kept string) string {
	ask := "Summarise the conversation so far so you can continue the work without it"
	if kept != "" {
		ask += ", up to where the part kept word for word begins (it starts with: " + kept + ")"
	}
	ask += ". Use these headings: Goal; What the user asked for and how they want it; Done; In progress (the exact current step); Blocked or open; Decisions and why; Files read; Files changed (paths, and what changed); Commands and checks that work, with their results; Next steps. Be specific and brief. Do not call tools: reply with the summary only."
	if focus != "" {
		ask += " Keep in full: " + focus
	}
	return ask
}

// keptStart quotes the start of the first message kept word for word.
func keptStart(m provider.Message) string {
	t := ""
	if s, ok := session.TypedText(m.Content); ok {
		t = s
	} else if s, ok := m.Content.(string); ok {
		t = s
	}
	t = strings.Join(strings.Fields(t), " ")
	if t == "" && len(m.ToolCalls) > 0 {
		return "your call to " + m.ToolCalls[0].Function.Name
	}
	if r := []rune(t); len(r) > 100 {
		t = string(r[:100]) + "…"
	}
	if t == "" {
		return ""
	}
	return "\"" + t + "\""
}

// summarise asks the model for a summary of msgs[:cut], as summaryCall
// does.
func (a *Agent) summarise(ctx context.Context, msgs []provider.Message, cut int, focus string) (*provider.Result, error) {
	kept := ""
	if cut < len(msgs) {
		kept = keptStart(msgs[cut])
	}
	return a.summaryCall(ctx, msgs, msgs[:cut], summaryAsk(focus, kept), summaryAsk(focus, ""), "compact")
}

// summaryCall asks the model for a summary of part, a stretch of msgs. It
// sends the conversation exactly as it was last sent, with ask after it:
// the server has all of it cached and reads only the ask, where a
// rewritten copy would make it read the whole conversation again. Only
// when that does not fit, or the model calls a tool instead, is part sent
// as plain text, with flatAsk after it. what names the call in the log.
func (a *Agent) summaryCall(ctx context.Context, msgs, part []provider.Message, ask, flatAsk, what string) (*provider.Result, error) {
	w := a.window()
	a.mu.Lock()
	m, system := a.cfg.Main, a.cfg.System
	a.mu.Unlock()
	// The reasoning level is part of what the server caches: the summary
	// asked at the conversation's own level is read from the cache. The
	// plain-text fallback asks at the same level, with room for its
	// thinking, as it becomes the only record of the older work.
	same := effortFor(a.Effort())
	prog := a.compactProgress(a.estimate())
	if a.estimate()+estTokens(len(ask))+min(summaryRoom, w/8)+512 <= w {
		req := provider.Request{
			Model:     m.Info.ID,
			Messages:  append(append([]provider.Message{{Role: "system", Content: system}}, shownTo(m.Info, msgs)...), provider.Message{Role: "user", Content: ask}),
			Tools:     a.toolDefs(),
			MaxTokens: a.replyCap(a.estimate() + estTokens(len(ask))),
			Effort:    same,
			Toggles:   a.toggles(m),
			Session:   a.affinity(), // the conversation, read from its cache
			Conv:      a.convID(), ConvLabel: a.convLabel(), Priority: a.priority(),
		}
		a.watchWaits(&req)
		res, err := m.Client.Stream(ctx, req, prog)
		a.logUsage(what, req.Effort, res)
		switch {
		case err == nil && res.FinishReason == "refusal":
			// The model declined: the same conversation as plain text, read
			// in full without the cache, would be declined again.
			return res, nil
		case err == nil && len(res.ToolCalls) == 0 && strings.TrimSpace(res.Content) != "":
			return res, nil
		case err != nil && (ctx.Err() != nil || quotaError(err) != nil):
			return nil, err
		}
		a.cfg.Log.Event(what+"_fallback", map[string]any{"error": fmt.Sprint(err)})
	}
	// Room for the summary itself. A small window or a long system prompt
	// leaves little or none: the conversation still gets a part of it.
	room := summaryRoom
	// Thinking comes before the summary: at the session's level, or with
	// none sent, at the model's own default where its row says it thinks.
	if !thinkingOff(same, m.Info) && (same != "" || provider.ReasoningBack(m.Info)) {
		room += min(reserveTokens, w/8)
	}
	budget := max(w-room-estTokens(len(system))-1024, w/8)
	a.mu.Lock()
	if a.charsPer > 0 { // fitTokens counts 3.5 characters a token; this text may differ
		budget = int(float64(budget) * a.charsPer / 3.5)
	}
	a.mu.Unlock()
	flat := fitTokens(flatten(part), budget)
	flatChars := len(system) + len(flatAsk)
	for _, fm := range flat {
		flatChars += msgChars(fm)
	}
	req := provider.Request{
		Model:     m.Info.ID,
		Messages:  append(append([]provider.Message{{Role: "system", Content: system}}, flat...), provider.Message{Role: "user", Content: flatAsk}),
		MaxTokens: a.replyCap(estTokens(flatChars)),
		Effort:    same,
		Toggles:   a.toggles(m),
		Session:   a.affinity(), // the conversation starts again from its summary
		Conv:      a.convID(), ConvLabel: a.convLabel(), Priority: a.priority(),
	}
	a.watchWaits(&req)
	res, err := m.Client.Stream(ctx, req, a.compactProgress(estTokens(len(system))+budget))
	a.logUsage(what, req.Effort, res)
	return res, err
}

// compactProgress tells the screen how far the summary of a conversation
// of tokens has come, as it streams; it returns what follows the stream.
// A subagent's compaction is its own: the screen is not told.
func (a *Agent) compactProgress(tokens int) func(provider.Delta) {
	if a.sub != "" {
		return func(provider.Delta) {}
	}
	p := CompactProgress{Phase: "reading", Tokens: tokens, Expected: min(max(tokens/12, 600), 3000)}
	send := func() {
		c := p
		a.ui.Event(Event{Kind: EvCompactProgress, Compact: &c})
	}
	send()
	var thought, wrote int // characters
	last := time.Now()
	return func(d provider.Delta) {
		thought += len(d.Reasoning)
		wrote += len(d.Content)
		phase := "thinking"
		if wrote > 0 {
			phase = "writing"
		}
		p.Written, p.Summary = estTokens(thought+wrote), estTokens(wrote)
		if phase != p.Phase || time.Since(last) >= 100*time.Millisecond {
			p.Phase, last = phase, time.Now()
			send()
		}
	}
}
