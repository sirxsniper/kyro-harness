// Package coreproc starts and stops Kyro Desktop's session cores: one
// process per open session (kyro-desktop-core, which is cmd/kyro built
// with the desktop tag), speaking internal/desktop/wire on its stdin and
// stdout. Its stderr goes to the session's log file.
package coreproc

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/desktop/wire"
)

// Spec is how to start one core.
type Spec struct {
	Exe  string   // the core's program file
	Args []string // its flags: -C <folder>, --resume <id>, -c, --mode …
	Env  []string // its environment (nil: this process's)
	Log  string   // the file its stderr goes to ("": discarded)
}

// Core is one running session core.
type Core struct {
	cmd   *exec.Cmd
	in    io.WriteCloser
	inMu  sync.Mutex
	done  chan struct{}
	err   error
	Hello wire.Out // its first frame
}

// Start starts a core and reads its frames: onFrame gets each line as it
// came, whole (hello included), on one goroutine, in order. onExit is
// called once after the last frame, with how the process ended.
func Start(s Spec, onFrame func(line []byte), onExit func(err error)) (*Core, error) {
	cmd := exec.Command(s.Exe, s.Args...)
	cmd.Env = s.Env
	hide(cmd)
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var logf *os.File
	if s.Log != "" {
		if f, err := os.OpenFile(s.Log, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
			logf = f
			cmd.Stderr = f
		}
	}
	if err := cmd.Start(); err != nil {
		if logf != nil {
			logf.Close()
		}
		return nil, fmt.Errorf("cannot start the session: %w", err)
	}
	c := &Core{cmd: cmd, in: in, done: make(chan struct{})}
	go func() {
		r := bufio.NewReaderSize(out, 256<<10)
		for {
			line, err := r.ReadBytes('\n')
			if len(line) > 0 {
				if c.Hello.T == "" {
					json.Unmarshal(line, &c.Hello)
				}
				onFrame(line)
			}
			if err != nil {
				break
			}
		}
		c.err = cmd.Wait()
		if logf != nil {
			logf.Close()
		}
		close(c.done)
		if onExit != nil {
			onExit(c.err)
		}
	}()
	return c, nil
}

// Send writes one command to the core.
func (c *Core) Send(v wire.In) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.inMu.Lock()
	defer c.inMu.Unlock()
	select {
	case <-c.done:
		return errors.New("the session has ended")
	default:
	}
	_, err = c.in.Write(append(b, '\n'))
	return err
}

// SendCmd writes one command of the session protocol (its JSON) with the
// local files it names, by blob.
func (c *Core) SendCmd(cmd json.RawMessage, files map[string]string) error {
	return c.Send(wire.In{T: wire.Cmd, Cmd: cmd, Files: files})
}

// PID is the core's process id.
func (c *Core) PID() int {
	if c.cmd.Process == nil {
		return 0
	}
	return c.cmd.Process.Pid
}

// Done is closed once the core has ended.
func (c *Core) Done() <-chan struct{} { return c.done }

// Stop asks the core to end as /exit does (its turn stops, the
// conversation is saved), and ends it by force after wait.
func (c *Core) Stop(wait time.Duration) {
	// The asking may itself wait (a core that stopped reading leaves its
	// pipe full, and a write to it holds inMu): it never holds up the
	// force below.
	go func() {
		c.Send(wire.In{T: wire.Quit})
		c.inMu.Lock()
		c.in.Close() // its end of the pipe closing ends it too
		c.inMu.Unlock()
	}()
	select {
	case <-c.done:
	case <-time.After(wait):
		if c.cmd.Process != nil {
			c.cmd.Process.Kill()
		}
		select {
		case <-c.done:
		case <-time.After(5 * time.Second): // its output kept open elsewhere: the window goes on
		}
	}
}
