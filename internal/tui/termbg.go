package tui

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/cancelreader"
	"github.com/muesli/termenv"
	"golang.org/x/term"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

var (
	bgOnce sync.Once
	typed  []byte // keys typed while the terminal was asked; handed to the screen

	termMu     sync.Mutex
	asked      bool   // the terminal was asked for its background at start
	askedDark  bool   // and this is what it said
	coloursAre string // how many colours are in use and why, for kyro doctor
	syncs      bool   // the terminal said it has synchronised output (mode 2026)
)

// terminalPrefs gives the user's Colours and Background settings.
var terminalPrefs = func() (colours, background string) {
	s, err := config.Load()
	if err != nil {
		return "", ""
	}
	return s.Colours, s.Background
}

// prepareTerminal settles how many colours the terminal shows and whether
// it is dark before anything is drawn. Left to itself the style library
// asks the terminal and waits up to five seconds for an answer, reading
// (and losing) whatever is typed meanwhile; Kyro asks once and waits a
// fraction of a second at most.
func prepareTerminal() { bgOnce.Do(startTerminal) }

// askDark asks the terminal whether its background is dark, waiting up to
// wait for the answer.
var askDark = detectDark

// askSync asks the terminal only whether it has synchronised output,
// waiting up to wait, and returns what else was typed meanwhile.
var askSync = func(wait time.Duration) []byte {
	_, rest := askTerminal(wait, false)
	return rest
}

// terminalSyncs reports whether the terminal said it has synchronised
// output, so frames can be drawn in it.
func terminalSyncs() bool {
	termMu.Lock()
	defer termMu.Unlock()
	return syncs
}

// startTerminal is prepareTerminal's work, done once. When the Background
// setting chooses the shade the terminal is still asked, so that auto
// chosen later in /settings has its answer; only KYRO_BACKGROUND, which
// wins over the setting at any time, spares the question. The same
// question asks whether the terminal draws frames whole (synchronised
// output); with KYRO_BACKGROUND it is asked that alone.
func startTerminal() {
	colours, background := terminalPrefs()
	p, why := colourProfile(colours, os.Getenv, stdoutIsTerminal(), autoColours)
	ran := false
	ask := func() (bool, []byte) {
		d, rest := askDark(400 * time.Millisecond)
		ran, asked, askedDark = true, true, d
		return d, rest
	}
	dark, rest := darkFor(background, os.Getenv, ask)
	if _, env := chosenShade(os.Getenv("KYRO_BACKGROUND")); !ran && !env {
		_, rest = ask()
	} else if !ran {
		rest = askSync(400 * time.Millisecond)
	}
	termMu.Lock()
	coloursAre = why
	termMu.Unlock()
	lipgloss.SetColorProfile(p)
	lipgloss.SetHasDarkBackground(dark)
	typed = rest
	buildStyles()
}

// setColourMode sets how many colours Kyro draws with: "auto", "truecolor"
// or "256" (KYRO_COLOURS still wins). The caller redraws the screen.
func setColourMode(v string) {
	prepareTerminal()
	p, why := colourProfile(v, os.Getenv, stdoutIsTerminal(), autoColours)
	termMu.Lock()
	coloursAre = why
	termMu.Unlock()
	lipgloss.SetColorProfile(p)
	buildStyles()
}

// setBackground sets whether the terminal's background is dark: "auto",
// "dark" or "light" (KYRO_BACKGROUND still wins). The caller redraws the
// screen.
func setBackground(v string) {
	prepareTerminal()
	dark, _ := darkFor(v, os.Getenv, func() (bool, []byte) {
		if asked {
			return askedDark, nil
		}
		return darkFromColorFGBG(os.Getenv("COLORFGBG")), nil
	})
	lipgloss.SetHasDarkBackground(dark)
	buildStyles()
}

