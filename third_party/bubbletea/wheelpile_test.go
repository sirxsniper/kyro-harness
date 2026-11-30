package tea

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

// A trackpad swipe sends hundreds of wheel reports. While the program is
// busy they pile up and are read 256 bytes at a time, so reads cut reports
// in two; a cut report must never reach the program as keys.

const wheelDown = "\x1b[<65;54;25M"

// chunked hands out at most n bytes a read, as a busy reader would see a
// pile of wheel reports.
type chunked struct {
	data []byte
	n    int
}

func (c *chunked) Read(p []byte) (int, error) {
	if len(c.data) == 0 {
		return 0, io.EOF
	}
	k := min(c.n, len(c.data), len(p))
	copy(p, c.data[:k])
	c.data = c.data[k:]
	return k, nil
}

// fed hands out one piece a read, as the pieces come; a read waits for the
// next piece, and once the pieces end it reports the end of the input.
type fed chan string

func (f fed) Read(p []byte) (int, error) {
	s, ok := <-f
	if !ok {
		return 0, io.EOF
	}
	return copy(p, s), nil
}

// readAll runs the reader on r until it ends and returns what it sent.
func readAll(t *testing.T, r io.Reader) []Msg {
	t.Helper()
	msgs := make(chan Msg, 4096)
	if err := readAnsiInputs(context.Background(), msgs, r); err != nil && !strings.Contains(err.Error(), "EOF") {
		t.Fatalf("reader: %v", err)
	}
	close(msgs)
	var out []Msg
	for m := range msgs {
		out = append(out, m)
	}
	return out
}

// feedAll hands the reader the pieces one read each, the next piece after
// pause, and returns what it sent.
func feedAll(t *testing.T, pause time.Duration, pieces ...string) []Msg {
	t.Helper()
	f := make(fed)
	go func() {
		for i, p := range pieces {
			if i > 0 && pause > 0 {
				time.Sleep(pause)
			}
			f <- p
		}
		close(f)
	}()
	return readAll(t, f)
}

// keysIn lists the key messages among msgs.
func keysIn(msgs []Msg) []string {
	var keys []string
	for _, m := range msgs {
		if k, ok := m.(KeyMsg); ok {
			keys = append(keys, fmt.Sprintf("%q", k.String()))
		}
	}
	return keys
}

func checkWheels(t *testing.T, name string, msgs []Msg, want int) {
	t.Helper()
	var n int
	for _, m := range msgs {
		if mm, ok := m.(MouseMsg); ok {
			if mm.Button != MouseButtonWheelDown || mm.X != 53 || mm.Y != 24 {
				t.Errorf("%s: a report read wrong: %+v", name, mm)
			}
			n++
		}
	}
	if keys := keysIn(msgs); n != want || len(keys) > 0 {
		t.Errorf("%s: %d wheel reports of %d, %d keys: %s", name, n, want, len(keys), strings.Join(keys[:min(len(keys), 12)], " "))
	}
}

func TestWheelPile(t *testing.T) {
	pile := strings.Repeat(wheelDown, 200)
	for _, n := range []int{1 << 20, 256, 7, 1} {
		msgs := readAll(t, &chunked{data: []byte(pile), n: n})
		checkWheels(t, fmt.Sprintf("%d-byte reads", n), msgs, 200)
	}
}

func TestWheelReportSplitAcrossReads(t *testing.T) {
	for k := 1; k < len(wheelDown); k++ {
		for _, pause := range []time.Duration{0, seqWait / 4} {
			msgs := feedAll(t, pause, wheelDown[:k], wheelDown[k:])
			checkWheels(t, fmt.Sprintf("split at %d, pause %v", k, pause), msgs, 1)
		}
	}
	// Reports before and after the cut ones read as they are.
	full := wheelDown + wheelDown + wheelDown
	for k := 1; k < len(full); k++ {
		msgs := feedAll(t, 0, full[:k], full[k:])
		checkWheels(t, fmt.Sprintf("three reports split at %d", k), msgs, 3)
	}
}

