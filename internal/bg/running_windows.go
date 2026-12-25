//go:build windows

package bg

import (
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// everyProc lists every process the system's snapshot names, other users'
// and services' too: its sign-in session, whether it runs as this user and
// its creation time, read where this user may open it.
func everyProc() ([]Running, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	var out []Running
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		r := Running{Proc: Proc{PID: int(pe.ProcessID), PPID: int(pe.ParentProcessID), Name: windows.UTF16ToString(pe.ExeFile[:])}, Session: -1}
		var s uint32
		if windows.ProcessIdToSessionId(pe.ProcessID, &s) == nil {
			r.Session = int(s)
		}
		if r.PID != 0 {
			if h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pe.ProcessID); err == nil {
				r.Created, _ = handleInfoCreated(h)
				r.Mine = ownerOK(h) == nil
				windows.CloseHandle(h)
			}
		}
		out = append(out, r)
	}
	return out, nil
}

// selfSession is this process's sign-in session (-1 when it cannot be read).
func selfSession() int {
	var s uint32
	if windows.ProcessIdToSessionId(uint32(os.Getpid()), &s) != nil {
		return -1
	}
	return int(s)
}
