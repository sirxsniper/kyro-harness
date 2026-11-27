package tools

import "strings"

// AgentLabel names an agent on the screen: its role and what it does.
// title is the model's short name for the task and phase the workflow step
// it starts in ("" for none). With neither, the label is the task's first
// line that says what to do: not the "You are ..." line, and not a lead-in
// that ends with a colon.
func AgentLabel(role, task, title, phase string) string {
	if t := strings.Join(strings.Fields(title), " "); t != "" {
		return role + " · " + t
	}
	if phase != "" {
		return role + " · " + phaseTitle(phase) + " step"
	}
	for _, line := range strings.Split(task, "\n") {
		line = plainLine(line)
		if line == "" || strings.HasPrefix(line, "You are") || strings.HasSuffix(line, ":") {
			continue
		}
		return role + " · " + cutWords(line, 60)
	}
	return role
}

// plainLine is a line of a task without its Markdown marks: a heading's #,
// stars, backticks and a leading "- ". A full stop that ends it goes too,
// but not the dots of "./...".
func plainLine(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "- ")
	s = strings.TrimLeft(s, "#")
	s = strings.NewReplacer("*", "", "`", "").Replace(s)
	s = strings.Join(strings.Fields(s), " ")
	if strings.HasSuffix(s, ".") && !strings.HasSuffix(s, "..") {
		s = s[:len(s)-1]
	}
	return s
}

// cutWords keeps s to max runes, cut at a word with "…" when it is longer.
func cutWords(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	cut := string(r[:max-1])
	if i := strings.LastIndexByte(cut, ' '); i > 0 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,;:") + "…"
}
