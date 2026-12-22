package tools

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

// tookTexts are the ways Took writes a check that ran a few seconds at
// most, so a test can tell a time it wrote from anything else.
func tookTexts() map[string]bool {
	out := map[string]bool{}
	for d := time.Duration(0); d <= 20*time.Second; d += 10 * time.Millisecond {
		out[Took(d)] = true
	}
	return out
}

// The screen reads verify's result by the prefix of each line: "PASS  "
// for a check that passed, "FAIL  " for one that failed with its output
// under it, and "STOPPED  " for one stopped with the call. Each ends with
// its time in brackets, as Took writes it.
func TestVerifyLinePrefixes(t *testing.T) {
	times := tookTexts()
	env := newEnv(t)
	env.Checks = []string{"echo fine", "echo broken; exit 1"}
	r := run(t, env, Verify{}, nil)
	pass := regexp.MustCompile(`(?m)^PASS  echo fine  \(([^)]*)\) · fine$`).FindStringSubmatch(r.Content)
	fail := regexp.MustCompile(`(?m)^FAIL  echo broken; exit 1  \(([^)]*)\)\nbroken\n\n`).FindStringSubmatch(r.Content)
	if pass == nil || fail == nil {
		t.Fatalf("pass and fail lines:\n%s", r.Content)
	}
	if !times[pass[1]] || !times[fail[1]] {
		t.Fatalf("times %q and %q are not as Took writes them", pass[1], fail[1])
	}

	old := VerifyGrace
	VerifyGrace = 2 * time.Second // the first check ends within it, on a slow machine too
	defer func() { VerifyGrace = old }()
	wrote := make(chan struct{})
	close(wrote)
	env.Checks = []string{"true"}
	env.UserSignal = func() <-chan struct{} { return wrote }
	r = run(t, env, Verify{}, map[string]any{"checks": []any{"sleep 30"}})
	stopped := regexp.MustCompile(`(?m)^STOPPED  sleep 30  \(([^)]*)\)$`).FindStringSubmatch(r.Content)
	if stopped == nil || !times[stopped[1]] {
		t.Fatalf("stopped line:\n%s", r.Content)
	}
	for _, l := range strings.Split(r.Content, "\n") {
		if strings.HasPrefix(l, "PASS") && !strings.HasPrefix(l, "PASS  ") {
			t.Fatalf("a pass line without its two spaces: %q", l)
		}
	}
}

// A check that runs out of time fails with when it was stopped in place
// of its time: "FAIL  <check>  (stopped after <limit>: timeout)".
func TestVerifyTimeoutLine(t *testing.T) {
	old := VerifyLimit
	VerifyLimit = 200 * time.Millisecond
	t.Cleanup(func() { VerifyLimit = old })
	env := newEnv(t)
	r := run(t, env, Verify{}, map[string]any{"checks": []any{"sleep 30"}})
	line := regexp.MustCompile(`(?m)^FAIL  sleep 30  \(stopped after ([^)]*): timeout\)$`).FindStringSubmatch(r.Content)
	if line == nil || !r.IsError {
		t.Fatalf("timeout line:\n%s", r.Content)
	}
	if line[1] != Took(VerifyLimit) {
		t.Fatalf("limit %q, want %q", line[1], Took(VerifyLimit))
	}
}
