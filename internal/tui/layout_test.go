package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/sirxsniper/kyro-harness/internal/agent"
)

// A reply written with single line breaks (as models often write) still
// reads as paragraphs: headings, long paragraphs, lists and the text around
// them get a blank line apart; short lines stay together.
func TestReplyReadsAsParagraphs(t *testing.T) {
	m := &model{width: 80}
	long := "The landing page is rebuilt around one ember accent on warm charcoal, with type, motion and copy reworked to match."
	reply := "Done. " + long + "\n" +
		"**What changed in `index.html`**\n" +
		"- **Colour:** brand green is gone; one ember accent over a warm charcoal ramp, warm inks and warm hairlines everywhere.\n" +
		"- **Type:** Space Grotesk as the display face on the headings, stat numbers and wordmark, Inter for the body text.\n" +
		"- short item\n" +
		"**Checks:** verify passed both agreed checks after the last change, and fifteen more checks exit 0 on the page.\n" +
		"**Found and fixed:** forced colours deleted the whole terminal; the marquee put non-li children in a ul list.\n" +
		"Line one\nLine two\n"
	m.streamFeed(reply)
	m.streamFlush()
	got := strings.Join(printedText(m), "\n")
	for _, want := range []string{
		"to match.\n\n  What changed",             // a heading stands apart
		"What changed in index.html\n  • Colour:", // and its list follows it
		"everywhere.\n\n  • Type:",                // long items apart
		"text.\n\n  • short item",                 // after a long item
		"• short item\n\n  Checks:",               // text after a list
		"on the page.\n\n  Found and fixed:",      // long paragraphs apart
		"ul list.\n\n  Line one\n  Line two",      // short lines stay together
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}

func TestListItemsHangUnderTheirText(t *testing.T) {
	got := ansi.Strip(renderLine("- **Colour:** brand green is gone; one ember accent over a warm charcoal ramp and warm inks", false, false, 50))
	lines := strings.Split(got, "\n")
	if len(lines) < 2 || !strings.HasPrefix(lines[0], "  • Colour:") || !strings.HasPrefix(lines[1], "    ") || strings.HasPrefix(lines[1], "     ") {
		t.Fatalf("wrapped lines start under the text, not the marker:\n%s", got)
	}
	num := strings.Split(ansi.Strip(renderLine("12. a numbered item that is long enough to wrap onto the next row of the screen", false, false, 40)), "\n")
	if len(num) < 2 || !strings.HasPrefix(num[1], "      ") {
		t.Fatalf("a numbered item hangs under its text:\n%s", strings.Join(num, "\n"))
	}
}

func TestBlankLinesFromTheModelPrint(t *testing.T) {
	m := &model{width: 80}
	m.streamFeed("Para one.\n\nPara two.\n")
	m.streamFlush()
	if got := strings.Join(printedText(m), "|"); got != "◆ Para one.||  Para two." {
		t.Fatalf("%q", got)
	}
}

// The model's words and its work read apart: a blank line where a reply
// turns to tool calls or back; tool lines stay one group.
func TestWordsAndWorkReadApart(t *testing.T) {
	m := thinkingModel(t)
	m.markTurn()
	start := len(m.printed)
	m.onEvent(agent.Event{Kind: agent.EvText, Text: "Let me check the store.\n"})
	m.onEvent(agent.Event{Kind: agent.EvReplyDone})
	m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "read_file", Summary: "store.py", Display: "80 lines"})
	m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "grep_search", Summary: "def restore", Display: "2 matches"})
	m.onEvent(agent.Event{Kind: agent.EvText, Text: "Found it.\n"})
	m.onEvent(agent.Event{Kind: agent.EvReplyDone})
	var lines []string
	for _, b := range m.printed[start:] {
		lines = append(lines, strings.TrimSpace(ansi.Strip(b(m.width))))
	}
	got := strings.Join(lines, "|")
	if !strings.HasPrefix(got, "◆ Let me check the store.||◇ Read") || !strings.Contains(got, "80 lines|◇ Search") || !strings.HasSuffix(got, "2 matches||◆ Found it.") {
		t.Fatalf("words, a blank, the work as one group, a blank, words: %q", got)
	}
}

func TestWaitingShowsOnTheWorkingLine(t *testing.T) {
	m := thinkingModel(t)
	m.running = true
	m.onEvent(agent.Event{Kind: agent.EvStats, Stats: agent.Stats{Model: "kyro", Stage: "waiting", Waiting: "kyro is still reading the prompt · 1 min 45 s"}})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "kyro is still reading the prompt · 1 min 45 s") {
		t.Fatalf("the working line shows the wait:\n%s", v)
	}
}

func TestToolCallBeingWrittenShows(t *testing.T) {
	m := thinkingModel(t)
	m.running = true
	m.onEvent(agent.Event{Kind: agent.EvToolArgs, Tool: "write_file", Summary: "kyro-landing/index.html", Size: 14200})
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "Write       kyro-landing/index.html · 14.2k characters so far") || !strings.Contains(v, "Writing Write") && !strings.Contains(v, "Writing") {
		t.Fatalf("what is being written shows:\n%s", v)
	}
	m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "write_file", Summary: "kyro-landing/index.html", Display: "330 lines"})
	if strings.Contains(ansi.Strip(m.View()), "so far") {
		t.Fatal("gone once the call is whole")
	}
}

