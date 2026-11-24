package tui

import (
	"os"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/cancelreader"
	"golang.org/x/term"
)

var (
	bgOnce sync.Once
	typed  []byte // keys typed while the terminal was asked; handed to the screen
)

// prepareTerminal settles whether the terminal is dark before anything is
// drawn. Left to itself the style library asks the terminal and waits up to
// five seconds for an answer, reading (and losing) whatever is typed
// meanwhile; Kyro asks once and waits a fraction of a second at most.
func prepareTerminal() {
	bgOnce.Do(func() {
		dark, rest := detectDark(400 * time.Millisecond)
		lipgloss.SetHasDarkBackground(dark)
		typed = rest
	})
}

var (
	cursorReply = regexp.MustCompile(`\x1b\[\d+;\d+R`)
	bgReply     = regexp.MustCompile(`\x1b\]11;rgba?:([0-9a-fA-F]{1,4})/([0-9a-fA-F]{1,4})/([0-9a-fA-F]{1,4})`)
	bgReplyFull = regexp.MustCompile(`\x1b\]11;[^\x07\x1b]*(\x07|\x1b\\)`)
)

// detectDark reports whether the terminal background is dark: from
// COLORFGBG when set, else by asking the terminal (background colour, then
// cursor position, which every terminal answers, so a terminal that ignores
// the first question still ends the wait at once). Unknown means dark. It
// also returns whatever else was typed during the wait.
func detectDark(wait time.Duration) (dark bool, rest []byte) {
	if v := os.Getenv("COLORFGBG"); v != "" { // "foreground;background", ANSI colour numbers
		f := strings.Split(v, ";")
		if n, err := strconv.Atoi(f[len(f)-1]); err == nil {
			return n < 7 || n == 8, nil
		}
	}
	in, out := int(os.Stdin.Fd()), int(os.Stdout.Fd())
	if runtime.GOOS == "windows" || os.Getenv("TERM") == "dumb" || !term.IsTerminal(in) || !term.IsTerminal(out) {
		return true, nil
	}
	old, err := term.MakeRaw(in)
	if err != nil {
		return true, nil
	}
	defer term.Restore(in, old)
	r, err := cancelreader.NewReader(os.Stdin)
	if err != nil {
		return true, nil
	}
	defer r.Close()
	if _, err := os.Stdout.WriteString("\x1b]11;?\x1b\\\x1b[6n"); err != nil {
		return true, nil
	}
	got := make(chan []byte, 1)
	go func() {
		var buf []byte
		b := make([]byte, 256)
		for {
			n, err := r.Read(b)
			buf = append(buf, b[:n]...)
			if err != nil || cursorReply.Match(buf) || len(buf) > 4096 {
				got <- buf
				return
			}
		}
	}()
	var reply []byte
	select {
	case reply = <-got:
	case <-time.After(wait):
		r.Cancel()
		reply = <-got
	}
	rest = cursorReply.ReplaceAll(bgReplyFull.ReplaceAll(reply, nil), nil)
	return darkFromReply(reply), rest
}

// darkFromReply reads the background colour from a terminal's answer.
func darkFromReply(b []byte) bool {
	m := bgReply.FindSubmatch(b)
	if m == nil {
		return true
	}
	var lum float64
	for i, w := range []float64{0.2126, 0.7152, 0.0722} {
		v, _ := strconv.ParseUint(string(m[i+1]), 16, 32)
		full := float64(uint64(1)<<(4*len(m[i+1])) - 1)
		lum += w * float64(v) / full
	}
	return lum < 0.5
}

// typedKeys turns keys typed before the screen started into key messages:
// letters, digits, spaces and Enter; anything else is dropped.
func typedKeys(b []byte) []tea.Msg {
	var out []tea.Msg
	var run []rune
	flush := func() {
		if len(run) > 0 {
			out = append(out, tea.KeyMsg{Type: tea.KeyRunes, Runes: run})
			run = nil
		}
	}
	for _, r := range string(b) {
		switch {
		case r == '\r' || r == '\n':
			flush()
			out = append(out, tea.KeyMsg{Type: tea.KeyEnter})
		case r >= ' ' && r != 0x7f:
			run = append(run, r)
		}
	}
	flush()
	return out
}
