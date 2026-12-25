package tools

import (
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"
)

// jobs wait with until returns the moment the job's output shows the text,
// long before its timeout, while the job goes on running.
func TestJobsWaitUntilOutput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	env := bgEnv(t)
	run(t, env, RunShell{}, map[string]any{"command": "echo starting; sleep 0.5; echo 'Listening on 3000'; sleep 30", "is_background": true})
	start := time.Now()
	r := run(t, env, JobsTool{}, map[string]any{"action": "wait", "id": float64(1), "until": "Listening on", "timeout": float64(20)})
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("waited %s", took)
	}
	if r.IsError || !strings.Contains(r.Content, "is ready: its output shows \"Listening on\". It is still running.") {
		t.Fatalf("wait: %+v", r)
	}
}

// jobs wait with url returns as soon as the local address answers.
func TestJobsWaitUntilURLAnswers(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }))
	defer srv.Close()
	env := bgEnv(t)
	run(t, env, RunShell{}, map[string]any{"command": "sleep 30", "is_background": true})
	start := time.Now()
	r := run(t, env, JobsTool{}, map[string]any{"action": "wait", "id": float64(1), "url": srv.URL, "timeout": float64(20)})
	if time.Since(start) > 5*time.Second || r.IsError || !strings.Contains(r.Content, srv.URL+" answers") {
		t.Fatalf("wait: %+v", r)
	}
	r = run(t, env, JobsTool{}, map[string]any{"action": "wait", "id": float64(1), "url": "http://example.com/"})
	if !r.IsError || !strings.Contains(r.Content, "url must be a local address") {
		t.Fatalf("a remote address: %+v", r)
	}
}

// A job that ends before its timeout ends the wait at once, until given or not.
func TestJobsWaitReturnsWhenTheJobEnds(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	env := bgEnv(t)
	run(t, env, RunShell{}, map[string]any{"command": "sleep 0.3; echo built", "is_background": true})
	start := time.Now()
	r := run(t, env, JobsTool{}, map[string]any{"action": "wait", "id": float64(1), "until": "never printed", "timeout": float64(60)})
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("waited %s for a job that ended", took)
	}
	if !strings.Contains(r.Content, "built") {
		t.Fatalf("wait: %+v", r)
	}
}

// A fixed sleep of 5 seconds or more while a job runs is refused with a
// pointer to jobs wait; a short sleep, a sleep with nothing running and a
// background sleep are not.
func TestSleepWhileAJobRunsPointsToJobsWait(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	env := bgEnv(t)
	if m := sleepWait(env, "sleep 60 && cat log"); m != "" {
		t.Fatalf("nothing runs yet: %q", m)
	}
	run(t, env, RunShell{}, map[string]any{"command": "sleep 30", "is_background": true})
	for _, c := range []string{"sleep 60", "sleep 30 && cat log", "sleep 1m; curl -s localhost:3000", "  sleep 10"} {
		r := run(t, env, RunShell{}, map[string]any{"command": c})
		if !r.IsError || !strings.Contains(r.Content, "Use the jobs tool (action wait, id 1) instead") {
			t.Fatalf("%q: %+v", c, r)
		}
	}
	for _, c := range []string{"sleep 2 && echo hi", "echo sleep 60", "python3 -c 'print(1)'"} {
		if m := sleepWait(env, c); m != "" {
			t.Fatalf("%q refused: %q", c, m)
		}
	}
	r := run(t, env, RunShell{}, map[string]any{"command": "sleep 20", "is_background": true})
	if r.IsError {
		t.Fatalf("a background sleep: %+v", r)
	}
}
