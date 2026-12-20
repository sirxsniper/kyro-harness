//go:build windows

package main

import (
	"os"

	"golang.org/x/sys/windows"
)

// openShared opens a file to read while its writer may move it aside or
// delete it: kyro logs -f holds session.log open, and the session moves it to
// session.1.log at 10 MB. Go's own os.Open does not share deletion, so the
// session's rename would fail while a follower is attached.
func openShared(path string) (*os.File, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(p, windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}
