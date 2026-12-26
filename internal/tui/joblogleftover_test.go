package tui

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// A job that has ended can leave a process behind that writes on to its
// log: the work view shows what it writes, as c copies it. A process left
// in the job's group keeps the job running, so this one starts a session
// of its own.
func TestWorkViewShowsWhatAJobLeftBehindWritesLater(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a POSIX shell")
	}
	if _, err := exec.LookPath("setsid"); err != nil {
		t.Skip("needs setsid")
	}
	dir := t.TempDir()
	flag := filepath.Join(dir, "go.flag")
	bg := tools.NewBackground()
	// The process left behind waits for the flag (20 seconds at most), so
	// the test says when it writes.
	cmd := `setsid sh -c 'i=0; until [ -e go.flag ] || [ $i -ge 400 ]; do sleep 0.05; i=$((i+1)); done; echo LATE$((40+2))' & echo early-line`
	it, err := bg.StartShell("sh", dir, cmd, t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.WriteFile(flag, nil, 0o600) })
	j, _, err := bg.Wait(context.Background(), it.ID, 20*time.Second)
	if err != nil || j.Running {
		t.Fatalf("the job ends while its leftover waits: %+v, %v", j, err)
	}
	j.Ended = j.Ended.Add(-time.Minute) // as if the leftover writes a minute after the end

	m := memoryModel(t)
	m.openWork()
	onAltScreen(m)
	if pane := paneText(m.jobDetail(j, 100)); !strings.Contains(pane, "early-line") || strings.Contains(pane, "LATE42") {
		t.Fatalf("the log as the job left it:\n%s", pane)
	}
	m.work.jobAt = time.Now().Add(-time.Second)
	m.jobDetail(j, 100) // read after its end, the log unchanged

	if err := os.WriteFile(flag, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if text, _ := jobLog(j.Log); strings.Contains(text, "LATE42") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the leftover process wrote its line")
		}
	}
	m.work.jobAt = time.Now().Add(-time.Second)
	if pane := paneText(m.jobDetail(j, 100)); !strings.Contains(pane, "LATE42") {
		t.Fatalf("the line written after the job ended is shown:\n%s", pane)
	}
}
