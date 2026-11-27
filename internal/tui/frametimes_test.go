package tui

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// drawnSince draws and gives what was drawn with the ways span can have
// written the time since started while it drew: read just before and just
// after, so a slow machine crossing a rounding step does not matter.
func drawnSince(started time.Time, draw func() string) (string, []string) {
	before := span(time.Since(started))
	out := draw()
	return out, []string{before, span(time.Since(started))}
}

// holdsOne says whether s holds pre + one of the times + post.
func holdsOne(s, pre string, times []string, post string) bool {
	for _, d := range times {
		if strings.Contains(s, pre+d+post) {
			return true
		}
	}
	return false
}

// goDuration is a time written the way Go prints a duration ("12m33s",
// "1h2m3s"), or as a clock ("1:23").
var goDuration = regexp.MustCompile(`\d+[hm]\d+s|\d+:\d\d`)

// The working line, the compaction bar and a finished task's row write
// their times as every other time on the screen is written.
func TestFrameTimesAreWrittenOneWay(t *testing.T) {
	m := frameScene(t, 120, 40, t.TempDir())
	m.running, m.started = true, time.Now().Add(-(12*time.Minute + 33*time.Second))
	row, took := drawnSince(m.started, func() string { return workingRow(m) })
	if !holdsOne(row, "turn ", took, " · ") || goDuration.MatchString(row) {
		t.Errorf("the working line: %q, want the turn as %q", row, took)
	}

	m = memoryModel(t)
	m.onCompactProgress(&agent.CompactProgress{Phase: "reading", Tokens: 84200, Expected: 3000})
	m.compact.started = time.Now().Add(-(4*time.Minute + 12*time.Second))
	bar, took := drawnSince(m.compact.started, func() string { return ansi.Strip(m.compactBar(120)) })
	if !holdsOne(bar, "", took, " · esc to stop") || goDuration.MatchString(bar) {
		t.Errorf("the compaction bar:\n%s\nwant %q", bar, took)
	}

	start := time.Now().Add(-10 * time.Minute)
	todos := []tools.Todo{
		{Content: "Read the parser", Status: "completed", Started: start, Ended: start.Add(83 * time.Second)},
		{Content: "Write the tests", Status: "in_progress", Started: start.Add(83 * time.Second)},
	}
	var done string
	for _, l := range m.tasksPanelLines(todos, 100) {
		if l := ansi.Strip(l); strings.Contains(l, "Read the parser") {
			done = l
		}
	}
	if !strings.HasSuffix(strings.TrimRight(done, " "), span(83*time.Second)) || goDuration.MatchString(done) {
		t.Errorf("the finished task: %q, want %q", done, span(83*time.Second))
	}
}
