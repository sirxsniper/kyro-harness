package tui

import (
	"strings"
	"testing"
)

// In the full window a block printed is rendered once, at the column's
// width, when it is printed: the frame after it draws its lines without
// rendering it again, and what was printed last is known from that one
// rendering (a block ending on a blank row, a hidden one).
func TestFullWindowRendersAPrintedBlockOnce(t *testing.T) {
	m := fullModel(t, 160, 45)
	m.View()
	m.rc.cover++ // as the model's events come: the page has items of its own for them
	n, widths := 0, map[int]int{}
	m.emit(func(w int) string { n++; widths[w]++; return "  a line\n" })
	if !m.lastBlank {
		t.Fatal("the block ends on a blank row")
	}
	m.emit(func(w int) string { n++; widths[w]++; return hiddenBlock })
	if !m.lastBlank {
		t.Fatal("a hidden block leaves the last row as it was")
	}
	m.emit(func(w int) string { n++; widths[w]++; return "  another" })
	if m.lastBlank {
		t.Fatal("the last row is not blank")
	}
	m.View()
	m.View()
	if n != 3 {
		t.Fatalf("three blocks were rendered %d times", n)
	}
	if cw := m.contentWidth(); len(widths) != 1 || widths[cw] != 3 {
		t.Fatalf("rendered at %v, want the column's width %d", widths, cw)
	}
	if v := strings.Join(m.fullLines(m.contentWidth()), "\n"); !strings.Contains(v, "a line") || !strings.Contains(v, "another") {
		t.Fatalf("the lines:\n%s", v)
	}
	// A change of width renders them again, at the new column's width.
	m.Update(teaSize(120, 40))
	m.View()
	if n != 6 || widths[m.contentWidth()] != 3 {
		t.Fatalf("after a resize: %d renderings at %v", n, widths)
	}
}

// A streamed line is rendered once as it is fed, for its spacing and its
// first drawing, and the block draws the same at that width again and at
// any other.
func TestStreamedLineRenderedOnceAndDrawsTheSameAgain(t *testing.T) {
	st := &streamState{width: 60}
	line := "A line of the reply with **bold** words that wraps past sixty columns for sure."
	blocks, opened := st.feed(line)
	if !opened || len(blocks) != 1 || !st.prevTall {
		t.Fatalf("%d blocks, opened %v, tall %v", len(blocks), opened, st.prevTall)
	}
	first := blocks[0](60)
	if first != renderLine(line, true, false, 60) {
		t.Fatalf("the first drawing:\n%s", first)
	}
	if again := blocks[0](60); again != first {
		t.Fatalf("drawn again:\n%s\nwant:\n%s", again, first)
	}
	if other := blocks[0](100); other != renderLine(line, true, false, 100) || other == first {
		t.Fatalf("at another width:\n%s", other)
	}
	// A short line is not tall, and stays so.
	st = &streamState{width: 60}
	blocks, _ = st.feed("Short.")
	if st.prevTall || strings.Count(blocks[0](60), "\n") != 0 {
		t.Fatal("a short line took one row")
	}
}