// Every other sequence a terminal sends is joined the same way.
func TestSequencesSplitAcrossReads(t *testing.T) {
	cases := []struct {
		name, seq string
		check     func([]Msg) bool
	}{
		{"cursor position", "\x1b[12;40R", func(m []Msg) bool {
			_, ok := m[0].(unknownCSISequenceMsg)
			return len(m) == 1 && ok
		}},
		{"focus", "\x1b[I", func(m []Msg) bool {
			_, ok := m[0].(FocusMsg)
			return len(m) == 1 && ok
		}},
		{"blur", "\x1b[O", func(m []Msg) bool {
			_, ok := m[0].(BlurMsg)
			return len(m) == 1 && ok
		}},
		{"background colour, BEL", "\x1b]11;rgb:1d1d/1d1d/1d1d\a", func(m []Msg) bool {
			_, ok := m[0].(unknownStringSequenceMsg)
			return len(m) == 1 && ok
		}},
		{"background colour, ESC \\", "\x1b]11;rgb:1d1d/1d1d/1d1d\x1b\\", func(m []Msg) bool {
			_, ok := m[0].(unknownStringSequenceMsg)
			return len(m) == 1 && ok
		}},
		{"SS3 up", "\x1bOA", func(m []Msg) bool {
			k, ok := m[0].(KeyMsg)
			return len(m) == 1 && ok && k.Type == KeyUp && !k.Alt
		}},
		{"CSI up", "\x1b[A", func(m []Msg) bool {
			k, ok := m[0].(KeyMsg)
			return len(m) == 1 && ok && k.Type == KeyUp && !k.Alt
		}},
		{"shift+enter", "\x1b[13;2u", func(m []Msg) bool {
			k, ok := m[0].(KeyMsg)
			return len(m) == 1 && ok && k.String() == "alt+enter"
		}},
		{"paste", "\x1b[200~fix the [<65;54;25M test\x1b[201~", func(m []Msg) bool {
			k, ok := m[0].(KeyMsg)
			return len(m) == 1 && ok && k.Paste && string(k.Runes) == "fix the [<65;54;25M test"
		}},
		{"alt+x", "\x1bx", func(m []Msg) bool {
			k, ok := m[0].(KeyMsg)
			return len(m) == 1 && ok && k.String() == "alt+x"
		}},
		{"a character in three bytes", "€", func(m []Msg) bool {
			k, ok := m[0].(KeyMsg)
			return len(m) == 1 && ok && string(k.Runes) == "€"
		}},
	}
	for _, c := range cases {
		if msgs := feedAll(t, 0, c.seq); len(msgs) == 0 || !c.check(msgs) {
			t.Errorf("%s whole: %#v", c.name, msgs)
		}
		for k := 1; k < len(c.seq); k++ {
			for _, pause := range []time.Duration{0, seqWait / 4} {
				if msgs := feedAll(t, pause, c.seq[:k], c.seq[k:]); len(msgs) == 0 || !c.check(msgs) {
					t.Errorf("%s split at %d, pause %v: %#v", c.name, k, pause, msgs)
				}
			}
		}
		// Among a pile of wheel reports, cut by 256-byte and 7-byte reads.
		if c.name == "paste" || c.name == "alt+x" {
			continue // typed or pasted text, never part of a pile
		}
		pile := strings.Repeat(wheelDown, 20) + c.seq + strings.Repeat(wheelDown, 20)
		for _, n := range []int{256, 7, 1} {
			msgs := readAll(t, &chunked{data: []byte(pile), n: n})
			var rest []Msg
			wheels := 0
			for _, m := range msgs {
				if _, ok := m.(MouseMsg); ok {
					wheels++
				} else {
					rest = append(rest, m)
				}
			}
			if wheels != 40 || len(rest) == 0 || !c.check(rest) {
				t.Errorf("%s in a pile, %d-byte reads: %d wheel reports, %#v", c.name, n, wheels, rest)
			}
		}
	}
}

// A lone ESC is the Esc key: it waits seqWait for a sequence to follow,
// then comes on its own as soon as the wait runs out. The wait starts once
// the ESC is read, after start, so the Esc never comes before seqWait.
func TestLoneEscStillEsc(t *testing.T) {
	f := make(fed)
	msgs := make(chan Msg, 16)
	go func() { _ = readAnsiInputs(context.Background(), msgs, f) }()
	defer close(f)
	start := time.Now()
	f <- "\x1b"
	select {
	case m := <-msgs:
		k, ok := m.(KeyMsg)
		if !ok || k.Type != KeyEscape || k.Alt {
			t.Fatalf("a lone ESC: %#v", m)
		}
		switch waited := time.Since(start); {
		case waited < seqWait:
			t.Errorf("Esc came after %v, before the %v wait ran out", waited, seqWait)
		case waited > seqWait+100*time.Millisecond:
			t.Errorf("Esc took %v, well past the %v wait", waited, seqWait)
		}
	case <-time.After(seqWait + 2*time.Second):
		t.Fatal("the Esc never came")
	}
	// A key typed after the wait is a key of its own, not alt and the key.
	f <- "x"
	if m := <-msgs; m.(KeyMsg).String() != "x" {
		t.Fatalf("x after Esc: %#v", m)
	}
	// A complete key is sent as it is.
	f <- "\x1b[A"
	if m := <-msgs; m.(KeyMsg).Type != KeyUp {
		t.Fatalf("up: %#v", m)
	}
	f <- "y"
	if m := <-msgs; m.(KeyMsg).String() != "y" {
		t.Fatalf("y: %#v", m)
	}
}

