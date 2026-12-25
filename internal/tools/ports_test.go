package tools

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

// The ports a command names: those a server it starts listens on, and
// those it reaches. A port only written in text, or one a client of
// something else takes, is neither.
func TestPortsNamed(t *testing.T) {
	for _, c := range []struct {
		command string
		want    string // port:bind or port:reach, in order
	}{
		{"php -S localhost:8080 -t .", "8080:bind"},
		{"php -S0.0.0.0:8099 router.php > log 2>&1 &", "8099:bind"},
		{`C:/php/php.exe -S "127.0.0.1:8098"`, "8098:bind"},
		{"python3 -m http.server 8001 --bind 127.0.0.1", "8001:bind"},
		{"python -m http.server --bind 127.0.0.1 8002", "8002:bind"},
		{"python -m http.server", "8000:bind"},
		{"PORT=3000 npm start", "3000:bind"},
		{"env PORT=3001 node server.js", "3001:bind"},
		{"npx vite@5 --port 5174", "5174:bind"},
		{"npx vite --port=5175", "5175:bind"},
		{"gunicorn -b 127.0.0.1:8003 app:app", "8003:bind"},
		{"python manage.py runserver 127.0.0.1:8004", "8004:bind"},
		{"cd site && php -S localhost:8005 & sleep 1; curl -s http://localhost:8005/", "8005:bind"},
		{"curl -s http://localhost:8091/vote.php", "8091:reach"},
		{"curl -fsS 127.0.0.1:8092", "8092:reach"},
		{`python -c "import urllib.request as u; u.urlopen('http://localhost:8093/')"`, "8093:reach"},
		{`php -r 'echo file_get_contents("http://[::1]:8094/");'`, "8094:reach"},
		{"Invoke-WebRequest http://localhost:8095 -UseBasicParsing", "8095:reach"},
		{"grep -q localhost:8080 README.md", ""},
		{"grep -q http://localhost:8080 README.md && echo yes", ""},
		{"echo open http://localhost:8080", ""},
		{"mysql --port 3306 -h 127.0.0.1", ""},
		{"php -l app.php", ""},
		{"ssh -p 2222 host", ""},
		{"git commit -S -m x", ""},
		{"go test ./...", ""},
	} {
		var got []string
		for _, u := range portsNamed(c.command, false) {
			w := "reach"
			if u.bind {
				w = "bind"
			}
			got = append(got, fmt.Sprintf("%d:%s", u.port, w))
		}
		if strings.Join(got, " ") != c.want {
			t.Errorf("%s: %q, want %q", c.command, got, c.want)
		}
	}
	if got := portsNamed("http://localhost:8888/", true); len(got) != 1 || got[0].port != 8888 || got[0].bind {
		t.Errorf("an address: %+v", got)
	}
}

// A reserved port is never reached nor listened on, whatever runs it: the
// command is not run, and is told to take another port, its own free one.
func TestReservedPortsAreRefused(t *testing.T) {
	env, _ := shellEnv(t, 0)
	env.Reserved = config.Ports{{Lo: 8080, Hi: 8080}, {Lo: 8090, Hi: 8092}, {Lo: 8888, Hi: 8888}, {Lo: 18080, Hi: 18080}}
	env.Port = 8123
	want := func(what string, r Result, port int) {
		t.Helper()
		say := fmt.Sprintf("Not run: port %d is reserved in Kyro's settings (reserved_ports): leave it alone and use another port, such as $KYRO_PORT (8123).", port)
		if !r.IsError || !strings.Contains(r.Content, say) {
			t.Errorf("%s: %+v", what, r)
		}
	}
	marker := filepath.Join(env.Root, "ran")
	want("a probe", run(t, env, RunShell{}, map[string]any{"command": "touch ran; curl -s localhost:8091/"}), 8091)
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the refused command ran")
	}
	want("a server", run(t, env, RunShell{}, map[string]any{"command": "php -S localhost:8080 -t .", "is_background": true}), 8080)
	want("a check", run(t, env, Verify{}, map[string]any{"checks": []any{"curl -fsS http://localhost:8092/"}}), 8092)
	want("a try", run(t, env, TryChecks{}, map[string]any{"checks": []any{"curl -fsS http://127.0.0.1:18080/"}}), 18080)
	want("a picture", run(t, env, Screenshot{}, map[string]any{"url": "http://localhost:8888/"}), 8888)
	r := run(t, env, RunShell{}, map[string]any{"command": "sleep 3", "is_background": true})
	if r.IsError {
		t.Fatal(r.Content)
	}
	want("a wait", run(t, env, JobsTool{}, map[string]any{"action": "wait", "id": float64(1), "url": "http://localhost:8090/"}), 8090)
	if l := env.BG.List(); len(l) != 1 {
		t.Fatalf("only the sleep was started: %+v", l)
	}

	// Text that only names it is run.
	if r := run(t, env, RunShell{}, map[string]any{"command": "echo see http://localhost:8080 > notes.txt; grep -c localhost:8080 notes.txt"}); r.IsError || !strings.Contains(r.Content, "1") {
		t.Fatalf("text: %+v", r)
	}
}