// TerminalColours says how many colours Kyro draws with here and why, as
// in "256 colours (TERM=xterm-256color, no COLORTERM)", and whether that is
// true colour.
func TerminalColours() (string, bool) {
	prepareTerminal()
	termMu.Lock()
	defer termMu.Unlock()
	return coloursAre, lipgloss.ColorProfile() == termenv.TrueColor
}

// darkFor settles whether the background is dark: KYRO_BACKGROUND first,
// then the Background setting, then detect.
func darkFor(setting string, getenv func(string) string, detect func() (bool, []byte)) (bool, []byte) {
	for _, v := range []string{getenv("KYRO_BACKGROUND"), setting} {
		if dark, ok := chosenShade(v); ok {
			return dark, nil
		}
	}
	return detect()
}

// chosenShade reads a Background value: whether it says dark, and whether
// it says dark or light at all (auto and anything else do not).
func chosenShade(v string) (dark, ok bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "dark":
		return true, true
	case "light":
		return false, true
	}
	return false, false
}

// colourProfile is how many colours to draw with for the Colours setting v,
// and why: KYRO_COLOURS first, then the setting, then what the terminal
// is found to show (auto). Output that is not a terminal gets what its
// environment says unless a number of colours is chosen: no colour, or 16
// with CLICOLOR_FORCE.
func colourProfile(v string, getenv func(string) string, tty bool, auto func() (termenv.Profile, string)) (termenv.Profile, string) {
	for _, c := range []struct{ v, from string }{{getenv("KYRO_COLOURS"), "KYRO_COLOURS=" + getenv("KYRO_COLOURS")}, {v, "/settings → Colours"}} {
		switch strings.ToLower(strings.TrimSpace(c.v)) {
		case "truecolor", "truecolour", "24bit":
			return termenv.TrueColor, "true colour (" + c.from + ")"
		case "256":
			return termenv.ANSI256, "256 colours (" + c.from + ")"
		}
	}
	if !tty {
		if p := termenv.EnvColorProfile(); p != termenv.Ascii {
			return p, "16 colours (CLICOLOR_FORCE, not a terminal)"
		}
		return termenv.Ascii, "no colour (not a terminal)"
	}
	return auto()
}

var autoOnce struct {
	sync.Once
	p   termenv.Profile
	why string
}

// autoColours is what this terminal is found to show, worked out once.
func autoColours() (termenv.Profile, string) {
	autoOnce.Do(func() {
		autoOnce.p, autoOnce.why = detectProfile(os.Getenv, termenv.EnvColorProfile(), tmuxFeatures)
	})
	return autoOnce.p, autoOnce.why
}

// detectProfile works out how many colours a terminal shows, starting from
// what its environment says (env, which keeps NO_COLOR) and correcting what
// that misses: ssh forwards TERM but not COLORTERM, iTerm2 names itself in
// LC_TERMINAL, tmux can be asked, and a plain xterm or screen shows 256.
func detectProfile(getenv func(string) string, env termenv.Profile, tmux func() string) (termenv.Profile, string) {
	if getenv("NO_COLOR") != "" {
		return termenv.Ascii, "no colour (NO_COLOR is set)"
	}
	t, ct := getenv("TERM"), getenv("COLORTERM")
	termIs := "TERM=" + t
	switch {
	case t == "" && runtime.GOOS == "windows":
		termIs = "Windows console"
	case t == "":
		termIs = "TERM is not set"
	}
	if env == termenv.TrueColor {
		if ct != "" {
			termIs = "COLORTERM=" + ct
		}
		return termenv.TrueColor, "true colour (" + termIs + ")"
	}
	because := termIs + ", no COLORTERM"
	if ct != "" {
		because = termIs + ", COLORTERM=" + ct
	}
	if getenv("LC_TERMINAL") == "iTerm2" {
		return termenv.TrueColor, "true colour (LC_TERMINAL=iTerm2)"
	}
	if getenv("TMUX") != "" {
		if strings.Contains(","+tmux()+",", ",RGB,") {
			return termenv.TrueColor, "true colour (tmux reports RGB)"
		}
		return termenv.ANSI256, "256 colours (inside tmux, which does not report RGB)"
	}
	if (env == termenv.ANSI || env == termenv.Ascii) && (t == "xterm" || strings.HasPrefix(t, "screen")) {
		return termenv.ANSI256, "256 colours (" + because + ")"
	}
	switch env {
	case termenv.ANSI256:
		return env, "256 colours (" + because + ")"
	case termenv.ANSI:
		return env, "16 colours (" + because + ")"
	}
	return env, "no colour (" + because + ")"
}