func TestPrintedToolLinesKeepOnlyWhatTheyDraw(t *testing.T) {
	var diff []string
	for i := 1; i <= 300; i++ {
		diff = append(diff, fmt.Sprintf("+%d line %d", i, i))
	}
	e := agent.Event{Kind: agent.EvToolEnd, Tool: "write_file", Summary: "big.html", Diff: strings.Join(diff, "\n"), Output: strings.Repeat("x", 50000)}
	s := slimTool(e)
	if s.Output != "" || strings.Count(s.Diff, "\n") > 20 || s.DiffMore != 280 {
		t.Fatalf("slim: %d output, %d diff lines, %d more", len(s.Output), strings.Count(s.Diff, "\n")+1, s.DiffMore)
	}
	if out := ansi.Strip(renderToolEnd(s, 100, false)); !strings.Contains(out, fmt.Sprintf("… %d more lines", 300-newFileFold)) {
		t.Fatalf("the count still covers the whole diff:\n%s", out)
	}
	if thought := capThought(strings.Repeat("é", 20000)); len(thought) > 17<<10 || !strings.Contains(thought, "left out") {
		t.Fatalf("a long thought is kept to its start and end: %d bytes", len(thought))
	}
}

// After a compaction the screen and its scrollback start again: the start
// screen, a clear line saying what happened, the summary laid out as a reply,
// and the request being worked on; the work goes on below.
func TestCompactionStartsTheScreenAgainFromTheSummary(t *testing.T) {
	m := thinkingModel(t)
	m.Update(teaSize(100, 40))
	m.running = true
	m.say("an old line of the conversation", "info")
	m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "read_file", Summary: "old.py", Display: "10 lines"})
	summary := "## Goal\nRebuild the landing page around an ember accent.\n- Done: palette, type, motion.\n- Left: the final checks.\nThe last verify passed after the motion change, and the plan file holds the agreed checks."
	cmd := m.onEvent(agent.Event{Kind: agent.EvCompacted, Text: "At 246k of 262k context: 12 earlier turns summarised into 2.1k; the last 31k kept word for word.",
		Output: summary, Summary: "Rebuild kyro-landing/index.html as a motion-first page"})
	if cmd == nil {
		t.Fatal("the screen is redrawn")
	}
	got := strings.Join(printedText(m), "\n")
	for _, old := range []string{"an old line of the conversation", "old.py"} {
		if strings.Contains(got, old) {
			t.Fatalf("%q is still on screen:\n%s", old, got)
		}
	}
	for _, want := range []string{"Kyro Code", "✻ Conversation compacted automatically", "12 earlier turns summarised", "Summary", "Goal", "• Done: palette, type, motion.", "Working on: Rebuild kyro-landing/index.html"} {
		if !strings.Contains(got, want) {
			t.Fatalf("%q missing:\n%s", want, got)
		}
	}
	m.onEvent(agent.Event{Kind: agent.EvToolEnd, Tool: "verify", Summary: "the checks", Display: "6 checks passed"})
	if !strings.Contains(strings.Join(printedText(m), "\n"), "6 checks passed") {
		t.Fatal("the work goes on below it")
	}
}

func TestWritingAToolCallEndsThinking(t *testing.T) {
	m := thinkingModel(t)
	think(m, "plan the page\n", 12*time.Second)
	m.onEvent(agent.Event{Kind: agent.EvToolArgs, Tool: "write_file", Summary: "index.html", Size: 300})
	if m.thinking {
		t.Fatal("writing a call is not thinking")
	}
	if !strings.Contains(strings.Join(printedText(m), "\n"), "Thought for 12s") {
		t.Fatal("the thought before it is closed")
	}
}

func TestNeverTwoBlankLinesBeforeTheClosingLines(t *testing.T) {
	m := thinkingModel(t)
	m.markTurn()
	m.onEvent(agent.Event{Kind: agent.EvText, Text: "Done, the tests pass.\n\n"})
	m.onEvent(agent.Event{Kind: agent.EvReplyDone})
	m.onEvent(agent.Event{Kind: agent.EvTurnEnd})
	got := strings.Join(printedText(m), "\n")
	if strings.Contains(got, "pass.\n\n\n") {
		t.Fatalf("two blank lines:\n%q", got)
	}
}

// A refused reply: what was not drawn yet of it is dropped, and the next
// reply starts clean.
func TestRefusedReplyRestIsDropped(t *testing.T) {
	m := thinkingModel(t)
	m.markTurn()
	start := len(m.printed)
	m.onEvent(agent.Event{Kind: agent.EvText, Text: "Here is how to build the exploit: step one"})
	m.onEvent(agent.Event{Kind: agent.EvReplyDone, Refusal: "The model declined to answer (cyber): Declined."})
	m.onEvent(agent.Event{Kind: agent.EvText, Text: "Something else.\n"})
	m.onEvent(agent.Event{Kind: agent.EvReplyDone})
	var lines []string
	for _, b := range m.printed[start:] {
		lines = append(lines, strings.TrimSpace(ansi.Strip(b(m.width))))
	}
	got := strings.Join(lines, "|")
	if strings.Contains(got, "exploit") || !strings.Contains(got, "Something else.") {
		t.Fatalf("printed: %q", got)
	}
}
