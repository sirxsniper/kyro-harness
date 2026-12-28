package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/review"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Turn is one message the user sent.
type Turn struct {
	Text string    // as typed
	When time.Time // when it was sent
	Snap string    // snapshot of the files taken just before it ("" = none)
	Msg  int       // index of its message in the conversation; -1 once summarised

	undone bool // its files were put back with /undo
}

// HasFiles reports whether the files from before this turn can be restored.
func (t Turn) HasFiles() bool { return t.Snap != "" }

// HasConversation reports whether the conversation can be cut back to it.
func (t Turn) HasConversation() bool { return t.Msg >= 0 }

// addTurn adds the user's message and remembers where it is.
func (a *Agent) addTurn(m provider.Message, t Turn) {
	if t.When.IsZero() {
		t.When = time.Now()
	}
	a.mu.Lock()
	t.Msg = len(a.msgs)
	a.msgs = append(a.msgs, m)
	a.turns = append(a.turns, t)
	a.mu.Unlock()
	a.cfg.Log.Message(m)
}

// Turns lists the user's messages in this session, oldest first.
func (a *Agent) Turns() []Turn {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]Turn(nil), a.turns...)
}

// turnsFrom finds the user's own messages in a loaded conversation.
func turnsFrom(msgs []provider.Message) []Turn {
	var out []Turn
	for i, m := range msgs {
		if m.Role != "user" {
			continue
		}
		if s, ok := session.TypedText(m.Content); ok {
			out = append(out, Turn{Text: s, Msg: i})
		}
	}
	return out
}

// shiftTurns moves the turns' message indexes after compaction kept
// msgs[cut:] behind one summary message.
func shiftTurns(turns []Turn, cut int) {
	for i := range turns {
		if turns[i].Msg >= cut {
			turns[i].Msg += 1 - cut
		} else {
			turns[i].Msg = -1
		}
	}
}

// Rewind goes back to just before turn i: files puts the project's files
// back as they were then, conversation cuts the conversation there.
func (a *Agent) Rewind(i int, files, conversation bool) (string, error) {
	return a.rewind(i, files, conversation, "")
}

// rewind is Rewind; a note (with the conversation cut) goes in after the
// cut as Kyro's own note of what was tried in the part taken out.
func (a *Agent) rewind(i int, files, conversation bool, note string) (string, error) {
	if !files && !conversation {
		return "", errors.New("nothing chosen to rewind")
	}
	a.mu.Lock()
	if i < 0 || i >= len(a.turns) {
		a.mu.Unlock()
		return "", errors.New("that message is no longer in this session")
	}
	t := a.turns[i]
	a.mu.Unlock()
	if files {
		switch {
		case a.cfg.Snap == nil || !a.cfg.Snap.Available():
			return "", errors.New("snapshots are off here, so files cannot be restored")
		case !t.HasFiles():
			return "", errors.New("no snapshot of the files was taken before that message")
		}
	}
	if conversation && !t.HasConversation() {
		return "", errors.New("that part of the conversation has been summarised and cannot be cut back")
	}
	counts := ""
	if files {
		restored, removed, err := a.cfg.Snap.Restore(t.Snap)
		if err != nil {
			return "", err
		}
		counts = fmt.Sprintf("%s restored, %s removed", plural(restored, "file"), plural(removed, "new file"))
		a.noteFiles(review.Event{Op: review.Rewind, Snap: t.Snap, Cut: conversation})
	}
	if conversation {
		a.mu.Lock()
		a.msgs = cutAt(a.msgs, t.Msg)
		a.turns = a.turns[:i]
		a.redo = nil       // the undos it could take back were of turns now gone
		a.nestedSeen = nil // folder instructions given in the cut part are given again
		a.lastPrompt = 0
		a.lastStats.CtxUsed = 0
		msgs := append([]provider.Message(nil), a.msgs...)
		a.mu.Unlock()
		a.cfg.Log.Reset(msgs)
	}
	a.cfg.Log.Event("rewind", map[string]any{"turn": i, "files": files, "conversation": conversation, "note": note != ""})
	switch {
	case conversation && note != "":
		a.add(provider.Message{Role: "user", Content: rewindNoteText(t.Text, files, note)})
	case files && !conversation:
		a.add(provider.Message{Role: "user", Content: fmt.Sprintf("[Kyro] The user put the project files back as they were before their message %q. Changes made to files after it are gone; read files again before editing them.", firstLine(t.Text, 80))})
	case conversation && !files:
		a.add(provider.Message{Role: "user", Content: "[Kyro] The user went back to this point of the conversation. Files changed after it were kept as they are now; read files again before editing them."})
	}
	switch {
	case files && conversation:
		return "Files and conversation are back to before that message (" + counts + ").", nil
	case files:
		return "Files are back to before that message (" + counts + "); the conversation is kept.", nil
	}
	return "The conversation is back to before that message; the files are kept as they are.", nil
}

