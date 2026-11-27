package tools

import (
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

// cutFile is the file a cut output names, and what it holds.
func cutFile(t *testing.T, content string) string {
	t.Helper()
	m := regexp.MustCompile(`\[output cut; the whole output is in (\S+)\]`).FindStringSubmatch(content)
	if m == nil {
		t.Fatalf("no file is named:\n%s", content)
	}
	b, err := os.ReadFile(m[1])
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A long failure is cut in the result and kept whole in a file it names,
// with the user's secrets hidden in it too.
func TestLongFailuresAreKeptWhole(t *testing.T) {
	env := newEnv(t)
	env.Secrets = NewSecrets()
	env.Secrets.Keep("password: Hunter2!x")
	check := `i=0; while [ $i -lt 2000 ]; do echo "line $i of the failure Hunter2!x"; i=$((i+1)); done; exit 1`
	env.Checks = []string{check}
	r := run(t, env, Verify{}, nil)
	if !r.IsError || len(r.Content) > 9000 {
		t.Fatalf("verify: %d characters", len(r.Content))
	}
	whole := cutFile(t, r.Content)
	if !strings.Contains(whole, "line 0 of") || !strings.Contains(whole, "line 1999 of") || strings.Contains(whole, "Hunter2!x") {
		t.Fatalf("verify's file holds %d characters, the secret hidden: %v", len(whole), !strings.Contains(whole, "Hunter2!x"))
	}

	r = run(t, env, TryChecks{}, map[string]any{"checks": []any{check}})
	if len(r.Content) > 4000 {
		t.Fatalf("try_checks: %d characters", len(r.Content))
	}
	whole = cutFile(t, r.Content)
	if !strings.Contains(whole, "line 0 of") || !strings.Contains(whole, "line 1999 of") || strings.Contains(whole, "Hunter2!x") {
		t.Fatal("try_checks' file holds all of it, the secret hidden")
	}
	// A short failure is shown whole, with no file.
	if r := run(t, env, TryChecks{}, map[string]any{"checks": []any{"echo short; exit 2"}}); strings.Contains(r.Content, "output cut") || !strings.Contains(r.Content, "exit 2  echo short; exit 2") {
		t.Fatalf("short: %s", r.Content)
	}
}

// try_checks takes a time limit per check, and one that runs out says so
// and how to give it longer.
func TestTryChecksTimeout(t *testing.T) {
	env := newEnv(t)
	start := time.Now()
	r := run(t, env, TryChecks{}, map[string]any{"checks": []any{"sleep 30", "true"}, "timeout": 1})
	if time.Since(start) > 20*time.Second {
		t.Fatalf("the limit did not stop it: %s", time.Since(start))
	}
	for _, want := range []string{"stopped after " + Took(time.Second) + " (timeout)  sleep 30\n", "    run it again with a longer timeout, at most 600", "1 of 2 checks exited 0"} {
		if !strings.Contains(r.Content, want) {
			t.Fatalf("%q is not in:\n%s", want, r.Content)
		}
	}
	if strings.Contains(r.Content, "exit -1") {
		t.Fatalf("a timeout is named:\n%s", r.Content)
	}
	for in, want := range map[any]time.Duration{nil: 300 * time.Second, float64(0): time.Second, float64(9999): 600 * time.Second, "45": 45 * time.Second} {
		if got := tryTimeout(map[string]any{"timeout": in}); got != want {
			t.Fatalf("timeout %v: %s, want %s", in, got, want)
		}
	}
}

// verify's own limit is named the same way.
func TestVerifyTimeoutIsNamed(t *testing.T) {
	old := VerifyLimit
	VerifyLimit = time.Second
	defer func() { VerifyLimit = old }()
	env := newEnv(t)
	env.Checks = []string{"sleep 30"}
	r := run(t, env, Verify{}, nil)
	if !r.IsError || !strings.Contains(r.Content, "FAIL  sleep 30  (stopped after "+Took(time.Second)+": timeout)") {
		t.Fatalf("%s", r.Content)
	}
}
