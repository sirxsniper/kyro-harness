//go:build !windows

package tools

import (
	"errors"
	"os/exec"
	"syscall"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/bg"
)

// groupSys: the process group setProcGroup gives the command, numbered
// by its own PID, is all the system holds of it.
type groupSys struct{}

// startGroup starts cmd in the process group setProcGroup gave it: every
// process it starts is in it, with & and nohup too, also after the shell
// has ended. A program that leaves it (setsid, a daemon) is not seen.
func startGroup(cmd *exec.Cmd) (*procGroup, error) {
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	g := &procGroup{pid: cmd.Process.Pid}
	g.created, _ = bg.CreatedOf(g.pid)
	return g, nil
}

// held reports whether the system holds the group: its process group.
func (g *procGroup) held() bool { return g != nil && g.pid > 0 }

// empty reports whether no process of the group runs.
func (g *procGroup) empty() bool {
	if g.held() && g.taken != nil {
		return len(g.taken.procs(g.pid, g.created)) == 0
	}
	return !g.held() || errors.Is(syscall.Kill(-g.pid, 0), syscall.ESRCH)
}

// procs are the group's processes that run.
func (g *procGroup) procs() []bg.Running {
	if g.held() && g.taken != nil {
		return g.taken.procs(g.pid, g.created)
	}
	if g.empty() {
		return nil
	}
	return bg.GroupProcs(g.pid, g.created)
}

// kill ends every process of the group, gracefully, then by force after
// 2 seconds, unless this process leaves what it started running
// (LeaveRunning).
func (g *procGroup) kill() {
	if g.empty() || Leaving() {
		return
	}
	pgid := g.pid
	syscall.Kill(-pgid, syscall.SIGTERM)
	go func() {
		time.Sleep(2 * time.Second)
		syscall.Kill(-pgid, syscall.SIGKILL)
	}()
}

// release lets go of the group: nothing is held here.
func (g *procGroup) release() {}
