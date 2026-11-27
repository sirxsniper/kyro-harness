package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// A picker's detail too long for its row is cut at the box's padding, not
// cells before it, and no row runs past the box.
func TestPickerDetailUsesItsRoom(t *testing.T) {
	for _, w := range []int{80, 100, 120} {
		m := fullModel(t, w, 30)
		m.pick = &picker{title: "Settings", items: []pickItem{
			{Label: "Vision model", Detail: "automatic (a model on your server that reads pictures, chosen when one is asked for, and kept for the rest of the session)", Value: "a"},
			{Label: "Theme", Detail: "kyro", Value: "b"},
		}}
		rows := strings.Split(ansi.Strip(m.viewPicker()), "\n")
		var row string
		for _, r := range rows {
			if strings.Contains(r, "Vision model") {
				row = r
			}
			if ansi.StringWidth(r) > m.width-1 {
				t.Fatalf("%d: a row %d wide: %q", w, ansi.StringWidth(r), r)
			}
		}
		if !strings.HasSuffix(row, "…  │") {
			t.Fatalf("%d: the cut detail ends before the padding: %q", w, row)
		}
	}
}
