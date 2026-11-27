package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
)

// printedRows is what the conversation printed, as the terminal shows it:
// each block on its own lines, with no spaces at the ends of rows.
func printedRows(m *model) string {
	var out []string
	for _, b := range m.printed {
		out = append(out, b(m.width))
	}
	rows := strings.Split(ansi.Strip(strings.Join(out, "\n")), "\n")
	for i, r := range rows {
		rows[i] = strings.TrimRight(r, " ")
	}
	return strings.Join(rows, "\n")
}

// A message written while Kyro works prints its band with its empty row;
// the reply that follows adds none of its own.
func TestMidTurnBandHasOneBlankRow(t *testing.T) {
	for _, extra := range []string{"· Kyro reads it at its next step", "· after this turn"} {
		m := &model{width: 80, lastKind: kindWork}
		ev := agent.Event{Kind: agent.EvToolEnd, Tool: "read_file", Summary: "notes/cli.py", Display: "notes/cli.py · 120 lines"}
		m.emit(func(w int) string { return renderToolEnd(ev, w, false) })
		m.emit(func(w int) string { return renderUserWith("change of plan", extra, w) })
		m.streamFeed("Here is my reply.\n")
		m.streamFlush()
		got := printedRows(m)
		if strings.Contains(got, "\n\n\n") || !strings.Contains(got, extra+"\n\n◆ Here is my reply.") {
			t.Fatalf("%s:\n%q", extra, got)
		}
	}
	// A diff ends in its own empty row too: the reply after it adds none.
	m := &model{width: 80, lastKind: kindWork}
	ev := agent.Event{Kind: agent.EvToolEnd, Tool: "edit", Summary: "notes/cli.py", Display: "notes/cli.py · 1 line", Diff: "-4 a = 1\n+4 a = 2"}
	m.emit(func(w int) string { return renderToolEnd(ev, w, false) })
	m.streamFeed("Done.\n")
	m.streamFlush()
	if got := printedRows(m); strings.Contains(got, "\n\n\n") || !strings.Contains(got, "\n\n◆ Done.") {
		t.Fatalf("after a diff:\n%q", got)
	}
}