// tmuxFeatures asks the tmux Kyro runs in what the terminal outside it can
// do, as a list like "RGB,title,256", waiting 300 ms at most.
func tmuxFeatures() string {
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, "tmux", "display-message", "-p", "#{client_termfeatures}").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func stdoutIsTerminal() bool { return term.IsTerminal(int(os.Stdout.Fd())) }

var (
	syncReply   = regexp.MustCompile(`\x1b\[\?2026;([0-4])\$y`)
	cursorReply = regexp.MustCompile(`\x1b\[\d+;\d+R`)
	bgReply     = regexp.MustCompile(`\x1b\]11;rgba?:([0-9a-fA-F]{1,4})/([0-9a-fA-F]{1,4})/([0-9a-fA-F]{1,4})`)
)

// answerRest is how much longer an answer that has begun but not ended
// when the wait runs out is given to end, so that none of it is left to
// arrive later as typing.
const answerRest = 200 * time.Millisecond

// detectDark reports whether the terminal background is dark: from
// COLORFGBG when set, else by asking the terminal (background colour, then
// cursor position, which every terminal answers, so a terminal that ignores
// the first question still ends the wait at once). Unknown means dark. It
// also returns whatever else was typed during the wait. The terminal is
// asked whether it has synchronised output as well.
func detectDark(wait time.Duration) (dark bool, rest []byte) {
	if v := os.Getenv("COLORFGBG"); v != "" && colorFGBGKnown(v) {
		_, rest = askTerminal(wait, false)
		return darkFromColorFGBG(v), rest
	}
	reply, rest := askTerminal(wait, true)
	if reply == nil {
		return true, rest
	}
	return darkFromReply(reply), rest
}

// askTerminal asks the terminal for its background colour (with bg),
// whether it has synchronised output (mode 2026, noted in syncs), and the
// cursor position, which every terminal answers, so the wait ends at once
// in a terminal that ignores the rest. It returns the reply (nil when the
// terminal could not be asked) and whatever else was typed.
func askTerminal(wait time.Duration, bg bool) (reply, rest []byte) {
	in, out := int(os.Stdin.Fd()), int(os.Stdout.Fd())
	if runtime.GOOS == "windows" || os.Getenv("TERM") == "dumb" || !term.IsTerminal(in) || !term.IsTerminal(out) {
		return nil, nil
	}
	old, err := term.MakeRaw(in)
	if err != nil {
		return nil, nil
	}
	defer term.Restore(in, old)
	r, err := cancelreader.NewReader(os.Stdin)
	if err != nil {
		return nil, nil
	}
	defer r.Close()
	q := "\x1b[?2026$p\x1b[6n"
	if bg {
		q = "\x1b]11;?\x1b\\" + q
	}
	if _, err := os.Stdout.WriteString(q); err != nil {
		return nil, nil
	}
	// The reading stops by itself once the terminal has answered, so only a
	// wait that runs out needs the read cancelled.
	chunks := make(chan []byte, 64)
	go func() {
		defer close(chunks)
		var seen []byte
		b := make([]byte, 256)
		for {
			n, err := r.Read(b)
			if n > 0 {
				chunks <- bytes.Clone(b[:n])
				seen = append(seen, b[:n]...)
			}
			if err != nil || answered(seen) {
				return
			}
		}
	}()
	reply = readAnswer(chunks, wait, answerRest)
	r.Cancel()
	for c := range chunks { // what the last read got
		reply = append(reply, c...)
	}
	if m := syncReply.FindSubmatch(reply); m != nil {
		termMu.Lock()
		syncs = m[1][0] >= '1' && m[1][0] <= '3' // set, reset or always set: it has the mode
		termMu.Unlock()
	}
	rest, _ = keysOnly(reply)
	if reply == nil {
		reply = []byte{}
	}
	return reply, rest
}

