package main

import (
	"os"
	"os/signal"
	"runtime"
	"syscall"
)

// catchHangups keeps a hang-up from ending Kyro for the rest of its run. A
// closed window or a dropped SSH connection sends SIGHUP more than once: the
// screen quits on the first, and a later one must not end Kyro before it
// logs what was at work, stops its jobs and closes its log. Commands Kyro
// starts still end on a hang-up as they would, since a new program does not
// keep the signals its parent caught.
func catchHangups() {
	if runtime.GOOS == "windows" {
		return
	}
	signal.Notify(make(chan os.Signal, 1), syscall.SIGHUP)
}
