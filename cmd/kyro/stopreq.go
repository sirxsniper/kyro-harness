package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/sirxsniper/kyro-harness/internal/bg"
)

// stopContext is a context ended by Ctrl+C or a stop request from another
// Kyro Code (kyro --kill): SIGTERM, and on Windows the process's stop
// event. A task (-p) or an RPC session stops its turn and exits.
func stopContext() (context.Context, context.CancelFunc) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	cancelEvent := bg.ListenStopEvent(stop)
	return ctx, func() {
		cancelEvent()
		stop()
	}
}
