package tools

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"testing"
	"time"
)

func subEnv(t *testing.T, b *Background, role, owner string) *Env {
	env := newEnv(t)
	env.BG, env.Sub, env.Owner = b, role, owner
	return env
}

// A subagent's job is its own: the shell tool marks it, says how to manage
// it, and the subagent can wait for it with the jobs tool.
func TestSubagentWaitsForItsOwnJob(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	b := NewBackground()
	defer b.StopAll()
	env := subEnv(t, b, "builder", "builder#1")
	r := run(t, env, RunShell{}, map[string]any{"command": "echo ready", "is_background": true})
	if r.IsError || !strings.Contains(r.Content, "Check it with the jobs tool (output, wait, stop); Kyro stops it when you end.") {
		t.Fatalf("start: %+v", r)
	}
	if it, _ := b.Get(1); it.OwnerID != "builder#1" || it.Owner != "builder" {
		t.Fatalf("owner: %+v", it)
	}
	gate := env.TmpDir + "/go"
	it, err := b.StartJob(JobStart{Shell: DefaultShell(), Dir: env.Root, Command: "while [ ! -f " + gate + " ]; do sleep 0.05; done; echo built", Tmp: env.TmpDir, Owner: "builder", OwnerID: "builder#1"})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan Result, 1)
	go func() {
		done <- JobsTool{}.Run(context.Background(), env, map[string]any{"action": "wait", "id": float64(it.ID), "timeout": float64(60)})
	}()
	run(t, env, RunShell{}, map[string]any{"command": "touch " + gate})
	select {
	case r = <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("jobs wait did not return when the job ended")
	}
	if r.IsError || !strings.Contains(r.Content, "exited 0") || !strings.Contains(r.Content, "built") {
		t.Fatalf("wait: %+v", r)
	}
}

// A subagent sees and stops only the jobs it started: not the main agent's,
// not another subagent's, and no agents.
func TestSubagentCannotTouchOthersJobs(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	b := NewBackground()
	defer b.StopAll()
	tmp := t.TempDir()
	main, err := b.StartShell(DefaultShell(), tmp, "sleep 30", tmp, "")
	if err != nil {
		t.Fatal(err)
	}
	other, _ := b.StartJob(JobStart{Shell: DefaultShell(), Dir: tmp, Command: "sleep 30", Tmp: tmp, Owner: "builder", OwnerID: "builder#1"})
	agent := b.StartAgent("critic", "break it", func(ctx context.Context, p Progress) (string, error) {
		<-ctx.Done()
		return "", ctx.Err()
	})
	env := subEnv(t, b, "reviewer", "reviewer#2")
	mine, _ := b.StartJob(JobStart{Shell: DefaultShell(), Dir: tmp, Command: "sleep 31", Tmp: tmp, Owner: "reviewer", OwnerID: "reviewer#2"})

	if r := run(t, env, JobsTool{}, map[string]any{"action": "stop", "id": float64(main.ID)}); !r.IsError || !strings.Contains(r.Content, "job 1 is not one you started") {
		t.Fatalf("stop the main agent's job: %+v", r)
	}
	if r := run(t, env, JobsTool{}, map[string]any{"action": "output", "id": float64(other.ID)}); !r.IsError || !strings.Contains(r.Content, "is not one you started") {
		t.Fatalf("read another subagent's job: %+v", r)
	}
	if r := run(t, env, JobsTool{}, map[string]any{"action": "wait", "id": float64(agent.ID)}); !r.IsError || !strings.Contains(r.Content, "only the main agent manages agents") {
		t.Fatalf("wait for an agent: %+v", r)
	}
	r := run(t, env, JobsTool{}, map[string]any{"action": "list"})
	if strings.Contains(r.Content, "job 1 ") || strings.Contains(r.Content, "critic") || !strings.Contains(r.Content, "sleep 31") {
		t.Fatalf("list shows only its own: %q", r.Content)
	}
	r = run(t, env, JobsTool{}, map[string]any{"action": "stop_all"})
	if r.IsError || !strings.Contains(r.Content, "Stopped 1 job") {
		t.Fatalf("stop_all stops only its own: %+v", r)
	}
	for _, id := range []int{main.ID, other.ID, agent.ID} {
		if it, _ := b.Get(id); !it.Running {
			t.Fatalf("%s was stopped by a subagent", it.Name())
		}
	}
	if it, _ := b.Get(mine.ID); it.Running {
		t.Fatal("its own job is stopped")
	}
	// A subagent without a name of its own owns nothing.
	if r := run(t, subEnv(t, b, "reviewer", ""), JobsTool{}, map[string]any{"action": "stop", "id": float64(main.ID)}); !r.IsError {
		t.Fatalf("no owner, no jobs: %+v", r)
	}
}

