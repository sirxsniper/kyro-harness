package tools

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// A port named by number where $KYRO_PORT belongs is one of the ports
// Kyro hands its agents, or one a check starts its own server on; the
// agent's own port is its to name in its own checks, never in those every
// agent runs, and another program's port it only reaches is left be.
func TestFixedPortsInChecks(t *testing.T) {
	env := newEnv(t)
	env.Port = 8457
	checks := []string{
		"php -S 127.0.0.1:8121 -t . & sleep 1; curl -s http://127.0.0.1:8121/index.php",
		"curl -s localhost:8457/api.php",
		"curl -s localhost:3000/health",
		"PORT=18131 node server.js & sleep 1; curl -s localhost:18131/",
		"curl -s localhost:$KYRO_PORT/",
	}
	if got := fmt.Sprint(fixedPorts(env, checks, false)); got != "[8121 18131]" {
		t.Errorf("its own checks: %s", got)
	}
	if got := fmt.Sprint(fixedPorts(env, checks, true)); got != "[8121 8457 18131]" {
		t.Errorf("checks every agent runs: %s", got)
	}
}

// A port written as a number in a script a check runs is the check's as
// much as one in its own words.
func TestFixedPortsInCheckScripts(t *testing.T) {
	env := newEnv(t)
	env.Port = 8457
	run(t, env, WriteFile{}, map[string]any{"file_path": ".kyro/checks/valid_vote.sh", "content": "PORT=18131\nphp -S 127.0.0.1:$PORT -t . &\nsleep 1\ncurl -fsS -d choice=a http://127.0.0.1:$PORT/vote.php\n"})
	run(t, env, WriteFile{}, map[string]any{"file_path": ".kyro/checks/own_port.sh", "content": "php -S 127.0.0.1:$KYRO_PORT -t . &\nsleep 1\ncurl -fsS localhost:$KYRO_PORT/\n"})
	run(t, env, WriteFile{}, map[string]any{"file_path": "server.py", "content": "import http.server\nprint('serves on PORT')\n"})
	if got := fmt.Sprint(fixedPorts(env, []string{"sh .kyro/checks/valid_vote.sh", "bash .kyro/checks/own_port.sh", "python server.py --selftest"}, true)); got != "[18131]" {
		t.Errorf("ports in the scripts: %s", got)
	}
	if msg := fixedPortRefusal(env, []string{"sh .kyro/checks/valid_vote.sh"}, "call agree again"); !strings.HasPrefix(msg, "Nothing was recorded: port 18131 is written as a number") {
		t.Errorf("refusal: %q", msg)
	}
}

// verify and try_checks say which ports their checks write as a number,
// and run them all the same.
func TestVerifyNamesFixedPorts(t *testing.T) {
	env := newEnv(t)
	env.Port = 8457
	run(t, env, WriteFile{}, map[string]any{"file_path": "app.sh", "content": "echo 42\n"})
	want := "Port 8121 is written as a number in the checks: write $KYRO_PORT (8457) in its place. Kyro gives each agent a free port of its own as $KYRO_PORT and hands ports 8100-8999 to its agents, so a fixed one may be another agent's server.\n"
	r := run(t, env, Verify{}, map[string]any{"checks": []any{"sh app.sh | grep -q 42 || curl -fsS localhost:8121/"}})
	if r.IsError || !strings.Contains(r.Content, want) {
		t.Fatalf("verify: %+v", r)
	}
	r = run(t, env, TryChecks{}, map[string]any{"checks": []any{"sh app.sh | grep -q 42 || curl -fsS localhost:8121/"}})
	if r.IsError || !strings.Contains(r.Content, strings.TrimSpace(want)) {
		t.Fatalf("try_checks: %+v", r)
	}
	run(t, env, WriteFile{}, map[string]any{"file_path": "app.sh", "content": "echo 42\necho 43\n"})
	if r := run(t, env, Verify{}, map[string]any{"checks": []any{"sh app.sh | grep -q 43 || curl -fsS localhost:8457/"}}); r.IsError || strings.Contains(r.Content, "written as a number") {
		t.Fatalf("its own port: %+v", r)
	}
}

// A goal's criteria and a workflow's new checks, which every agent of the
// work runs with a port of its own, are not taken with a port written as
// a number.
func TestCriteriaWithFixedPortsAreRefused(t *testing.T) {
	env, _ := goalEnv(t)
	env.Ask = nil
	env.Port = 8457
	r := run(t, env, WorkflowTool{}, map[string]any{"action": "agree", "criteria": crit(
		"php -S 127.0.0.1:8121 -t . & sleep 1; curl -fsS http://127.0.0.1:8121/ | grep -q Poll", "the poll shows")})
	if !r.IsError || r.Content != "Nothing was recorded: port 8121 is written as a number in these checks: write $KYRO_PORT in its place, and call agree again. Every agent of the work runs them with a free port of its own as $KYRO_PORT, and Kyro hands ports 8100-8999 to its agents, so a fixed one may be another agent's server." || env.State.GoalActive() {
		t.Fatalf("agree: %+v", r)
	}
	r = run(t, env, WorkflowTool{}, map[string]any{"action": "agree", "criteria": crit(
		"php -S 127.0.0.1:$KYRO_PORT -t . & sleep 1; curl -fsS http://127.0.0.1:$KYRO_PORT/ | grep -q Poll", "the poll shows")})
	if r.IsError || !env.State.GoalActive() {
		t.Fatalf("agree with $KYRO_PORT: %+v", r)
	}

	env = activeGoal(t, "go test ./...", "the tests pass")
	env.Ask = func(ctx context.Context, q Question) (string, error) { return "Change them", nil }
	startFrom(t, env, "tags.md", "# Tags\n## Checks\n- `go test ./...`: the tests pass\n", nil)
	r = run(t, env, WorkflowTool{}, map[string]any{"action": "checks", "checks": []any{"go test ./...", "curl -fsS localhost:8457/tags | grep -q go"}, "reason": "the page is not checked"})
	if !r.IsError || !strings.HasPrefix(r.Content, "Nothing was recorded: port 8457 is written as a number in these checks: write $KYRO_PORT in its place, and give the list again.") {
		t.Fatalf("checks: %+v", r)
	}
}

// try_checks gives its checks the agent's port as $KYRO_PORT, as verify
// does.
func TestTryChecksGetKyroPort(t *testing.T) {
	env := newEnv(t)
	env.Port = 8457
	r := run(t, env, TryChecks{}, map[string]any{"checks": []any{`sh -c 'test "$KYRO_PORT" = 8457'`}})
	if r.IsError || !strings.Contains(r.Content, "1 of 1 check exited 0") {
		t.Fatalf("try_checks: %+v", r)
	}
}
