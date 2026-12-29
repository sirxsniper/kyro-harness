package agent

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// The system prompt is the start of every request: changing it makes the
// server read the whole conversation again. So a change mid-conversation
// (/reload, a skill turned off, an instruction file edited) reaches the
// model as a note at the end, and the new prompt takes over at the next
// compaction or new conversation, which start afresh anyway. The date and
// memory are never in it: the date is a note on a conversation's first
// message, so a new day starts with the same prompt.

const dateLayout = "Monday 2 January 2006"

var reDate = regexp.MustCompile(`date [A-Z][a-z]+day \d{1,2} [A-Z][a-z]+ \d{4}`)

// reEnvDate is the date in the Environment line of a prompt an older Kyro
// wrote (", date Monday 2 November 2026,").
var reEnvDate = regexp.MustCompile(`, date [A-Z][a-z]+day \d{1,2} [A-Z][a-z]+ \d{4},`)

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

// clock is the time now: the agent's own clock where a test sets one
// (a.now), else the system's.
func (a *Agent) clock() time.Time {
	if a.now != nil {
		return a.now()
	}
	return time.Now()
}

// skillsHead is the heading of the system prompt's list of skills, and
// endHead the heading of the part of Kyro's own text it follows.
const (
	skillsHead = "# Skills"
	endHead    = "# The end of your turn"
)

// skillsAt is the index in secs of the system prompt's list of skills (-1:
// none). An instruction file (KYRO.md, ~/.kyro/KYRO.md) may have a
// # Skills heading of its own, before Kyro's own text ends: the list is
// the # Skills part right after # The end of your turn, or, in a prompt
// without that part, the last # Skills part.
func skillsAt(secs []section) int {
	at, end := -1, false
	for i, s := range secs {
		switch {
		case s.head == endHead:
			end = true
			if i+1 < len(secs) && secs[i+1].head == skillsHead {
				return i + 1
			}
		case s.head == skillsHead && !end:
			at = i
		}
	}
	if end {
		return -1
	}
	return at
}

// keyed are a system prompt's parts, each keyed by its heading and how many
// parts before it have the same one (an instruction file may repeat a
// heading of Kyro's own), the list of skills by a key of its own; and that
// list's index (-1: none).
func keyed(s string) ([]section, []string, int) {
	secs := sections(s)
	at := skillsAt(secs)
	keys := make([]string, len(secs))
	n := map[string]int{}
	for i, sc := range secs {
		if i == at {
			keys[i] = "\x00skills"
			continue
		}
		n[sc.head]++
		keys[i] = fmt.Sprintf("%s\x00%d", sc.head, n[sc.head])
	}
	return secs, keys, at
}

// systemChanges says how next differs from cur, section by section, for a
// note to the model; "" when nothing it follows changed (a new date alone
// is said apart).
func systemChanges(cur, next string) string { return systemChangesWith(cur, next, nil) }

// systemChangesWith is systemChanges where known holds every skill's name
// (in lower case) there was before the change, so a skill that appears in
// the list is said to be new or turned on (nil: turned on). The list of
// skills is not repeated: a short note names what changed in it.
func systemChangesWith(cur, next string, known map[string]bool) string {
	norm := func(s string) string { return reDate.ReplaceAllString(s, "date") }
	curSecs, curKeys, curAt := keyed(cur)
	old := map[string]string{}
	oldSkills := ""
	for i, s := range curSecs {
		old[curKeys[i]] = norm(s.text)
		if i == curAt {
			oldSkills = s.text
		}
	}
	var changed []string
	skills := ""
	seen := map[string]bool{}
	nextSecs, nextKeys, nextAt := keyed(next)
	for i, s := range nextSecs {
		seen[nextKeys[i]] = true
		if o, ok := old[nextKeys[i]]; ok && o == norm(s.text) {
			continue
		}
		if i == nextAt {
			skills = skillsChanged(oldSkills, s.text, known)
			continue
		}
		changed = append(changed, s.text)
	}
	var gone []string
	goneSaid := map[string]bool{}
	for i, s := range curSecs {
		if !seen[curKeys[i]] && s.head != "" {
			if i == curAt {
				skills = skillsChanged(s.text, "", known)
				continue
			}
			if h := strings.TrimPrefix(s.head, "# "); !goneSaid[h] {
				goneSaid[h] = true
				gone = append(gone, h)
			}
		}
	}
	var b strings.Builder
	if len(changed) > 0 || len(gone) > 0 {
		b.WriteString("[Kyro] Your instructions changed during this conversation. Each part below replaces the part with the same heading in your system prompt; follow it from now on.")
		for _, c := range changed {
			b.WriteString("\n\n" + c)
		}
		if len(gone) > 0 {
			b.WriteString("\n\nThese parts no longer apply: " + strings.Join(gone, "; ") + ".")
		}
	}
	if skills != "" {
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(skills)
	}
	return b.String()
}

