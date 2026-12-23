//go:build windows

package bench

import (
	"context"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// The screen is measured on Windows too: a pseudo console shows the
// marker a program prints and gives the time to it, and a process's
// memory is read from the system.
func TestScreenRunMeasuresInAPseudoConsole(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	r, err := screenRun(ctx, "", t.TempDir(), t.TempDir(), 0, true)
	if err != nil {
		t.Fatal(err)
	}
	if r.frame <= 0 || r.firstByte <= 0 || r.frame < r.firstByte {
		t.Fatalf("the console's own start: first byte %.1f ms, marker %.1f ms", r.firstByte, r.frame)
	}
	rss, peak := memoryOfProcess(windows.CurrentProcess())
	if rss <= 0 || peak < rss {
		t.Fatalf("this process's memory: %d KB, peak %d KB", rss, peak)
	}
}
