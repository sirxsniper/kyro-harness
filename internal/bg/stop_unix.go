//go:build unix

package bg

import (
	"errors"
	"os"
	"os/signal"
	"syscall"
	"time"
)

// ListenStop calls f once when another Kyro Code asks this process to
// stop (kyro stop, kyro --kill, or any SIGTERM). The function returned
// stops listening.
func ListenStop(f func()) (cancel func()) {
	ch := make(chan os.Signal, 1)
	done := make(chan struct{})
	signal.Notify(ch, syscall.SIGTERM)
	go func() {
		select {
		case <-ch:
			f()
		case <-done:
		}
	}()
	return func() {
		signal.Stop(ch)
		select {
		case <-done:
		default:
			close(done)
		}
	}
}

// errCannotAsk is never given here: every Kyro Code takes SIGTERM.
var errCannotAsk = errors.New("it cannot be asked to stop")

// requestStop sends SIGTERM to process pid, proved again just before.
func requestStop(pid int, created string) error {
	if _, err := prove(pid, created); err != nil {
		return err
	}
	return syscall.Kill(pid, syscall.SIGTERM)
}

func waitGone(pid int, created string, d time.Duration) {
	deadline := time.Now().Add(d)
	for Alive(pid, created) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
}

// ListenStopEvent does nothing here: a stop request is SIGTERM, which the
// caller takes with its own signals.
func ListenStopEvent(f func()) (cancel func()) { return func() {} }