// refusedLeftOut is the result a call keeps when the request that carried
// its result was declined.
const refusedLeftOut = "[Kyro] Result left out: the server declined the request that carried it, so it is not sent again."

// leaveOutRefused takes what the server just declined (finish reason
// "refusal") out of the conversation, so that no later request sends it
// again: a declined request is not retried as it was, and the conversation
// goes on without the part that led to it, or with that part rephrased. At
// the turn's first request that part is the user's message with the notes
// it carried: it is taken out of the conversation and the turns as /rewind
// does, and taken says so. Later in the turn it is what came after the last
// reply: each call keeps a result that says it was left out (a call needs
// one), and the rest (pictures, notes, words the user wrote meanwhile)
// goes. Only what the server never accepted changes, so the signed
// reasoning before it stays valid, and the session log records the
// conversation as it is now, for kyro -c. line tells the user.
func (a *Agent) leaveOutRefused() (line string, taken bool) {
	a.mu.Lock()
	if n := len(a.turns); n > 0 {
		if t := a.turns[n-1]; t.Msg >= 0 && t.Msg < len(a.msgs) {
			taken = true
			for _, m := range a.msgs[t.Msg+1:] {
				if m.Role == "assistant" {
					taken = false // the turn has had a reply: a later request was declined
					break
				}
			}
		}
	}
	changed := false
	if taken {
		a.msgs = cutAt(a.msgs, a.turns[len(a.turns)-1].Msg)
		a.turns = a.turns[:len(a.turns)-1]
		changed = true
	} else if last := lastAssistant(a.msgs); last >= 0 && last < len(a.msgs)-1 {
		kept := append([]provider.Message(nil), a.msgs[:last+1]...)
		for _, m := range a.msgs[last+1:] {
			if m.Role == "tool" {
				kept = append(kept, provider.Message{Role: "tool", ToolCallID: m.ToolCallID, Name: m.Name, Content: refusedLeftOut})
			}
		}
		a.msgs = kept
		changed = true
	}
	if a.sentLen > len(a.msgs) {
		a.sentLen = len(a.msgs)
	}
	msgs := append([]provider.Message(nil), a.msgs...)
	a.mu.Unlock()
	if changed {
		a.cfg.Log.Reset(msgs)
		a.cfg.Log.Event("refused_left_out", map[string]any{"message": taken})
	}
	switch {
	case taken:
		return "Your message was taken out of the conversation, so it is not sent again; rephrase it to try again.", true
	case changed:
		return "The results of the step that was declined were left out of the conversation, so they are not sent again (its calls did run); rephrase what you asked, or use /rewind to go back to before it.", false
	}
	return "Rephrase what you asked, or use /rewind to go back to before it; if it is declined again, /new starts afresh.", false
}

// lastAssistant is the index of the last assistant message (-1 for none).
func lastAssistant(msgs []provider.Message) int {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role == "assistant" {
			return i
		}
	}
	return -1
}