// skillsChanged is the note for a change of the list of skills: which are
// on now, off now, new, and whose description changed, each sorted by name;
// "" when no skill came, went or changed.
func skillsChanged(oldBlock, newBlock string, known map[string]bool) string {
	was, wasDesc := skillLines(oldBlock)
	now, nowDesc := skillLines(newBlock)
	var on, off, added, desc []string
	for name := range now {
		switch {
		case !was[name] && known != nil && !known[strings.ToLower(name)]:
			added = append(added, name)
		case !was[name]:
			on = append(on, name)
		case wasDesc[name] != "" && nowDesc[name] != "" && wasDesc[name] != nowDesc[name]:
			desc = append(desc, name)
		}
	}
	for name := range was {
		if !now[name] {
			off = append(off, name)
		}
	}
	var parts []string
	for _, p := range []struct {
		say   string
		names []string
	}{{"now on", on}, {"now off", off}, {"new", added}, {"described anew", desc}} {
		if len(p.names) > 0 {
			sort.Strings(p.names)
			parts = append(parts, p.say+": "+strings.Join(p.names, ", "))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	note := "[Kyro] Skills changed: " + strings.Join(parts, "; ") + "."
	switch {
	case len(off) == 0:
		note += " They are in your list from the next conversation; load any by name now."
	case len(on)+len(added)+len(desc) == 0:
		// Off only: they are not to be loaded, now or later.
		note += " Do not load them: they leave your list from the next conversation."
	default:
		note += " Those now on, new or described anew are in your list from the next conversation; load any by name now. Those now off leave it: do not load them."
	}
	return note
}

// skillLines are the skills a # Skills block lists, and the description of
// each listed with one.
func skillLines(block string) (map[string]bool, map[string]string) {
	names, descs := map[string]bool{}, map[string]string{}
	for _, l := range strings.Split(block, "\n") {
		switch {
		case strings.HasPrefix(l, "- Also (load by name): "):
			for _, n := range strings.Split(strings.TrimPrefix(l, "- Also (load by name): "), ", ") {
				if n = strings.TrimSpace(n); n != "" {
					names[n] = true
				}
			}
		case strings.HasPrefix(l, "- and ") && strings.HasSuffix(l, "(ask the skill tool for any name)"):
		case strings.HasPrefix(l, "- "):
			n, d, _ := strings.Cut(strings.TrimPrefix(l, "- "), ": ")
			if n = strings.TrimSpace(n); n != "" && !strings.ContainsAny(n, " \t") {
				names[n], descs[n] = true, d
			}
		}
	}
	return names, descs
}

// setSystem takes a new system prompt. Before the conversation starts it
// simply replaces the old one; after, the model is told what changed at its
// next step and the prompt itself is kept until the next fresh start.
// Call with a.mu held.
func (a *Agent) setSystemLocked(next string) {
	known := a.skillsKnown
	a.skillsKnown = a.skillNames()
	if len(a.msgs) == 0 {
		a.cfg.System, a.pendingSys, a.sysSeen, a.sysNote = next, "", "", ""
		return
	}
	seen := a.sysSeen
	if seen == "" {
		seen = a.cfg.System
	}
	a.pendingSys = next
	a.sysNote = systemChangesWith(seen, next, known)
}

// skillNames are the names of every skill there is now, the ones turned off
// included, in lower case (nil where there are no extensions).
func (a *Agent) skillNames() map[string]bool {
	if a.cfg.Ext == nil || a.cfg.Ext.Skills == nil {
		return nil
	}
	out := map[string]bool{}
	for _, sk := range a.cfg.Ext.Skills.List() {
		out[strings.ToLower(sk.Name)] = true
	}
	return out
}

// takeSystemNote is what the model has not been told yet: changes to its
// instructions, today's date at the first step of a conversation (the system
// prompt holds none, so it starts the same every day), and the new date
// when the day changed since.
func (a *Agent) takeSystemNote() string {
	helpers := a.subagentsNote() // before a.mu: it reads the model and its server's plan
	a.mu.Lock()
	defer a.mu.Unlock()
	note := a.sysNote
	if a.pendingSys != "" {
		a.sysSeen = a.pendingSys
	}
	a.sysNote = ""
	today := a.clock().Format(dateLayout)
	if a.sysDate == "" {
		a.sysDate = today
		if note != "" {
			note += "\n\n"
		}
		note += "[Kyro] Today is " + today + "."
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
	// A prompt an older Kyro wrote said the date in its Environment line: it
	// starts again without it, as today's prompts are.
	a.cfg.System = reEnvDate.ReplaceAllString(a.cfg.System, ",")
	a.pendingSys, a.sysSeen, a.sysNote = "", "", ""
	// The prompt holds no date: the conversation that starts again is told
	// today's at its next step. A new one never was; a compaction's summary
	// takes the place of the first message, which said it; a reopened
	// conversation's is told it again unless its kept prompt says it
	// (keepSystemLocked, after this).
	a.sysDate = ""
	a.sysKept = false
	// What memory told the conversation left is told again when it comes up.
	a.memoryForget()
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
