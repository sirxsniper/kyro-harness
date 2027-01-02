//go:build !windows

package tools

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"sync"
	"syscall"
)

// noRelaunch is nothing here: the browser does not start itself again (see
// browser_windows.go).
var noRelaunch []string

// browserProc is a browser's process with every process it starts, in a
// process group of its own under a small shell that ends the whole group
// when Kyro ends, however it ends.
type browserProc struct {
	cmd   *exec.Cmd
	alive io.WriteCloser // Kyro's end of the pipe the shell waits on
	done  chan struct{}  // closed when the browser has ended
	once  sync.Once
}

// guardScript runs the browser given as its arguments and waits for the
// pipe on its input to close, which it does when Kyro is gone. Then, or
// when the browser ends by itself, it ends the whole group with itself.
const guardScript = `{ "$@" </dev/null; kill -KILL 0; } & read -r _; kill -KILL 0`

func startBrowser(path string, args []string) (*browserProc, error) {
	cmd := exec.Command("/bin/sh", append([]string{"-c", guardScript, "sh", path}, args...)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	alive, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("the browser could not be started: %v", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("the browser could not be started: %v", err)
	}
	p := &browserProc{cmd: cmd, alive: alive, done: make(chan struct{})}
	go func() {
		cmd.Wait()
		close(p.done)
	}()
	return p, nil
}

// kill ends the browser and every process it started. It does not wait for
// them to be gone: done is closed when the browser is.
func (p *browserProc) kill() {
	p.once.Do(func() {
		select {
		case <-p.done: // the group went with the shell; its number may be another's now
		default:
			syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL)
		}
		p.alive.Close()
	})
}

// runBrowser runs the browser with its stderr to log until it ends, or
// until ctx does, which ends it.
func runBrowser(ctx context.Context, path string, args []string, log io.Writer) error {
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Stderr = log
	return cmd.Run()
}