// cutAt keeps the messages before index i.
func cutAt(msgs []provider.Message, i int) []provider.Message {
	if i < 0 {
		return msgs
	}
	if i > len(msgs) {
		i = len(msgs)
	}
	return msgs[:i]
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// AddNote adds a note from the user to the conversation; the model sees it
// with the next message.
func (a *Agent) AddNote(text string) {
	a.add(provider.Message{Role: "user", Content: text})
}

// Shell runs a command the user typed (with !) in the project, without the
// model and without asking for permission.
func (a *Agent) Shell(ctx context.Context, command string) tools.Result {
	env := *a.env
	env.Tree = nil    // what the user changes does not make Kyro's own work unverified
	env.Sandbox = nil // the user's own command, not the model's
	res := tools.RunShell{}.Run(ctx, &env, map[string]any{"command": command})
	a.cfg.Log.Event("user_shell", map[string]any{"command": command, "error": res.IsError})
	return res
}

// maxNoteOutput is how much of a user's command output goes to the model.
const maxNoteOutput = 8000

// ShellNote is the note that tells the model about a command the user ran.
func ShellNote(command string, res tools.Result, stopped bool) string {
	out, _ := tools.Cap(ShellOutput(res.Content), maxNoteOutput)
	note := "[The user ran: " + command + "]\n" + strings.TrimSpace(out)
	if stopped {
		note += "\n(stopped by the user before it finished)"
	}
	return note
}

// ShellOutput is a command's output without the advice meant for the model.
func ShellOutput(content string) string {
	var keep []string
	for _, l := range strings.Split(strings.TrimRight(content, "\n"), "\n") {
		switch {
		case strings.HasPrefix(l, "The command failed."),
			strings.HasPrefix(l, "The command was stopped because"):
			continue
		case strings.HasPrefix(l, "The command timed out after"):
			l, _, _ = strings.Cut(l, ". ")
			l = "(" + strings.TrimSuffix(strings.TrimPrefix(l, "The command "), ".") + ")"
		}
		keep = append(keep, l)
	}
	return strings.Join(keep, "\n")
}

// ForkPoint is the conversation before turn i (i == len(turns): all of
// it), with its turns, for a new session to go on from.
func (a *Agent) ForkPoint(i int) ([]provider.Message, []Turn, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if i < 0 || i > len(a.turns) {
		return nil, nil, errors.New("that message is no longer in this session")
	}
	if i == len(a.turns) {
		return append([]provider.Message(nil), a.msgs...), append([]Turn(nil), a.turns...), nil
	}
	t := a.turns[i]
	if !t.HasConversation() {
		return nil, nil, errors.New("that part of the conversation has been summarised and cannot be forked from")
	}
	return cutAt(append([]provider.Message(nil), a.msgs...), t.Msg), append([]Turn(nil), a.turns[:i]...), nil
}

// Fork goes on from msgs and turns in the session log already set: a new
// conversation, the old one kept in its own file. Agents of the old
// conversation stop, as with /new; the files stay as they are.
//
// Forked messages that hold signed reasoning go on under the system prompt
// they were sent with, recorded in the new log: the server refuses that
// reasoning behind any other. As for a resumed session, what changed since
// (a new day, memory, instructions) is told as a note, and the newer prompt
// takes over at the next compaction or new conversation.
func (a *Agent) Fork(msgs []provider.Message, turns []Turn) []tools.BackgroundItem {
	a.mu.Lock()
	sent, kept := a.cfg.System, a.mcpKept // what the conversation so far was sent with
	a.mu.Unlock()
	stopped := a.Reset() // the redo list and folder instructions given go with it
	a.mu.Lock()
	a.msgs = msgs
	a.turns = turns
	keep := a.sub == "" && sent != "" && signedIn(msgs)
	if keep {
		a.keepSystemLocked(sent)
		a.mcpKept = kept
	}
	a.mu.Unlock()
	a.cfg.Log.Reset(msgs)
	// The kept calls' marks, from the log the conversation left, and the
	// count of those that ran unasked.
	CopyCallMarks(a.cfg.Log, a.leftLog, msgs)
	a.leftLog = ""
	a.countUnasked()
	if keep {
		// The tool list stays as it is: it is recorded with the prompt.
		a.cfg.Log.System(sent)
		a.logMCPTools(a.toolDefs())
	}
	a.cfg.Log.Event("fork", map[string]any{"messages": len(msgs)})
	return stopped
}

// NameSession gives this session a name, shown in /resume.
func (a *Agent) NameSession(name string) {
	a.cfg.Log.Event("name", map[string]any{"name": name})
}

// CallMark is what the session log kept of a call's danger flags and
// whether it ran unasked in Bypass (see finishTool).
type CallMark struct {
	Flags   []string `json:"flags"`
	Unasked bool     `json:"unasked"`
}

// CallMarks are the marks of this session's calls that had any, by the
// call's id: a reopened session draws its calls with the same chips. Only
// the conversation's own calls count: a helper's calls are not in it, and
// may share an id with one that is. An id the log holds for more than one
// call of the conversation gets no marks, since which call had them is
// not known.
func (a *Agent) CallMarks() map[string]CallMark {
	path := a.LogPath()
	if path == "" {
		return nil
	}
	out := map[string]CallMark{}
	calls := map[string]int{}
	for _, c := range loggedCalls(path) {
		calls[c.ID]++
		if len(c.Flags) > 0 || c.Unasked {
			out[c.ID] = c.CallMark
		}
	}
	for id, n := range calls {
		if n > 1 {
			delete(out, id)
		}
	}
	return out
}

// loggedCall is what a session log kept of one of the conversation's own
// calls: its id and marks.
type loggedCall struct {
	ID   string `json:"id"`
	Tool string `json:"tool"`
	CallMark
}

// loggedCalls are the conversation's own calls the session log at path
// kept, in order: a helper's calls (marked "sub") are not in it.
func loggedCalls(path string) []loggedCall {
	var out []loggedCall
	for _, e := range session.Events(path, "tool") {
		var d struct {
			loggedCall
			Sub string `json:"sub"`
		}
		if json.Unmarshal(e.Data, &d) == nil && d.ID != "" && d.Sub == "" {
			out = append(out, d.loggedCall)
		}
	}
	return out
}

// CopyCallMarks writes into l what the session log at from kept of the
// calls msgs hold, their ids and marks, before that log is left: a session
// that goes on from those messages in a log of its own (a fork, a copy)
// then reopens with the same chips. Every event of such an id is copied,
// so an id the old log held for more than one call stays without marks.
// So are the files those calls made (session.CopyMedia).
func CopyCallMarks(l *session.Log, from string, msgs []provider.Message) {
	if l == nil || from == "" || from == l.Path {
		return
	}
	kept := map[string]bool{}
	for _, m := range msgs {
		for _, tc := range m.ToolCalls {
			if tc.ID != "" {
				kept[tc.ID] = true
			}
		}
	}
	session.CopyMedia(l, from, kept) // what the kept calls made (Kyro Cloud's pictures and songs), so its history shows them
	for _, c := range loggedCalls(from) {
		if !kept[c.ID] {
			continue
		}
		ev := map[string]any{"tool": c.Tool, "id": c.ID}
		if len(c.Flags) > 0 {
			ev["flags"] = c.Flags
		}
		if c.Unasked {
			ev["unasked"] = true
		}
		l.Event("tool", ev)
	}
}

// LogPath is this session's file ("" when it is not saved).
func (a *Agent) LogPath() string {
	if a.cfg.Log == nil {
		return ""
	}
	return a.cfg.Log.Path
}