// What a subagent leaves running is stopped when it ends, and says why.
func TestStopOwnedJobs(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	b := NewBackground()
	defer b.StopAll()
	tmp := t.TempDir()
	main, _ := b.StartShell(DefaultShell(), tmp, "sleep 30", tmp, "")
	left, _ := b.StartJob(JobStart{Shell: DefaultShell(), Dir: tmp, Command: "sleep 100", Tmp: tmp, Owner: "builder", OwnerID: "builder#4"})
	got := b.StopOwned("builder#4", "its builder ended")
	if len(got) != 1 || got[0].ID != left.ID || got[0].Running || got[0].State != "stopped" {
		t.Fatalf("stopped: %+v", got)
	}
	if note := EndNote(got[0]); !strings.Contains(note, "was stopped when its builder ended") {
		t.Fatalf("why: %q", note)
	}
	if it, _ := b.Get(main.ID); !it.Running {
		t.Fatal("the main agent's job is left alone")
	}
	if b.StopOwned("", "x") != nil {
		t.Fatal("no owner: nothing")
	}
}

// tell passes a change to a running agent; only the main agent may.
func TestJobsTell(t *testing.T) {
	b := NewBackground()
	defer b.StopAll()
	agent := b.StartAgent("builder", "build it", func(ctx context.Context, p Progress) (string, error) {
		<-ctx.Done()
		return "", ctx.Err()
	})
	env := newEnv(t)
	env.BG = b
	var told []string
	env.TellAgent = func(id int, text string) error {
		if id != agent.ID {
			return errors.New("wrong agent")
		}
		told = append(told, text)
		return nil
	}
	r := run(t, env, JobsTool{}, map[string]any{"action": "tell", "id": float64(agent.ID), "message": "use tabs"})
	if r.IsError || r.Content != "Passed to agent 1 (builder); it reads it at its next step." || len(told) != 1 || told[0] != "use tabs" {
		t.Fatalf("tell: %+v %q", r, told)
	}
	if r := run(t, env, JobsTool{}, map[string]any{"action": "tell", "id": float64(7), "message": "x"}); !r.IsError || !strings.Contains(r.Content, "agent 7 is not running") {
		t.Fatalf("unknown id: %+v", r)
	}
	if r := run(t, env, JobsTool{}, map[string]any{"action": "tell", "id": float64(agent.ID)}); !r.IsError || !strings.Contains(r.Content, "message is required") {
		t.Fatalf("no message: %+v", r)
	}
	b.Stop(agent.ID, "the user")
	b.Wait(context.Background(), agent.ID, 5*time.Second)
	if r := run(t, env, JobsTool{}, map[string]any{"action": "tell", "id": float64(agent.ID), "message": "x"}); !r.IsError || !strings.Contains(r.Content, "agent 1 is not running") {
		t.Fatalf("an agent that ended: %+v", r)
	}
	sub := subEnv(t, b, "builder", "builder#1")
	if r := run(t, sub, JobsTool{}, map[string]any{"action": "tell", "id": float64(agent.ID), "message": "x"}); !r.IsError || !strings.Contains(r.Content, "only the main agent passes messages to agents") {
		t.Fatalf("from a subagent: %+v", r)
	}
}
