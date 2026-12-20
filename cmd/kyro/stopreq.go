package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/sirxsniper/kyro-harness/internal/bg"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// stopContext is a context ended by Ctrl+C or a stop request from another
// Kyro Code (kyro --kill): SIGTERM, and on Windows the process's stop
// event. A task (-p) or an RPC session stops its turn and exits. A stop
// request leaves the programs the turn started running (tools.LeaveRunning);
// Ctrl+C ends them as Esc does.
func stopContext() (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	sigs := make(chan os.Signal, 2)
	signal.Notify(sigs, os.Interrupt, syscall.SIGTERM)
	done := make(chan struct{})
	go func() {
		select {
		case s := <-sigs:
			if s == syscall.SIGTERM {
				tools.LeaveRunning()
			}
			cancel()
		case <-done:
		}
	}()
	cancelEvent := bg.ListenStopEvent(func() {
		tools.LeaveRunning()
		cancel()
	})
	stopped := false
	return ctx, func() {
		if stopped {
			return
		}
		stopped = true
		cancelEvent()
		signal.Stop(sigs)
		close(done)
		cancel()
	}
}