// When nothing follows the start of a sequence, what is there is read as
// it is once the wait runs out, as before.
func TestCutSequenceReadAfterWait(t *testing.T) {
	f := make(fed)
	msgs := make(chan Msg, 16)
	go func() { _ = readAnsiInputs(context.Background(), msgs, f) }()
	defer close(f)
	f <- "\x1b[<65;5"
	var got []string
	for len(got) < 2 {
		select {
		case m := <-msgs:
			got = append(got, m.(KeyMsg).String())
		case <-time.After(seqWait + 2*time.Second):
			t.Fatalf("nothing came: %q", got)
		}
	}
	if got[0] != "alt+[" || got[1] != "<65;5" {
		t.Fatalf("a cut report after the wait: %q", got)
	}
}

// The mouse report pattern matches only at the start of a report, never a
// later report after a broken one.
func TestMouseReportAnchored(t *testing.T) {
	b := []byte("\x1b[<65;5x" + wheelDown)
	w, msg := detectOneMsg(b, false)
	if _, mouse := msg.(MouseMsg); mouse || w != len("\x1b[<65;5x") {
		t.Fatalf("a broken report took the next one: %d %#v", w, msg)
	}
	w, msg = detectOneMsg(b[w:], false)
	if _, mouse := msg.(MouseMsg); !mouse || w != len(wheelDown) {
		t.Fatalf("the next report: %d %#v", w, msg)
	}
}

// A late answer from the terminal, read whole among typed keys, is not
// keys either.
func TestLateAnswersAreNotKeys(t *testing.T) {
	in := "a\x1b]11;rgb:1d1d/1d1d/1d1d\x1b\\b\x1b[12;40Rc\x1b]11;rgb:ffff/ffff/ffff\ad"
	msgs := readAll(t, &chunked{data: []byte(in), n: 1 << 20})
	if keys := keysIn(msgs); strings.Join(keys, " ") != `"a" "b" "c" "d"` {
		t.Fatalf("keys: %s", strings.Join(keys, " "))
	}
}

// msgName names a message for the order checks below.
func msgName(m Msg) string {
	switch m := m.(type) {
	case MouseMsg:
		if m.Button == MouseButtonWheelDown && m.X == 53 && m.Y == 24 {
			return "wheel"
		}
		return fmt.Sprintf("mouse%+v", m)
	case FocusMsg:
		return "focus"
	case BlurMsg:
		return "blur"
	case unknownCSISequenceMsg:
		return "csi"
	case unknownStringSequenceMsg:
		return "osc"
	case KeyMsg:
		if m.Paste {
			return fmt.Sprintf("paste %q", string(m.Runes))
		}
		return fmt.Sprintf("key %q", m.String())
	}
	return fmt.Sprintf("%#v", m)
}

func msgNames(msgs []Msg) string {
	names := make([]string, len(msgs))
	for i, m := range msgs {
		names[i] = msgName(m)
	}
	return strings.Join(names, ", ")
}

// The sequences a terminal may send just after the Esc key, and what each
// reads as.
var afterEsc = []struct{ seq, want string }{
	{wheelDown, "wheel"},
	{"\x1b[O", "blur"},
	{"\x1b[I", "focus"},
	{"\x1b[12;40R", "csi"},
	{"\x1b]11;rgb:1d1d/1d1d/1d1d\a", "osc"},
	{"\x1b[200~line one\rline two\x1b[201~", `paste "line one\rline two"`},
}

