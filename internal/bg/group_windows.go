//go:build windows

package bg

import (
	"path/filepath"

	"golang.org/x/sys/windows"
)

// JobProcs lists the processes of pids, a job object's, that run as this
// user and began no earlier than after, with their programs' names.
func JobProcs(pids []int, after string) []Running {
	var out []Running
	for _, pid := range pids {
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
		if err != nil {
			continue
		}
		img, created, err := handleInfo(h)
		mine := ownerOK(h) == nil
		windows.CloseHandle(h)
		if err != nil || !mine || !laterOrSame(after, created) {
			continue
		}
		out = append(out, Running{Proc: Proc{PID: pid, Created: created, Image: img, Name: filepath.Base(img)}, Mine: true})
	}
	return out
}

// GroupProcs: Windows holds a command's processes in a job object, which
// a later process cannot take; no process group is known here.
func GroupProcs(pgid int, after string) []Running { return nil }