// A server is not started on a port a program Kyro did not start listens
// on: that program is left alone, as the stop check says. One Kyro's own job
// holds is not refused, since the command may stop it first; when the
// command fails, it is told which job holds the port.
func TestServerPortHeld(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	other := l.Addr().(*net.TCPAddr).Port
	env, serve := shellEnv(t, FreePort(nil))
	env.Port = 8123
	r := run(t, env, RunShell{}, map[string]any{"command": fmt.Sprintf("php -S localhost:%d -t .", other), "is_background": true})
	if !r.IsError || !strings.Contains(r.Content, fmt.Sprintf("Not run: port %d is held by ", other)) ||
		!strings.Contains(r.Content, ", which Kyro did not start: leave it running. A port it holds is taken: use another port, such as $KYRO_PORT (8123).") {
		t.Fatalf("another program's port: %+v", r)
	}
	if got, _ := portRefusal(env, fmt.Sprintf("curl -s http://localhost:%d/", other)); got != "" {
		t.Fatalf("reaching it is fine: %s", got)
	}

	own, _ := strconv.Atoi(os.Getenv(standInServe))
	r = run(t, env, RunShell{}, map[string]any{"command": serve, "is_background": true})
	if r.IsError {
		t.Fatal(r.Content)
	}
	it, _ := env.BG.Get(1)
	for deadline := time.Now().Add(10 * time.Second); len(it.Ports) == 0 && time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		env.BG.LearnPorts()
		it, _ = env.BG.Get(1)
	}
	if len(it.Ports) != 1 || it.Ports[0] != own {
		t.Fatalf("the job's port: %+v, want %d", it.Ports, own)
	}
	// The comment stands for a server that finds the port taken and fails.
	r = run(t, env, RunShell{}, map[string]any{"command": fmt.Sprintf("exit 3 # php -S 127.0.0.1:%d -t .", own)})
	if !r.IsError || !strings.Contains(r.Content, "exit_code: 3") || !strings.Contains(r.Content, fmt.Sprintf("Port %d is held by job 1 (", own)) ||
		!strings.Contains(r.Content, "which Kyro started: use it as it is, or stop it first with the jobs tool (action stop, id 1).") {
		t.Fatalf("its own job's port: %+v", r)
	}
	if r := run(t, env, RunShell{}, map[string]any{"command": fmt.Sprintf("exit 0 # php -S 127.0.0.1:%d -t .", own)}); strings.Contains(r.Content, "is held by") {
		t.Fatalf("a run that went well: %+v", r)
	}
}

// Every command, job and check gets the agent's free port as $KYRO_PORT,
// and an address the browser or a wait takes has it put in.
func TestKyroPortIsGiven(t *testing.T) {
	env, _ := shellEnv(t, 0)
	env.Port = 8123
	if r := run(t, env, RunShell{}, map[string]any{"command": "echo port=$KYRO_PORT"}); !strings.Contains(r.Content, "port=8123") {
		t.Fatalf("a command: %s", r.Content)
	}
	r := run(t, env, RunShell{}, map[string]any{"command": "echo job=$KYRO_PORT", "is_background": true})
	if !strings.Contains(r.Content, "job=8123") {
		t.Fatalf("a job: %s", r.Content)
	}
	if r := run(t, env, Verify{}, map[string]any{"checks": []any{`sh -c 'test "$KYRO_PORT" = 8123'`}}); r.IsError {
		t.Fatalf("a check: %s", r.Content)
	}
	if got := withPort(env, "http://localhost:$KYRO_PORT/a and ${KYRO_PORT}"); got != "http://localhost:8123/a and 8123" {
		t.Fatalf("an address: %s", got)
	}
	if got := withPort(&Env{}, "http://localhost:$KYRO_PORT/"); got != "http://localhost:$KYRO_PORT/" {
		t.Fatalf("no port: %s", got)
	}
}

// A free port is one that binds, outside the reserved ones, and never
// the one another agent of this process was given.
func TestFreePort(t *testing.T) {
	reserved := config.Ports{{Lo: 8100, Hi: 8600}}
	a, b := FreePort(reserved), FreePort(reserved)
	if a <= 8600 || a > 8999 || b <= 8600 || b > 8999 || a == b {
		t.Fatalf("ports %d and %d", a, b)
	}
	if !bindable(a) || !bindable(b) {
		t.Fatalf("ports %d and %d do not bind", a, b)
	}
}

// A check that leaves a program running has it ended: it is not a job,
// and the check's output says so.
func TestCheckLeftRunningIsEnded(t *testing.T) {
	env, serve := shellEnv(t, 0)
	r := run(t, env, Verify{}, map[string]any{"checks": []any{serve + " & sleep 1"}})
	if r.IsError || !strings.Contains(r.Content, "Kyro ended what the check left running: ") {
		t.Fatalf("verify: %+v", r)
	}
	if l := env.BG.List(); len(l) != 0 {
		t.Fatalf("it became a job: %+v", l)
	}
}

