package agent

import "github.com/sirxsniper/kyro-harness/internal/tools"

// Memory in a conversation: what the user's message names that memory knows
// comes as a note on that message, a command that reaches a machine memory
// knows gets what it knows on its result, the machines a turn worked on are
// recorded at its end, and when the turn would end a reminder may ask the
// model to save what a later conversation will need. The system prompt never
// holds any of it (its # Memory part is fixed).
//
// The memory engine fills these in; until then memory adds nothing to a
// conversation.

// memState is what memory keeps for the conversation under way: what it has
// shown, the machines this turn reached, the reminders given. It has a lock
// of its own: memoryForget is called with a.mu held.
type memState struct{}

// memoryTurnNote is the note for the user's message of a new turn: what
// memory knows of what it names, and the first message's word when memory
// or automatic saving is off ("" for none).
func (a *Agent) memoryTurnNote(text string) string { return "" }

// memoryAfterTool looks at a finished tool call (a command that reached a
// machine, by its exit code in res.Exit) and returns a note for the end of
// its result ("" for none).
func (a *Agent) memoryAfterTool(name string, args map[string]any, res tools.Result) string {
	return ""
}

// memoryEndNote is a reminder for the model when the turn would end, once
// its proof is settled: save what a later conversation will need ("" for
// none; at most one step more a turn).
func (a *Agent) memoryEndNote() string { return "" }

// memoryTurnDone records what the turn did on the machines it reached.
func (a *Agent) memoryTurnDone() {}

// memoryForget forgets what memory showed the conversation, for a new one,
// one reopened or a compaction's summary. It is called with a.mu held.
func (a *Agent) memoryForget() {}
