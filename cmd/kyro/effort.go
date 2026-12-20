package main

import (
	"fmt"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// effortOnOpen is the reasoning level a session opened in log goes on at,
// with a line saying so when it is not the saved default. A level given
// with --effort is used, and recorded when the session stood at another;
// else the level the session last recorded; else the saved default.
func effortOnOpen(log *session.Log, saved, flag string) (level, note string) {
	was, ok := "", false
	if log != nil {
		was, ok = session.SavedEffort(log.Path)
	}
	if !ok {
		was = saved
	}
	if flag != "" {
		if flag != was {
			log.Effort(flag)
		}
		return flag, ""
	}
	if was != saved {
		note = fmt.Sprintf("Reasoning effort: %s, as this session last used; new sessions use %s.", effortName(was), effortName(saved))
	}
	return was, note
}

// effortName names a level, "" and "default" being the server's own.
func effortName(level string) string {
	if level == "" || level == provider.DefaultEffort {
		return "the server's default"
	}
	return level
}

// joinNotes is the reopened session's note followed by the reasoning
// level's, either of which may be empty.
func joinNotes(note, effort string) string {
	note = strings.TrimSpace(note)
	switch {
	case effort == "":
		return note
	case note == "":
		return effort
	}
	return tools.FullStop(note) + " " + effort
}
