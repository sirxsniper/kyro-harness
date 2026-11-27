package tools

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

// A line held back by the limit is shown once the tenth of a second is up,
// not only when the command ends: a command that prints two lines close
// together and then works quietly shows the second while it works.
func TestProgressHeldLineShowsWhenQuiet(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1000, 0)}
	var got []string
	f := newLineFeed(func(l string) { got = append(got, l) }, nil, clock)
	out := f.stream()
	fmt.Fprint(out, "=== RUN   TestA\n")
	clock.advance(30 * time.Millisecond)
	fmt.Fprint(out, "=== RUN   TestB\n")
	if strings.Join(got, "|") != "=== RUN   TestA" {
		t.Fatalf("the second line waits for the limit: %q", got)
	}
	clock.advance(69 * time.Millisecond)
	if len(got) != 1 {
		t.Fatalf("shown before the tenth of a second is up: %q", got)
	}
	clock.advance(time.Millisecond)
	if strings.Join(got, "|") != "=== RUN   TestA|=== RUN   TestB" {
		t.Fatalf("lines shown while the command is quiet: %q", got)
	}
	clock.advance(40 * time.Second)
	f.flush()
	if len(got) != 2 {
		t.Fatalf("a line shown twice: %q", got)
	}
}

// Of the lines held back, only the latest is shown when the limit lets one
// through, and the limit then counts from it.
func TestProgressHeldLineIsTheLatest(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1000, 0)}
	var got []string
	f := newLineFeed(func(l string) { got = append(got, l) }, nil, clock)
	out := f.stream()
	fmt.Fprint(out, "one\n")
	clock.advance(10 * time.Millisecond)
	fmt.Fprint(out, "two\nthree\n")
	clock.advance(90 * time.Millisecond) // the held line is due
	fmt.Fprint(out, "four\n")            // too soon after three
	if strings.Join(got, "|") != "one|three" {
		t.Fatalf("lines: %q", got)
	}
	clock.advance(100 * time.Millisecond)
	if strings.Join(got, "|") != "one|three|four" {
		t.Fatalf("lines: %q", got)
	}
}

// A timer that runs late, after a line was shown without it, waits again
// rather than show a second line within the tenth of a second.
func TestProgressLateTimerKeepsTheLimit(t *testing.T) {
	start := time.Unix(1000, 0)
	clock := &fakeClock{t: start}
	var got []string
	f := newLineFeed(func(l string) { got = append(got, l) }, nil, clock)
	out := f.stream()
	fmt.Fprint(out, "one\n")
	clock.advance(10 * time.Millisecond)
	fmt.Fprint(out, "two\n") // held, its timer set
	// The timer is held up: the clock moves without running it, and the
	// next line is shown at once.
	clock.t = start.Add(150 * time.Millisecond)
	fmt.Fprint(out, "three\nfour\n")
	clock.advance(0) // the late timer runs now
	if strings.Join(got, "|") != "one|three" {
		t.Fatalf("lines: %q", got)
	}
	clock.advance(99 * time.Millisecond)
	if len(got) != 2 {
		t.Fatalf("shown within the tenth of a second: %q", got)
	}
	clock.advance(time.Millisecond)
	if strings.Join(got, "|") != "one|three|four" {
		t.Fatalf("lines: %q", got)
	}
}

// Once the command has ended, a line it held back is shown at once and
// nothing comes after: the timer set for it does nothing, and nor does
// output that arrives late.
func TestProgressNothingAfterTheEnd(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1000, 0)}
	var got []string
	f := newLineFeed(func(l string) { got = append(got, l) }, nil, clock)
	out := f.stream()
	fmt.Fprint(out, "building\n")
	clock.advance(time.Millisecond)
	fmt.Fprint(out, "linking\n")
	f.flush()
	if strings.Join(got, "|") != "building|linking" {
		t.Fatalf("lines at the end: %q", got)
	}
	clock.advance(time.Second)
	fmt.Fprint(out, "late\n")
	clock.advance(time.Second)
	if len(got) != 2 {
		t.Fatalf("a line after the end: %q", got)
	}
}

// With the real clock, the line held back shows while the command is still
// quiet.
func TestProgressHeldLineOnTheRealClock(t *testing.T) {
	var mu sync.Mutex
	var got []string
	f := newLineFeed(func(l string) { mu.Lock(); got = append(got, l); mu.Unlock() }, nil, realClock{})
	out := f.stream()
	fmt.Fprint(out, "compiling\nrunning the slow suite\n")
	for end := time.Now().Add(20 * time.Second); ; {
		mu.Lock()
		lines := strings.Join(got, "|")
		mu.Unlock()
		if lines == "compiling|running the slow suite" {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("lines while the command is quiet: %q", lines)
		}
		time.Sleep(10 * time.Millisecond)
	}
	f.flush()
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 2 {
		t.Fatalf("a line shown twice: %q", got)
	}
}
