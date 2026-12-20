package tui

import (
	"strings"
	"testing"
	"time"
)

// The message box is as tall with the cursor showing as with it hidden,
// whatever ends its rows: joined emoji with VS16 after a later character,
// skin tones, flags, wide letters, wherever the box's width cuts them and
// wherever the cursor stands. Both halves of the blink are drawn on
// purpose, for every cut, so a difference shows every time (the screen
// test catches it only when the blink happens to fall on such a row).
func TestBoxHeightNeverFollowsTheCursor(t *testing.T) {
	zombie := "🧟‍♂️"
	fills := []string{zombie, joinedVS16, "👍🏽", "🇬🇧", "漢", "👨‍👩‍👧‍👦"}
	for _, size := range [][2]int{{203, 52}, {160, 45}, {120, 40}, {80, 24}} {
		m := frameScene(t, size[0], size[1], "/src/app")
		bw := max(m.width-4, 22)
		rows := func(blink bool) int {
			m.ta.Cursor.Blink = blink
			return strings.Count(m.inputText(bw-4), "\n") + 1
		}
		for _, fill := range fills {
			for n := 0; n <= bw; n++ {
				for _, text := range []string{
					strings.Repeat("c", n) + strings.Repeat(fill, 60),
					strings.Repeat("c", n) + strings.Repeat(fill, 3),
					"the units " + joinedVS16 + "\n" + strings.Repeat("d", n) + fill,
				} {
					m.ta.SetValue(text)
					m.fitInput()
					for _, col := range []int{-1, 0, n / 2, n + 1} {
						if col >= 0 {
							m.ta.SetCursor(col)
						}
						shown, hidden := rows(false), rows(true)
						if shown != hidden {
							t.Fatalf("%dx%d, %d c's then %q, cursor at %d: %d rows with the cursor showing, %d with it hidden",
								size[0], size[1], n, fill, col, shown, hidden)
						}
					}
				}
			}
		}
	}
}

// The same on the full window, as the screen test draws it: the bottom
// area keeps its height through both halves of the blink, with tasks and
// queued messages that end on joined emoji beside and above the box.
func TestBottomAreaNeverFollowsTheCursor(t *testing.T) {
	zombie := "🧟‍♂️"
	for _, size := range [][2]int{{203, 52}, {160, 45}, {80, 24}} {
		d := newDriftRun(t, size[0], size[1], false, false)
		m := d.m
		d.reply("Added " + zombie + " to the roster.\n")
		for n := 1; n <= size[0]; n++ {
			m.queued = []string{strings.Repeat("a", n) + strings.Repeat(zombie, 40)}
			m.ta.SetValue(strings.Repeat("c", n) + strings.Repeat(zombie, 60))
			m.fitInput()
			m.sideAt = time.Time{}
			m.dirty()
			m.ta.Cursor.Blink = false
			m.View()
			shown := m.fv.footRows
			m.ta.Cursor.Blink = true
			m.View()
			if hidden := m.fv.footRows; hidden != shown {
				t.Fatalf("%dx%d, %d c's: the bottom area is %d rows with the cursor showing, %d with it hidden", size[0], size[1], n, shown, hidden)
			}
		}
	}
}
