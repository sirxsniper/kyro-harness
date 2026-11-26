package tui

import (
	"strings"
	"testing"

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

func TestBypassCheckChangeShowsAsADiff(t *testing.T) {
	out := ansi.Strip(renderToolEnd(agent.Event{Kind: agent.EvToolEnd, Tool: "workflow", Summary: "checks",
		Display: "checks changed without asking (Bypass) · a typo in the pattern", Diff: "-1 grep -q nothere x\n+1 grep -q there x"}, 100, false))
	for _, want := range []string{"changed without asking (Bypass) · a typo in the pattern", "1 − grep -q nothere x", "1 + grep -q there x"} {
		if !strings.Contains(out, want) {
			t.Fatalf("%q missing:\n%s", want, out)
		}
	}
}
