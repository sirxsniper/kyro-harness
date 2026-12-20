package tui

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// textWords is s as its words, in order, whatever rows they fall on.
func textWords(s string) string { return strings.Join(strings.Fields(ansi.Strip(s)), " ") }

// Every row of /help fits the width it is drawn at: a meaning too long for
// it goes on under itself at its column, and no word is lost.
func TestHelpRowsFitTheWidth(t *testing.T) {
	for _, goos := range []string{"linux", "darwin", "windows"} {
		asOn(t, goos)
		m := fullModel(t, 160, 45)
		help := m.helpBlock()
		whole := textWords(help(1000))
		for _, w := range []int{115, 82, 79, 60} {
			h := ansi.Strip(help(w))
			for _, r := range strings.Split(h, "\n") {
				if ansi.StringWidth(r) > w {
					t.Errorf("%s at %d: a row of %d: %q", goos, w, ansi.StringWidth(r), r)
				}
			}
			if textWords(h) != whole {
				t.Errorf("%s at %d: words lost or moved:\n%s", goos, w, h)
			}
		}
	}

	// A title with no note ends at its name.
	if h := fullModel(t, 160, 45).helpBlock()(82); !strings.Contains(h, "\n  "+sBold.Render("Session")+"\n") {
		t.Errorf("the Session title:\n%q", h)
	}

	// tab's meaning goes on at its column, beside the sidebar at 120x40.
	m := fullModel(t, 120, 40)
	rows := strings.Split(ansi.Strip(m.helpBlock()(m.contentWidth())), "\n")
	for i, r := range rows {
		if strings.HasPrefix(r, "    tab ") {
			at := strings.Index(r, "while Kyro works")
			next := rows[i+1]
			if at != 4+21+1 || strings.TrimSpace(next[:at]) != "" || next[at] == ' ' || !strings.HasSuffix(next, "or the work") {
				t.Fatalf("tab:\n%s\n%s", r, next)
			}
			return
		}
	}
	t.Fatal("no tab row")
}

// Every row of /hotkeys fits beside the sidebar and on an 80-column
// window: a long meaning goes on under itself at its column, and the
// title's example goes whole onto a row of its own.
func TestHotkeysRowsFitTheConversation(t *testing.T) {
	t.Setenv("KYRO_HOME", "/home/sam/.kyro")
	for _, goos := range []string{"linux", "darwin", "windows"} {
		asOn(t, goos)
		for _, sz := range [][2]int{{160, 45}, {120, 40}, {100, 30}, {80, 24}} {
			m := frameScene(t, sz[0], sz[1], "/home/sam/code/notes")
			m.cmdHotkeys()
			cw := m.contentWidth()
			out := m.printed[len(m.printed)-1]
			h := ansi.Strip(out(cw))
			for _, r := range strings.Split(h, "\n") {
				if ansi.StringWidth(r) > cw {
					t.Errorf("%s %dx%d: a row of %d in %d: %q", goos, sz[0], sz[1], ansi.StringWidth(r), cw, r)
				}
			}
			if textWords(h) != textWords(out(1000)) {
				t.Errorf("%s %dx%d: words lost:\n%s", goos, sz[0], sz[1], h)
			}
			if !strings.Contains(h, `for example {"editor": "ctrl+e"}`) {
				t.Errorf("%s %dx%d: the example is split:\n%s", goos, sz[0], sz[1], h)
			}
		}
	}

	// The example goes under "change" only when the title row cannot hold it.
	m := frameScene(t, 160, 45, "/home/sam/code/notes")
	m.cmdHotkeys()
	keys := m.printed[len(m.printed)-1]
	file := filepath.Join("/home/sam/.kyro", "keybindings.json") // with \ on Windows
	if one := ansi.Strip(keys(120)); !strings.HasPrefix(one, `  Keys  · change them in `+file+`, for example {"editor": "ctrl+e"}`+"\n") {
		t.Errorf("the title on a wide window:\n%s", one)
	}
	if two := strings.Split(ansi.Strip(keys(79)), "\n"); two[0] != "  Keys  · change them in "+file+"," || two[1] != `          for example {"editor": "ctrl+e"}` {
		t.Errorf("the title on 79 columns:\n%s\n%s", two[0], two[1])
	}

	// A meaning too long for the row goes on at its column, and a key too
	// wide for its column has its meaning on the row under it, in that
	// column.
	m = frameScene(t, 80, 24, "/home/sam/code/notes")
	m.userKeys = map[string]string{"thinking": "ctrl+shift+alt+t"}
	m.cmdHotkeys()
	rows := strings.Split(ansi.Strip(m.printed[len(m.printed)-1](70)), "\n")
	stop := -1
	for _, r := range rows {
		if strings.HasPrefix(r, "  stop ") {
			stop = strings.Index(r, "stop Kyro")
		}
	}
	for i, r := range rows {
		if strings.HasPrefix(r, "  thinking ") {
			if !strings.Contains(r, "ctrl+shift+alt+t (and ctrl+t)") || strings.Contains(r, "show") || i+2 >= len(rows) || stop < 0 {
				t.Fatalf("thinking: %q", r)
			}
			what, more := rows[i+1], rows[i+2]
			if strings.Index(what, "show or hide") != stop || len(more) <= stop || strings.TrimSpace(more[:stop]) != "" || more[stop] == ' ' || !strings.HasSuffix(more, " full") {
				t.Fatalf("thinking, meaning at %d:\n%s\n%s\n%s", stop, r, what, more)
			}
			return
		}
	}
	t.Fatal("no thinking row")
}
