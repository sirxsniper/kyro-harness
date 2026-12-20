package agent

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// A reply the server ended at its output limit (finish_reason "length") may
// stop in the middle of a tool call. Such a call is never run and never goes
// back into the conversation as it was: its arguments are cut off. The calls
// before it are whole and run as usual.

// cutCalls takes the calls cut off out of a reply that ended at the output
// limit and names them: calls whose arguments are not whole JSON, every call
// of the reply when all is set (a Kyro console, whose engine may close a cut
// call's JSON so that it looks whole), and, from a server that writes calls
// as text (textCalls), a call written as text that never reached its closing
// tag. A server whose calls are always native (Anthropic) or a Kyro console
// has its words kept as they are, a tag in them included.
func cutCalls(res *provider.Result, textCalls, all bool) []string {
	var cut []string
	kept := make([]provider.ToolCall, 0, len(res.ToolCalls))
	for _, tc := range res.ToolCalls {
		if !all && json.Valid([]byte(tc.Function.Arguments)) {
			kept = append(kept, tc)
		} else {
			cut = append(cut, tc.Function.Name)
		}
	}
	res.ToolCalls = kept
	if !textCalls {
		return cut
	}
	if i := openTextCall(res.Content); i >= 0 {
		name := "a tool"
		if m := reTextCallName.FindStringSubmatch(res.Content[i:]); m != nil {
			name = m[1]
		}
		res.Content = strings.TrimSpace(res.Content[:i])
		cut = append(cut, name)
	}
	return cut
}

var reTextCallName = regexp.MustCompile(`<function=([^>\s]+)`)

// openTextCall is where a call written as text starts that was never read as
// one (whole calls are taken out of the text already), or -1.
func openTextCall(s string) int {
	at := -1
	for _, t := range callTags {
		if i := strings.Index(s, t); i >= 0 && (at < 0 || i < at) {
			at = i
		}
	}
	return at
}

// cutNote tells the model what happened to a reply cut off at the output
// limit; cutNotice tells the user.
func cutNote(cut []string) string {
	if len(cut) == 0 {
		return "[Kyro] Your reply reached the output limit and was cut off here. Carry on from where it stopped; do not repeat what you already wrote."
	}
	if len(cut) > 1 {
		return "[Kyro] Your reply reached the output limit and was cut off with calls in it (" + strings.Join(cut, ", ") +
			"). None of them was run, and none is in the conversation. Make them again in smaller pieces: a long file in parts (write_file for the first part, then edit to add the rest)."
	}
	return "[Kyro] Your reply reached the output limit and was cut off in the middle of a " + cut[0] +
		" call. That call was not run and is not in the conversation. Make it again in smaller pieces: a long file in parts (write_file for the first part, then edit to add the rest)."
}

func cutNotice(cut []string) string {
	if len(cut) == 0 {
		return "The reply reached the server's output limit and was cut off; Kyro asked the model to carry on."
	}
	if len(cut) > 1 {
		return "The reply reached the server's output limit with calls in it (" + strings.Join(cut, ", ") + "); none of them was run. Kyro asked for them again in smaller pieces."
	}
	return "The reply reached the server's output limit in the middle of a " + cut[0] + " call; that call was not run. Kyro asked for it again in smaller pieces."
}

// A reply the server ended because the conversation filled the context
// window (finish_reason "context") is cut off the same way, but it is not
// the reply that was too long: the conversation is compacted at once and the
// model goes on, with no word of an output limit or of smaller pieces.

// fullNote tells the model what happened to a reply cut off as the context
// window filled; fullNotice tells the user.
func fullNote(cut []string) string {
	if len(cut) == 0 {
		return "[Kyro] The conversation filled the context window while you were writing, so your reply was cut off here. Carry on from where it stopped; do not repeat what you already wrote."
	}
	return "[Kyro] The conversation filled the context window in the middle of your " + strings.Join(cut, ", ") +
		" call, so that call was not run and is not in the conversation. Make it again."
}

func fullNotice(cut []string) string {
	if len(cut) == 0 {
		return "The context window was full, so the reply was cut off; Kyro compacts the conversation and asks the model to carry on."
	}
	return "The context window was full in the middle of a " + strings.Join(cut, ", ") + " call; that call was not run. Kyro compacts the conversation and asks for it again."
}

// cutsStopped is the notice of a turn stopped after three replies in a row
// were cut off.
const cutsStopped = "Three replies in a row were cut off (the output limit, calls that did not finish, or the same text repeated); stopped here. Say \"continue\" to go on."

// On a Kyro console a reply's calls run only when it finished on them
// (finish_reason "tool_calls"). Each call of a reply that ended otherwise
// is answered with unfinishedResult, and the model is told unfinishedNote
// after the last.
const (
	unfinishedResult = "Not run: the reply ended before this call finished."
	unfinishedNote   = "[Kyro] Your reply ended before its tool calls finished, so none of them was run. Send them again."
)

// textCallNote asks the model, once a turn, for a call it wrote as text in
// its reply or its thinking on a Kyro console, where such a call is never
// run.
const textCallNote = "[Kyro] Your reply ended in a tool call written as text. Kyro never runs a call written in the reply or the thinking: send it again as a tool call."

// textCallCutNote is textCallNote for a reply cut off at the output limit.
const textCallCutNote = "[Kyro] Your reply reached the output limit and was cut off in a tool call written as text. Kyro never runs a call written in the reply or the thinking: make it again as a tool call, in smaller pieces: a long file in parts (write_file for the first part, then edit to add the rest)."
