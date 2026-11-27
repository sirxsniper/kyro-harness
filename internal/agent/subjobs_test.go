package agent

import (
	"context"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// A job a builder leaves running is stopped when the builder ends, and its
// report says so; the main agent's own jobs are left alone.
func TestSubagentJobsStopWhenItEnds(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	f := &twoFaced{sub: []string{
		call("run_shell_command", map[string]string{"command": "sleep 100", "is_background": "true"}),
		"Built it.",
	}}
	a, root := newTestAgent(t, f.serve(t).URL, permission.Full, &recUI{}, true)
	defer a.bg.StopAll()
	a.SetSubagents(1)
	main, err := a.bg.StartShell(tools.DefaultShell(), root, "sleep 30", a.cfg.TmpDir, "")
	if err != nil {
		t.Fatal(err)
	}
	rep, err := a.spawn(context.Background(), "builder", "build it")
	if err != nil {
		t.Fatal(err)
	}
	var job tools.BackgroundItem
	for _, it := range a.Background() {
		if it.Command == "sleep 100" {
			job = it
		}
	}
	if job.ID == 0 || job.Running || job.State != "stopped" || !strings.HasPrefix(job.OwnerID, "builder#") {
		t.Fatalf("the builder's job: %+v", job)
	}
	want := regexp.MustCompile(`^Built it\.\n\n\[Kyro\] Stopped job \d+ \(sleep 100\), which the builder left running\.$`)
	if !want.MatchString(rep) {
		t.Fatalf("report: %q", rep)
	}
	if it, _ := a.bg.Get(main.ID); !it.Running {
		t.Fatal("the main agent's job is untouched")
	}
}

// Each subagent has a name of its own, so two of the same role own
// different jobs.
func TestEachSubagentOwnsItsJobs(t *testing.T) {
	a, _ := newTestAgent(t, "http://127.0.0.1:1", permission.Full, &recUI{}, true)
	b1, b2 := a.child("builder", &recUI{}), a.child("builder", &recUI{})
	if b1.env.Owner == "" || b1.env.Owner == b2.env.Owner || !strings.HasPrefix(b1.env.Owner, "builder#") || a.env.Owner != "" {
		t.Fatalf("owners: %q %q %q", a.env.Owner, b1.env.Owner, b2.env.Owner)
	}
	if note := b1.endNotes(); note != "" {
		t.Fatalf("nothing left running, nothing said: %q", note)
	}
}
