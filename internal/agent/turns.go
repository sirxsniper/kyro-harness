package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/provider"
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
	a.cfg.Log.Event("rewind", map[string]any{"turn": i, "files": files, "conversation": conversation})
	switch {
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
	env.Tree = nil // what the user changes does not make Kyro's own work unverified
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
func (a *Agent) Fork(msgs []provider.Message, turns []Turn) []tools.BackgroundItem {
	stopped := a.Reset() // the redo list and folder instructions given go with it
	a.mu.Lock()
	a.msgs = msgs
	a.turns = turns
	a.mu.Unlock()
	a.cfg.Log.Reset(msgs)
	a.cfg.Log.Event("fork", map[string]any{"messages": len(msgs)})
	return stopped
}

// NameSession gives this session a name, shown in /resume.
func (a *Agent) NameSession(name string) {
	a.cfg.Log.Event("name", map[string]any{"name": name})
}

// LogPath is this session's file ("" when it is not saved).
func (a *Agent) LogPath() string {
	if a.cfg.Log == nil {
		return ""
	}
	return a.cfg.Log.Path
}
