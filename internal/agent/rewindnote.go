package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"
)

// A rewind can keep a short note of what was tried in the part it takes
// out of the conversation, so the model does not have to find it out
// again: the real cause of a bug, an approach that failed and why. The
// note is written by one call to the main model, as a compaction's summary
// is, and goes in after the cut as Kyro's own note.

// noteWords is the most words a note keeps: it is asked for in about 300,
// and a longer one is cut there.
const noteWords = 450

// RewindNote asks the model for a short note of what was tried from turn i
// on: what was tried, what was learned and what failed. It changes
// nothing; RewindWithNote puts the note in.
func (a *Agent) RewindNote(ctx context.Context, i int) (string, error) {
	a.mu.Lock()
	if i < 0 || i >= len(a.turns) {
		a.mu.Unlock()
		return "", errors.New("that message is no longer in this session")
	}
	t := a.turns[i]
	c := a.cfg.Main.Client
	a.mu.Unlock()
	switch {
	case c == nil:
		return "", ErrNoModel
	case !t.HasConversation():
		return "", errors.New("that part of the conversation has been summarised and cannot be cut back")
	case a.weekClosed():
		return "", errors.New(WeekLine(a.Week()))
	}
	// A call whose results are not all in yet is never sent.
	msgs := wholeExchanges(a.Messages())
	if t.Msg >= len(msgs) {
		return "", errors.New("nothing after that message to keep a note of")
	}
	res, err := a.summaryCall(ctx, msgs, msgs[t.Msg:], rewindNoteAsk(keptStart(msgs[t.Msg])), rewindNoteAsk(""), "rewind_note")
	if !a.inTurn.Load() {
		a.turnDone() // a one-off call: others need not wait out its lease
	}
	if err != nil {
		if ae := quotaError(err); ae != nil {
			a.refused(ae)
			return "", errors.New(WeekLine(a.Week()))
		}
		return "", err
	}
	a.noteWeek(res.Week)
	if res.LastTurn {
		defer a.lastTurn()
	}
	if res.FinishReason == "refusal" {
		return "", errors.New(refusalText(res))
	}
	_, note := takeNext(res.Content)
	note = strings.TrimSpace(note)
	if note == "" {
		return "", errors.New("the note came back empty")
	}
	return capWords(note, noteWords), nil
}

// RewindWithNote goes back to just before turn i as Rewind does with the
// conversation (and the files too, with files), and puts note in after the
// cut. An empty note rewinds as Rewind does.
func (a *Agent) RewindWithNote(i int, files bool, note string) (string, error) {
	note = strings.TrimSpace(note)
	msg, err := a.rewind(i, files, true, note)
	if err == nil && note != "" {
		msg = strings.TrimSuffix(msg, ".") + "; a note of what was tried is kept."
	}
	return msg, err
}

// rewindNoteAsk asks for the note on the part that starts with the user's
// message from (quoted), or on all of what came before when from is "",
// as the plain-text copy of that part is.
func rewindNoteAsk(from string) string {
	ask := "The user is going back to before their message " + from + ", so it and everything after it leave the conversation. Summarise that part"
	if from == "" {
		ask = "The user is going back to before the first of these messages, so they leave the conversation. Summarise them"
	}
	return ask + " as a short note for yourself, so nothing in it has to be found out again: what was tried, what was learned (causes found, facts checked, the files and commands that matter) and what failed and why. Use those three headings, at most 300 words in all, plain and specific. Do not call tools: reply with the note only."
}

// rewindNoteText is the note as it goes into the conversation.
func rewindNoteText(text string, files bool, note string) string {
	kept := "Files changed after it were kept as they are now; read files again before editing them."
	if files {
		kept = "The project files were put back as they were before it; read files again before editing them."
	}
	return fmt.Sprintf("[Kyro] The user went back to before their message %q: it and what followed are no longer in the conversation. %s Kyro kept this note of what was tried in that part, so it need not be found out again:\n\n%s", firstLine(text, 80), kept, note)
}

// capWords keeps the first n words of s, as written; what is cut is marked.
func capWords(s string, n int) string {
	words, in := 0, false
	for i, r := range s {
		sp := unicode.IsSpace(r)
		if !sp && !in {
			words++
			if words > n {
				return strings.TrimRightFunc(s[:i], unicode.IsSpace) + " […]"
			}
		}
		in = !sp
	}
	return s
}