// Esc pressed while the trackpad still scrolls (momentum keeps sending
// wheel reports for a while), or just before a focus report or a paste,
// is the Esc key, and the sequence after it reads as itself.
func TestEscBeforeSequence(t *testing.T) {
	for _, c := range afterEsc {
		want := `key "esc", ` + c.want
		for _, pause := range []time.Duration{0, 5 * time.Millisecond, 10 * time.Millisecond, 30 * time.Millisecond} {
			if got := msgNames(feedAll(t, pause, "\x1b", c.seq)); got != want {
				t.Errorf("Esc, then %q %v later: %s", c.seq, pause, got)
			}
		}
		// In the same read.
		if got := msgNames(feedAll(t, 0, "\x1b"+c.seq)); got != want {
			t.Errorf("Esc and %q in one read: %s", c.seq, got)
		}
		// Cut anywhere after the Esc.
		both := "\x1b" + c.seq
		for k := 2; k < len(both); k++ {
			if got := msgNames(feedAll(t, 0, both[:k], both[k:])); got != want {
				t.Errorf("Esc and %q split at %d: %s", c.seq, k, got)
			}
		}
	}
	// Alt and a key sent as ESC ESC and the key's sequence stay alt keys,
	// and ESC ESC on its own is still alt+esc.
	for in, want := range map[string]string{
		"\x1b\x1b[A": `key "alt+up"`,
		"\x1b\x1bOA": `key "alt+up"`,
		"\x1b\x1b":   `key "alt+esc"`,
		"\x1b\x1bx":  `key "alt+esc", key "x"`,
	} {
		if got := msgNames(feedAll(t, 0, in)); got != want {
			t.Errorf("%q: %s", in, got)
		}
	}
}

// Esc inside a pile of wheel reports, whatever size the reads cut it into.
func TestEscInsideWheelPile(t *testing.T) {
	wheels := strings.TrimSuffix(strings.Repeat("wheel, ", 10), ", ")
	for _, c := range afterEsc {
		if strings.HasPrefix(c.want, "paste") {
			continue // never part of a pile
		}
		pile := strings.Repeat(wheelDown, 10) + "\x1b" + c.seq + strings.Repeat(wheelDown, 10)
		want := wheels + `, key "esc", ` + c.want + ", " + wheels
		for n := 1; n <= len(pile); n++ {
			if got := msgNames(readAll(t, &chunked{data: []byte(pile), n: n})); got != want {
				t.Errorf("Esc and %q in a pile, %d-byte reads: %s", c.seq, n, got)
			}
		}
	}
}

// A rest that comes after the wait reads as the two parts would each on
// their own: the start as it is (Esc, or alt+[ or alt+] and letters), the
// rest as letters. Kyro's input box takes those pieces from there, and its
// tests build them the same way.
func TestLateRestReadAsTwoParts(t *testing.T) {
	seqs := []string{
		wheelDown,
		wheelDown + wheelDown + wheelDown,
		"\x1b[<0;10;5m",
		"\x1b[12;40R",
		"\x1b[I",
		"\x1b[O",
		"\x1b]11;rgb:1d1d/1d1d/1d1d\a",
		"\x1b]11;rgb:1d1d/1d1d/1d1d\x1b\\",
	}
	type cut struct {
		seq       string
		k         int
		got, want string
	}
	var cuts []*cut
	var wg sync.WaitGroup
	for _, seq := range seqs {
		for k := 1; k < len(seq); k++ {
			c := &cut{seq: seq, k: k}
			c.want = msgNames(append(readAll(t, &chunked{data: []byte(seq[:k]), n: 1 << 20}), readAll(t, &chunked{data: []byte(seq[k:]), n: 1 << 20})...))
			cuts = append(cuts, c)
			// All at once, as each mostly waits. The rest comes well past
			// the wait, so a busy machine still reads the start first.
			wg.Add(1)
			go func() {
				defer wg.Done()
				f := make(fed)
				go func() {
					f <- c.seq[:c.k]
					time.Sleep(seqWait + 150*time.Millisecond)
					f <- c.seq[c.k:]
					close(f)
				}()
				msgs := make(chan Msg, 64)
				_ = readAnsiInputs(context.Background(), msgs, f)
				close(msgs)
				var got []Msg
				for m := range msgs {
					got = append(got, m)
				}
				c.got = msgNames(got)
			}()
		}
	}
	wg.Wait()
	for _, c := range cuts {
		if c.got != c.want {
			t.Errorf("%q cut at %d, the rest after the wait: %s, want %s", c.seq, c.k, c.got, c.want)
		}
	}
}
