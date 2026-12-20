package agent

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// The system prompt is the start of every request: changing it makes the
// server read the whole conversation again. So a change mid-conversation
// (a memory edited in /memory, /reload, a new day) reaches the model as a
// note at the end, and the new prompt takes over at the next compaction or
// new conversation, which start afresh anyway.

const dateLayout = "Monday 2 January 2006"

var reDate = regexp.MustCompile(`date [A-Z][a-z]+day \d{1,2} [A-Z][a-z]+ \d{4}`)

// section is one "# Heading" part of a system prompt; the part before the
// first heading has none.
type section struct{ head, text string }

func sections(s string) []section {
	var out []section
	cur := section{}
	var b strings.Builder
	flush := func() {
		cur.text = strings.TrimRight(b.String(), "\n")
		if cur.head != "" || strings.TrimSpace(cur.text) != "" {
			out = append(out, cur)
		}
		b.Reset()
	}
	for _, line := range strings.SplitAfter(s, "\n") {
		if strings.HasPrefix(line, "# ") {
			flush()
			cur = section{head: strings.TrimSpace(line)}
		}
		b.WriteString(line)
	}
	flush()
	return out
}

// systemChanges says how next differs from cur, section by section, for a
// note to the model; "" when nothing it follows changed (a new date alone
// is said apart).
func systemChanges(cur, next string) string {
	norm := func(s string) string { return reDate.ReplaceAllString(s, "date") }
	old := map[string]string{}
	for _, s := range sections(cur) {
		old[s.head] = norm(s.text)
	}
	var changed []string
	seen := map[string]bool{}
	for _, s := range sections(next) {
		seen[s.head] = true
		if o, ok := old[s.head]; ok && o == norm(s.text) {
			continue
		}
		changed = append(changed, s.text)
	}
	var gone []string
	for _, s := range sections(cur) {
		if !seen[s.head] && s.head != "" {
			gone = append(gone, strings.TrimPrefix(s.head, "# "))
		}
	}
	if len(changed) == 0 && len(gone) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("[Kyro] Your instructions changed during this conversation. Each part below replaces the part with the same heading in your system prompt; follow it from now on.")
	for _, c := range changed {
		b.WriteString("\n\n" + c)
	}
	if len(gone) > 0 {
		b.WriteString("\n\nThese parts no longer apply: " + strings.Join(gone, "; ") + ".")
	}
	return b.String()
}

// setSystem takes a new system prompt. Before the conversation starts it
// simply replaces the old one; after, the model is told what changed at its
// next step and the prompt itself is kept until the next fresh start.
// Call with a.mu held.
func (a *Agent) setSystemLocked(next string) {
	if len(a.msgs) == 0 {
		a.cfg.System, a.pendingSys, a.sysSeen, a.sysNote = next, "", "", ""
		return
	}
	seen := a.sysSeen
	if seen == "" {
		seen = a.cfg.System
	}
	a.pendingSys = next
	a.sysNote = systemChanges(seen, next)
}

// takeSystemNote is what the model has not been told yet: changes to its
// instructions, and a new date when the day changed since it was told one.
func (a *Agent) takeSystemNote() string {
	helpers := a.subagentsNote() // before a.mu: it reads the model and its server's plan
	a.mu.Lock()
	defer a.mu.Unlock()
	note := a.sysNote
	if a.pendingSys != "" {
		a.sysSeen = a.pendingSys
	}
	a.sysNote = ""
	today := time.Now().Format(dateLayout)
	if a.sysDate == "" {
		a.sysDate = today
	} else if today != a.sysDate {
		a.sysDate = today
		if note != "" {
			note += "\n\n"
		}
		note += "[Kyro] Today's date is now " + today + "."
	}
	if t := a.toolsNoteLocked(); t != "" {
		if note != "" {
			note += "\n\n"
		}
		note += t
	}
	if helpers != "" {
		if note != "" {
			note += "\n\n"
		}
		note += helpers
	}
	return note
}

// subagentsNote tells the model when the Kyro console allows no subagent
// (a model that runs one chat, or a member's account), at the
// conversation's first turn or when the figure falls to 0, and when it
// rises from 0 again: the agent tool refuses a helper meanwhile, so the
// model does the work itself. The system prompt and the tool list stay as
// they were, so the server's cache of them holds.
func (a *Agent) subagentsNote() string {
	if a.sub != "" {
		return ""
	}
	n, why, ok := a.SubagentsFixed()
	if !ok {
		n = a.HelpersAtOnce()
	}
	a.helperMu.Lock()
	defer a.helperMu.Unlock()
	switch {
	case ok && n == 0 && a.helpersTold != 1:
		a.helpersTold = 1
		return "[Kyro] No subagents in this conversation: " + why + ". Do the work yourself, keeping the steps with todo_write; the agent tool cannot start one."
	case n > 0 && a.helpersTold == 1:
		a.helpersTold = 2
		if ok {
			return fmt.Sprintf("[Kyro] Subagents can start again: up to %d at once (%s).", n, why)
		}
		return fmt.Sprintf("[Kyro] Subagents can start again: up to %d at once.", n)
	case n > 0:
		a.helpersTold = 2
	}
	return ""
}

// forgetSubagentsNote has the next turn tell the model of the subagents
// again (subagentsNote), as at a conversation's first: what it was told
// went with the conversation (a new one, one reopened, a compaction's
// summary).
func (a *Agent) forgetSubagentsNote() {
	a.helperMu.Lock()
	a.helpersTold = 0
	a.helperMu.Unlock()
}

// freshSystem lets the newest system prompt take over: the conversation is
// starting again (a compaction or a new conversation), so nothing cached is
// lost. Call with a.mu held.
func (a *Agent) freshSystemLocked() {
	if a.pendingSys != "" {
		a.cfg.System = a.pendingSys
	}
	today := time.Now().Format(dateLayout)
	// The prompt may have been written on an earlier day: it starts again
	// with today's date (the Environment line's, the first), which is what
	// the model is taken to know.
	if loc := reDate.FindStringIndex(a.cfg.System); loc != nil {
		a.cfg.System = a.cfg.System[:loc[0]] + "date " + today + a.cfg.System[loc[1]:]
	}
	a.pendingSys, a.sysSeen, a.sysNote = "", "", ""
	a.sysDate = today
	a.sysKept = false
	a.unfixToolsLocked() // the tools as they are now join the fresh start
}

// keepSystemLocked has a resumed conversation go on under sent, the system
// prompt it was last sent with (from the session log), instead of today's:
// the server signed its reasoning behind sent, and refuses it behind any
// other. Today's prompt waits for the next fresh start, and what differs is
// told as a note at the next step, the date as well when the day changed.
// Call with a.mu held, after freshSystemLocked.
func (a *Agent) keepSystemLocked(sent string) {
	next := a.cfg.System
	a.cfg.System, a.sysLogged, a.sysKept = sent, sent, true
	a.pendingSys, a.sysSeen, a.sysNote = "", "", ""
	a.sysDate = strings.TrimPrefix(reDate.FindString(sent), "date ")
	if next != sent {
		a.setSystemLocked(next)
	}
}

// signedIn reports whether a conversation holds reasoning a server signed.
func signedIn(msgs []provider.Message) bool {
	for _, m := range msgs {
		if provider.HasThinking(m.Blocks) {
			return true
		}
	}
	return false
}

// systemNow is the system prompt a fresh conversation would start with.
func (a *Agent) systemNowLocked() string {
	if a.pendingSys != "" {
		return a.pendingSys
	}
	return a.cfg.System
}
