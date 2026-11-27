package tools

import (
	"fmt"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeClock moves only when the test moves it, and runs what falls due as
// it moves.
type fakeClock struct {
	t      time.Time
	timers []*fakeTimer
}

type fakeTimer struct {
	at   time.Time
	fn   func()
	done bool // run or stopped
}

func (t *fakeTimer) Stop() bool {
	was := !t.done
	t.done = true
	return was
}

func (c *fakeClock) Now() time.Time { return c.t }

func (c *fakeClock) AfterFunc(d time.Duration, fn func()) feedTimer {
	t := &fakeTimer{at: c.t.Add(d), fn: fn}
	c.timers = append(c.timers, t)
	return t
}

// advance moves the clock on by d and runs each timer that falls due.
func (c *fakeClock) advance(d time.Duration) {
	c.t = c.t.Add(d)
	for {
		var due *fakeTimer
		for _, t := range c.timers {
			if !t.done && !t.at.After(c.t) {
				due = t
				break
			}
		}
		if due == nil {
			return
		}
		due.done = true
		due.fn()
	}
}

// A command printing 30 lines over 3 seconds: every line can be shown, and
// the last one shown is the last one printed.
func TestProgressLinesAtTheirPace(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1000, 0)}
	var got []string
	f := newLineFeed(func(l string) { got = append(got, l) }, nil, clock)
	out := f.stream()
	for i := 1; i <= 30; i++ {
		fmt.Fprintf(out, "line %d\n", i)
		clock.advance(100 * time.Millisecond)
	}
	f.flush()
	if len(got) == 0 || len(got) > 30 {
		t.Fatalf("%d progress lines", len(got))
	}
	if got[len(got)-1] != "line 30" {
		t.Fatalf("the last line shown: %q", got[len(got)-1])
	}
}

// Lines that come faster than ten a second are dropped, but never the last.
func TestProgressLinesAreThrottled(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1000, 0)}
	var got []string
	f := newLineFeed(func(l string) { got = append(got, l) }, nil, clock)
	out := f.stream()
	for i := 1; i <= 1000; i++ {
		fmt.Fprintf(out, "line %d\n", i)
		clock.advance(time.Millisecond) // a second in all
	}
	f.flush()
	if len(got) > 12 {
		t.Fatalf("at most about ten a second: %d", len(got))
	}
	if got[0] != "line 1" || got[len(got)-1] != "line 1000" {
		t.Fatalf("first and last: %q", got)
	}
}

// A line comes whole, as a terminal leaves it: across writes, a progress
// bar redrawn with \r as its last state, blank lines left out; stdout and
// stderr keep their own unfinished lines; what is left at the end is given.
func TestProgressLinesAreWhole(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1000, 0)}
	var got []string
	f := newLineFeed(func(l string) { got = append(got, l); clock.t = clock.t.Add(time.Second) }, nil, clock)
	out, errs := f.stream(), f.stream()
	fmt.Fprint(out, "comp")
	fmt.Fprint(errs, "warn")
	fmt.Fprint(out, "iling\n\n   \n")
	fmt.Fprint(errs, "ing: old\r\n")
	fmt.Fprint(out, "10%\r50%\r100%\n")
	fmt.Fprint(out, "done")
	f.flush()
	want := []string{"compiling", "warning: old", "100%", "done"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("lines: %q, want %q", got, want)
	}
}

// A very long line is shown cut, and the output is never held up by it.
func TestProgressLongLine(t *testing.T) {
	var got []string
	f := newLineFeed(func(l string) { got = append(got, l) }, nil, realClock{})
	out := f.stream()
	long := strings.Repeat("x", 100000)
	if n, err := fmt.Fprint(out, long+"\n"); err != nil || n != len(long)+1 {
		t.Fatalf("write: %d %v", n, err)
	}
	f.flush()
	if len(got) != 1 || len(got[0]) > feedShownMax+len("…") {
		t.Fatalf("one line, cut: %d lines, %d bytes", len(got), len(got[0]))
	}
}

// The shell tool gives the latest lines of a running command, with a kept
// password shown by its name.
func TestShellProgress(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	env := newEnv(t)
	env.Secrets = NewSecrets()
	env.Secrets.Keep("password: Hunter2!x")
	var mu sync.Mutex
	var got []string
	env.Progress = func(l string) { mu.Lock(); got = append(got, l); mu.Unlock() }
	r := run(t, env, RunShell{}, map[string]any{"command": "echo one; echo 'pw Hunter2!x' >&2; echo three"})
	if r.IsError {
		t.Fatalf("run: %+v", r)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) == 0 || len(got) > 3 {
		t.Fatalf("progress: %q", got)
	}
	all := strings.Join(got, "\n")
	if strings.Contains(all, "Hunter2!x") {
		t.Fatalf("a kept password shows: %q", got)
	}
	if last := got[len(got)-1]; last != "three" && last != "pw $"+SecretPrefix+"1" {
		t.Fatalf("the last line shown is one printed last: %q", got)
	}
}

// A command run without a screen to show it gives no progress, and works
// as before.
func TestShellWithoutProgress(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	env := newEnv(t)
	r := run(t, env, RunShell{}, map[string]any{"command": "echo hi"})
	if r.IsError || !strings.Contains(r.Content, "stdout:\nhi") {
		t.Fatalf("run: %+v", r)
	}
}