// Only a command that starts a server asks which ports are listened on (on
// macOS that runs lsof): one that reaches a port, or names none, does not.
func TestPortsListenedOnOnlyForAServer(t *testing.T) {
	n := 0
	was := portTable
	portTable = func(pids []int) []listener { n++; return was(pids) }
	t.Cleanup(func() { portTable = was })
	env := newEnv(t)
	for _, c := range []string{"echo hi", "ls -la", "curl -fsS http://localhost:8101/", "echo ok | grep -q ok"} {
		if refuse, _ := portRefusal(env, c); refuse != "" || n != 0 {
			t.Fatalf("%s: asked %d times: %s", c, n, refuse)
		}
	}
	if portRefusal(env, "php -S localhost:8102 -t ."); n == 0 {
		t.Fatal("a server's port is looked up")
	}
}

// A reserved port is kept off in what a command runs too: a script it
// runs that names one is not run, nor a project's or a workflow's check
// that does, and a check script is not written with one.
func TestReservedPortInWhatACommandRuns(t *testing.T) {
	env := newEnv(t)
	env.Reserved = config.Ports{{Lo: 18555, Hi: 18555}}
	env.Port = 8123
	os.MkdirAll(filepath.Join(env.Root, ".kyro", "checks"), 0o755)
	os.WriteFile(filepath.Join(env.Root, ".kyro", "checks", "02-vote.sh"), []byte("curl -fsS -X POST http://127.0.0.1:18555/vote.php\n"), 0o644)
	os.WriteFile(filepath.Join(env.Root, "ok.sh"), []byte("echo ok\n"), 0o644)
	os.MkdirAll(ScratchDir(env), 0o700)
	os.WriteFile(filepath.Join(ScratchDir(env), "t.py"), []byte("import urllib.request as u\nu.urlopen('http://localhost:18555/')\n"), 0o644)
	want := "Not run: .kyro/checks/02-vote.sh names port 18555, which is reserved in Kyro's settings (reserved_ports): change it to use another port, such as $KYRO_PORT (8123)."
	if r := run(t, env, Verify{}, map[string]any{"checks": []any{"sh .kyro/checks/02-vote.sh"}}); !r.IsError || r.Content != want {
		t.Fatalf("verify: %s", r.Content)
	}
	for _, c := range []string{"sh .kyro/checks/02-vote.sh", "bash -e ./.kyro/checks/02-vote.sh && echo done", `python3 "$KYRO_TMP/t.py"`} {
		if r := run(t, env, RunShell{}, map[string]any{"command": c}); !r.IsError || !strings.Contains(r.Content, "names port 18555, which is reserved") {
			t.Fatalf("%s: %s", c, r.Content)
		}
	}
	for _, checks := range [][]string{{"curl -fsS http://127.0.0.1:18555/"}, {"sh .kyro/checks/02-vote.sh"}} {
		env.Checks = checks
		if r := run(t, env, Verify{}, nil); !r.IsError || !strings.Contains(r.Content, "18555") || !strings.HasPrefix(r.Content, "Not run:") {
			t.Fatalf("the project's check %v: %s", checks, r.Content)
		}
	}
	env.Checks = []string{"sh ok.sh"}
	if r := run(t, env, Verify{}, nil); strings.Contains(r.Content, "Not run") {
		t.Fatalf("a script that names no reserved port runs: %s", r.Content)
	}
	r := run(t, env, WriteFile{}, map[string]any{"file_path": ".kyro/checks/03-results.sh", "content": "curl -fsS localhost:18555/results.php | grep -q Votes\n"})
	if !r.IsError || !strings.Contains(r.Content, "Not written: .kyro/checks/03-results.sh would name port 18555") {
		t.Fatalf("a check script with a reserved port: %s", r.Content)
	}
	if r := run(t, env, WriteFile{}, map[string]any{"file_path": ".kyro/checks/03-results.sh", "content": "curl -fsS localhost:$KYRO_PORT/results.php | grep -q Votes\n"}); r.IsError {
		t.Fatalf("one on $KYRO_PORT: %s", r.Content)
	}
}

// The hints that name a server's port name the agent's own, $KYRO_PORT,
// which a command and a picture's address take, never one to copy.
func TestServerHintsNameTheAgentsPort(t *testing.T) {
	for _, s := range []string{serverCheckNote, inspectOnlyNote, serveHint(&Env{Port: 8123})} {
		if !strings.Contains(s, "localhost:$KYRO_PORT/") {
			t.Errorf("no $KYRO_PORT in %q", s)
		}
	}
	if h := serveHint(&Env{}); !strings.Contains(h, "python -m http.server 8000 ") {
		t.Errorf("an agent with no port of its own: %q", h)
	}
}
