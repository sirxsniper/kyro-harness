package tools

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

// A call of the jobs tool written as a shell command is read as the call
// it names, at the start of a command; one after another command, or one
// that is not a call as written, is refused with the call to make.
func TestShellJobsAreReadAsCalls(t *testing.T) {
	for _, c := range []struct {
		command, calls, rest string
		refused              bool
	}{
		{"jobs stop 13", "stop 13", "", false},
		{"jobs stop 7 2>/dev/null; d=\"$KYRO_TMP/p\"; mkdir -p \"$d\"", "stop 7", `d="$KYRO_TMP/p"; mkdir -p "$d"`, false},
		{"jobs stop 5; git status --short; cat votes.json", "stop 5", "git status --short; cat votes.json", false},
		{"jobs stop 4 && jobs wait 5\nls", "stop 4,wait 5", "ls", false},
		{"jobs list", "list", "", false},
		{"jobs output job 3 >/dev/null 2>&1", "output 3", "", false},
		{"jobs stop %2; echo ok", "stop 2", "echo ok", false},
		{"jobs", "", "jobs", false},
		{"jobs -l", "", "jobs -l", false},
		{"echo jobs stop 5", "", "echo jobs stop 5", false},
		{"rm -f votes.json; jobs stop 4; jobs stop 5; git status --short", "", "", true},
		{"jobs stop", "", "", true},
		{"jobs tell 3 hurry", "", "", true},
		{"jobs stop 5 & php -S localhost:8000", "", "", true},
		{"ls && jobs wait 2", "", "", true},
		// || true after it, as a model writes it to go on whatever happens.
		{"jobs stop 1 2>/dev/null || true", "stop 1", "", false},
		{"jobs stop 1 || :; echo after", "stop 1", "echo after", false},
		{"jobs stop 1 | cat", "", "", true},
		{"jobs stop 1 || echo failed", "", "", true},
		{"jobs list endpoint", "", "", true},
		// The words in quoted text or a here-document are no call.
		{`git commit -m "Job board: add the page; jobs list now shows the newest first"`, "", `git commit -m "Job board: add the page; jobs list now shows the newest first"`, false},
		{"cat > NOTES.md <<'EOF'\njobs list shows every job\nEOF", "", "cat > NOTES.md <<'EOF'\njobs list shows every job\nEOF", false},
		{`echo "(jobs list endpoint)" >> CHANGELOG.md`, "", `echo "(jobs list endpoint)" >> CHANGELOG.md`, false},
	} {
		calls, rest, refuse := shellJobs(c.command)
		var got []string
		for _, j := range calls {
			s := j.args["action"].(string)
			if id, ok := j.args["id"].(float64); ok {
				s += fmt.Sprintf(" %d", int(id))
			}
			got = append(got, s)
		}
		if (refuse != "") != c.refused || strings.Join(got, ",") != c.calls || !c.refused && rest != c.rest {
			t.Errorf("%q: calls %q, rest %q, refused %q", c.command, got, rest, refuse)
		}
	}
	_, _, refuse := shellJobs("rm -f votes.json; jobs stop 4; jobs stop 5; git status --short")
	if want := "Not run: `jobs stop 4` and `jobs stop 5` are calls of Kyro's jobs tool, not a shell command: the shell's own jobs knows nothing of Kyro's jobs and would do nothing. Call the jobs tool (action stop, id 4) and (action stop, id 5), and run the rest of the command without it."; refuse != want {
		t.Errorf("refusal: %s", refuse)
	}
	if _, _, refuse := shellJobs("jobs stop"); !strings.Contains(refuse, "Call the jobs tool (action stop and the job's number)") {
		t.Errorf("no number: %s", refuse)
	}
	if _, _, refuse := shellJobs("jobs list endpoint"); !strings.Contains(refuse, "Call the jobs tool (action list),") {
		t.Errorf("a list: %s", refuse)
	}
}

