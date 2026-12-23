//go:build windows
// +build windows

package tea

import (
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// The reader's wait ends for input, for the cancellation and when its time
// is up, and says which: input when the console's handle is signalled,
// nothing to read otherwise. Events stand in for the console here, which
// is signalled the same way while records wait in it.
func TestWaitConsInputWakesForInputCancelOrTime(t *testing.T) {
	in, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(in)
	cancel, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(cancel)
	con := &conInputReader{conin: in, cancel: cancel}

	start := time.Now()
	if waitConsInput(con, 40*time.Millisecond) {
		t.Fatal("nothing to read, yet the wait says there is input")
	}
	if took := time.Since(start); took < 30*time.Millisecond || took > 2*time.Second {
		t.Fatalf("a 40 ms wait took %v", took)
	}

	windows.SetEvent(in)
	start = time.Now()
	if !waitConsInput(con, time.Minute) {
		t.Fatal("input waiting, yet the wait says there is none")
	}
	if took := time.Since(start); took > time.Second {
		t.Fatalf("input was there at once, yet the wait took %v", took)
	}
	windows.ResetEvent(in)

	windows.SetEvent(cancel)
	start = time.Now()
	if waitConsInput(con, -1) {
		t.Fatal("cancelled, yet the wait says there is input")
	}
	if took := time.Since(start); took > time.Second {
		t.Fatalf("cancelled at once, yet the wait took %v", took)
	}

	// Without the event (none could be made) the reader looks again after
	// a short sleep, as it always did.
	con.cancel = 0
	start = time.Now()
	if !waitConsInput(con, -1) {
		t.Fatal("without the event the caller must look again")
	}
	if took := time.Since(start); took < 10*time.Millisecond || took > time.Second {
		t.Fatalf("the fallback sleep took %v", took)
	}
}
