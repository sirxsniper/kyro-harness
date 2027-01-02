package tools

import (
	"fmt"
	"strings"
	"sync"
	"testing"
)

// The review's S2: a program that shows a command's whole output gets all
// of it as it comes: every line, blank ones too, from stdout and stderr,
// with a kept password hidden, the unfinished last line at the end, and
// for a huge output the first part with a line that says the rest is left
// out.
func TestRawFeedPassesEverything(t *testing.T) {
	var mu sync.Mutex
	var got []string
	f := newRawFeed(func(s string) {
		mu.Lock()
		got = append(got, s)
		mu.Unlock()
	}, func(s string) string { return strings.ReplaceAll(s, "hunter2", "$KYRO_SECRET_1") })
	out, errs := f.stream(), f.stream()
	fmt.Fprint(out, "one\n\ntw")
	fmt.Fprint(errs, "warning: hunter2 is weak\n")
	fmt.Fprint(out, "o\r\nprogress 10%\rprogress 100%\nlast without a newline")
	f.flush()
	fmt.Fprint(out, "after the end\n")
	f.flush()
	all := strings.Join(got, "")
	want := "one\n\nwarning: $KYRO_SECRET_1 is weak\ntwo\nprogress 100%\nlast without a newline\n"
	if all != want {
		t.Fatalf("got %q\nwant %q", all, want)
	}

	got = nil
	f = newRawFeed(func(s string) { got = append(got, s) }, nil)
	w := f.stream()
	line := strings.Repeat("x", 1000) + "\n"
	for i := 0; i < 2*rawMax/len(line); i++ {
		w.Write([]byte(line))
	}
	f.flush()
	all = strings.Join(got, "")
	if len(all) > rawMax+len(rawCutLine) || !strings.HasSuffix(all, rawCutLine) || !strings.HasPrefix(all, line) {
		t.Fatalf("a huge output: %d bytes, ends %q", len(all), all[max(len(all)-100, 0):])
	}
	for _, piece := range got[:len(got)-1] {
		if len(piece) > rawBatch+len(line) {
			t.Fatalf("a piece of %d bytes", len(piece))
		}
	}
	var nilFeed *rawFeed
	nilFeed.flush() // does nothing
}