// "jobs stop 1" typed into the shell stops Kyro's job 1, as the jobs tool
// does, says whether its PID ended, and the rest of the command runs; one
// further on runs nothing.
func TestShellJobsCallTheJobsTool(t *testing.T) {
	env, serve := shellEnv(t, 0)
	r := run(t, env, RunShell{}, map[string]any{"command": serve, "is_background": true})
	if r.IsError {
		t.Fatalf("start: %+v", r)
	}
	it, _ := env.BG.Get(1)
	for deadline := time.Now().Add(10 * time.Second); len(it.Ports) == 0 && time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		env.BG.LearnPorts()
		it, _ = env.BG.Get(1)
	}
	if len(it.Ports) != 1 {
		t.Fatalf("the job's port: %+v", it)
	}
	r = run(t, env, RunShell{}, map[string]any{"command": "echo first; jobs stop 1"})
	if !r.IsError || strings.Contains(r.Content, "first") || !strings.Contains(r.Content, "Call the jobs tool (action stop, id 1)") {
		t.Fatalf("a call after another command: %+v", r)
	}
	if got, _ := env.BG.Get(1); !got.Running {
		t.Fatal("a refused command stopped the job")
	}
	r = run(t, env, RunShell{}, map[string]any{"command": "jobs stop 1 2>/dev/null; echo after"})
	want := fmt.Sprintf("PID %d and all it started ended: nothing of it runs now or listens on port %d.", it.PID, it.Ports[0])
	if r.IsError || !strings.Contains(r.Content, "[Kyro] jobs is Kyro's tool, not a shell command, so Kyro called the jobs tool for `jobs stop 1 2>/dev/null` (action stop, id 1)") ||
		!strings.Contains(r.Content, want) || !strings.Contains(r.Content, "stdout:\nafter") {
		t.Fatalf("jobs stop in the shell: %s", r.Content)
	}
	if got, _ := env.BG.Get(1); got.Running {
		t.Fatal("the job still runs")
	}
	r = run(t, env, RunShell{}, map[string]any{"command": "jobs stop 9 && echo after"})
	if !r.IsError || strings.Contains(r.Content, "stdout:") || !strings.Contains(r.Content, "there is no job or agent 9") || !strings.Contains(r.Content, "The rest of the command was not run") {
		t.Fatalf("a call that failed before &&: %s", r.Content)
	}
}

// "jobs stop N" typed into the shell waits for the review of the pictures
// as the jobs tool's stop does: a model that went on twice from its
// pictures without writing what it saw does not stop its server that way.
func TestShellJobsStopWaitsForTheReview(t *testing.T) {
	withBrowser(t, true)
	env, _ := pageWork(t, map[string]string{"index.html": "<!doctype html><h1>Shop</h1>\n<p>Open daily.</p>\n"})
	env.State.RecordChecks(true, "", "test passed")
	env.State.AddPicture(Pic{Address: "http://localhost:8000/", Place: "/", W: 1280, H: 800, Full: true})
	env.State.ReviewPictures("", "Looks right.")
	env.State.ReviewPictures("", "On to the phone.")
	env.BG = NewBackground()
	server := &bgItem{BackgroundItem: BackgroundItem{Kind: KindShell, Label: "php -S localhost:8000"}}
	env.BG.add(server)
	t.Cleanup(env.BG.StopAll)
	r := run(t, env, RunShell{}, map[string]any{"command": fmt.Sprintf("jobs stop %d", server.ID)})
	if !r.IsError || !strings.Contains(r.Content, "Not run: you went on twice without writing what you saw in #1 / 1280×800") {
		t.Fatalf("a stop typed into the shell: %+v", r)
	}
	if got, _ := env.BG.Get(server.ID); !got.Running {
		t.Fatal("the server was stopped before the review")
	}
	// Stopping them all stops it too, and waits as well.
	for _, args := range []map[string]any{{"action": "stop_all"}, {"action": "stop", "id": "all"}} {
		if why := ReviewFirst(env, (JobsTool{}).Name(), args); !strings.Contains(why, "Not run: you went on twice") {
			t.Errorf("%v: %q", args, why)
		}
	}
	if r := run(t, env, RunShell{}, map[string]any{"command": "jobs stop_all"}); !r.IsError || !strings.Contains(r.Content, "Not run: you went on twice") {
		t.Fatalf("stop_all typed into the shell: %+v", r)
	}
	if got, _ := env.BG.Get(server.ID); !got.Running {
		t.Fatal("the server was stopped before the review")
	}
}
