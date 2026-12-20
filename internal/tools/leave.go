package tools

import (
	"sync"
	"sync/atomic"
)

// A stop request from another Kyro Code (kyro stop, kyro --kill, kyro
// logout, kyro uninstall) ends the Kyro Code it reaches and nothing else: the
// programs its tools started run on, as they do when it is ended by force.
// A session may have started the Kyro engine or a test stage, and ending one
// of those mid-compute can take the graphics driver down with it. Esc, Ctrl+C,
// /exit and End on the page still end what the session started.

var (
	leaving   atomic.Bool
	leaveOnce sync.Once
)

// LeaveRunning makes this process leave the programs its tools started
// running from now on, as it is about to stop: a command being waited for
// is let go of instead of ended, the jobs are not stopped at exit, and no
// process tree is ended. It cannot be undone.
func LeaveRunning() {
	leaveOnce.Do(func() { leaving.Store(true) })
}

// Leaving reports whether LeaveRunning was called.
func Leaving() bool { return leaving.Load() }

// holdForever blocks for good: a command's Cancel while this process leaves
// it running, so os/exec never ends it after its WaitDelay either. Nothing
// waits for that command any more: the process is ending.
func holdForever() {
	select {}
}