// answered reports whether what the terminal sent holds its answer to the
// cursor question, with nothing after it cut short, or is more than an
// answer can be.
func answered(b []byte) bool {
	_, open := keysOnly(b)
	return cursorReply.Match(b) && !open || len(b) > 4096
}

// readAnswer gathers what the terminal sends until it has answered or wait
// runs out. An answer begun but not ended by then gets up to more to end.
func readAnswer(chunks <-chan []byte, wait, more time.Duration) []byte {
	var reply []byte
	t := time.NewTimer(wait)
	defer t.Stop()
	extended := false
	for {
		select {
		case c, ok := <-chunks:
			if !ok {
				return reply
			}
			reply = append(reply, c...)
			if answered(reply) {
				return reply
			}
		case <-t.C:
			if _, open := keysOnly(reply); open && !extended {
				extended = true
				t.Reset(more)
				continue
			}
			return reply
		}
	}
}

// keysOnly takes every escape sequence out of what was read while the
// terminal was asked, leaving what was typed. A sequence cut short at the
// end goes too, and open says there was one.
func keysOnly(b []byte) (typed []byte, open bool) {
	for i := 0; i < len(b); {
		if b[i] != 0x1b {
			typed = append(typed, b[i])
			i++
			continue
		}
		n, whole := escLen(b[i:])
		if !whole {
			return typed, true
		}
		i += n
	}
	return typed, false
}

// escLen is the length of the escape sequence b starts with, and whether b
// holds all of it. A CSI ends with its final byte, an OSC, DCS or APC
// string with BEL or ESC \, and ESC with any other key, sequences too, is
// alt and the key.
// A sequence broken by a byte that cannot be in it ends before that byte.
func escLen(b []byte) (int, bool) {
	if len(b) < 2 {
		return len(b), false
	}
	switch b[1] {
	case '[':
		for i := 2; i < len(b); i++ {
			switch c := b[i]; {
			case c >= 0x40 && c <= 0x7e:
				return i + 1, true
			case c < 0x20 || c > 0x3f:
				return i, true
			}
		}
		return len(b), false
	case ']', 'P', '_':
		for i := 2; i < len(b); i++ {
			switch c := b[i]; {
			case c == 0x07:
				return i + 1, true
			case c == 0x1b && i+1 == len(b):
				return len(b), false
			case c == 0x1b && b[i+1] == '\\':
				return i + 2, true
			case c < 0x20 || c == 0x7f:
				return i, true
			}
		}
		return len(b), false
	case 'O':
		if len(b) < 3 {
			return len(b), false
		}
		return 3, true
	case 0x1b:
		n, whole := escLen(b[1:]) // a sequence with alt
		return 1 + n, whole
	}
	_, n := utf8.DecodeRune(b[1:])
	return 1 + n, true
}

// COLORFGBG is "foreground;background" in ANSI colour numbers; an unknown
// or missing value means dark.
func colorFGBGKnown(v string) bool {
	f := strings.Split(v, ";")
	_, err := strconv.Atoi(f[len(f)-1])
	return err == nil
}

func darkFromColorFGBG(v string) bool {
	f := strings.Split(v, ";")
	n, err := strconv.Atoi(f[len(f)-1])
	return err != nil || n < 7 || n == 8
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
