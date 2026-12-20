//go:build windows

package bg

import (
	"errors"
	"os"
	"strconv"
	"sync"
	"time"

	"golang.org/x/sys/windows"
)

// eventName is the stop event of a Kyro Code process: Local\ keeps it to
// this sign-in session, and the default security to this user.
func eventName(pid int, created string) string {
	return `Local\KyroCode.Stop.` + strconv.Itoa(pid) + "." + created
}

// ListenStop calls f once when another Kyro Code asks this process to
// stop (kyro stop, kyro --kill): on Windows, its named event is set, or,
// from another sign-in session (an ssh login, a scheduled task), where the
// event cannot be reached, its stop file is written. The function returned
// stops listening.
func ListenStop(f func()) (cancel func()) {
	quit, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return func() {}
	}
	var once sync.Once
	fire := func() { once.Do(f) }
	handles := []windows.Handle{quit}
	if name, err := windows.UTF16PtrFromString(eventName(os.Getpid(), SelfCreated())); err == nil {
		if ev, err := windows.CreateEvent(nil, 1, 0, name); err == nil {
			handles = append(handles, ev)
		}
	}
	file := stopFile(os.Getpid(), SelfCreated())
	go func() {
		for {
			r, err := windows.WaitForMultipleObjects(handles, false, uint32((500 * time.Millisecond).Milliseconds()))
			switch {
			case err != nil || r == windows.WAIT_OBJECT_0:
				return // stopped listening
			case r == windows.WAIT_OBJECT_0+1:
				fire()
				return
			}
			if _, err := os.Stat(file); err == nil {
				os.Remove(file)
				fire()
				return
			}
		}
	}()
	return func() { windows.SetEvent(quit) }
}

// errCannotAsk is a Kyro Code whose stop event cannot be opened: one older
// than v0.1.69, which only the hard end after the wait can end, or one in
// another sign-in session, which reads its stop file instead.
var errCannotAsk = errors.New("it cannot be asked to stop on Windows")

// requestStop sets process pid's stop event.
func requestStop(pid int, created string) error {
	name, err := windows.UTF16PtrFromString(eventName(pid, created))
	if err != nil {
		return err
	}
	h, err := windows.OpenEvent(windows.EVENT_MODIFY_STATE, false, name)
	if err != nil {
		return errCannotAsk
	}
	defer windows.CloseHandle(h)
	return windows.SetEvent(h)
}

// hardEnd ends process pid by force, after proving again on the very
// handle that ends it that it runs Kyro Code and was created at created:
// a PID that ended and was taken by another program meanwhile (the engine)
// is never hit. Only the process itself is ended, never its children.
func hardEnd(pid int, created string) error {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return openErr(err)
	}
	defer windows.CloseHandle(h)
	img, c, err := handleInfo(h)
	if err != nil {
		return err
	}
	if c != created {
		return ErrNoProcess // another process has the PID now
	}
	if err := ownerOK(h); err != nil {
		return err
	}
	if _, ok := Identify(img); !ok {
		return errNotKyro
	}
	if err := windows.TerminateProcess(h, 1); err != nil {
		return err
	}
	windows.WaitForSingleObject(h, uint32((5 * time.Second).Milliseconds()))
	return nil
}

// ListenStopEvent is ListenStop: on Windows a stop request is the event.
func ListenStopEvent(f func()) (cancel func()) { return ListenStop(f) }
