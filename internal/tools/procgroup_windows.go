//go:build windows

package tools

import (
	"encoding/binary"
	"fmt"
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/sirxsniper/kyro-harness/internal/bg"
)

// groupSys is the job object that holds a command's processes (0 when it
// could not be put in one: then what it leaves running is not seen).
type groupSys struct{ job windows.Handle }

// startGroup starts cmd stopped, puts it in a job object of its own and
// only then lets it run, so every process it starts is in the job, also
// after the one that started it has ended (Git Bash's start, cmd's start,
// Start-Process). The job lets none leave it: Git Bash's programs would,
// and a server started with & would not be seen.
func startGroup(cmd *exec.Cmd) (*procGroup, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		if err := cmd.Start(); err != nil {
			return nil, err
		}
		return &procGroup{pid: cmd.Process.Pid}, nil
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= windows.CREATE_SUSPENDED
	if err := cmd.Start(); err != nil {
		windows.CloseHandle(job)
		return nil, err
	}
	g := &procGroup{pid: cmd.Process.Pid}
	h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE|windows.PROCESS_SUSPEND_RESUME|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(g.pid))
	if err != nil {
		windows.CloseHandle(job)
		cmd.Process.Kill()
		cmd.Wait()
		return nil, fmt.Errorf("cannot start it: %v", err)
	}
	defer windows.CloseHandle(h)
	if windows.AssignProcessToJobObject(job, h) == nil {
		g.sys.job = job
	} else {
		windows.CloseHandle(job) // a job Kyro runs in that takes no other: not seen
	}
	var ct, et, kt, ut windows.Filetime
	if windows.GetProcessTimes(h, &ct, &et, &kt, &ut) == nil {
		g.created = fmt.Sprint(uint64(ct.HighDateTime)<<32 | uint64(ct.LowDateTime))
	}
	if status, _, _ := ntResumeProcess.Call(uintptr(h)); status != 0 {
		g.kill()
		g.release()
		cmd.Process.Kill()
		cmd.Wait()
		return nil, fmt.Errorf("cannot start it: %v", windows.NTStatus(status))
	}
	return g, nil
}

// held reports whether the system holds the group (a job here).
func (g *procGroup) held() bool { return g != nil && g.sys.job != 0 }

// jobPIDs are the processes in the job now.
func (g *procGroup) jobPIDs() []int {
	if !g.held() {
		return nil
	}
	// JOBOBJECT_BASIC_PROCESS_ID_LIST: two counts, then from byte 8 the
	// IDs, each the size of a pointer.
	const word = int(unsafe.Sizeof(uintptr(0)))
	for n := 16; n <= 4096; n *= 4 {
		buf := make([]uintptr, (8+n*word+word-1)/word)
		err := windows.QueryInformationJobObject(g.sys.job, windows.JobObjectBasicProcessIdList, uintptr(unsafe.Pointer(&buf[0])), uint32(len(buf)*word), nil)
		raw := unsafe.Slice((*byte)(unsafe.Pointer(&buf[0])), len(buf)*word)
		assigned, listed := int(binary.LittleEndian.Uint32(raw)), int(binary.LittleEndian.Uint32(raw[4:]))
		if err == windows.ERROR_MORE_DATA || err == nil && listed < assigned {
			continue
		}
		if err != nil {
			return nil
		}
		out := make([]int, 0, listed)
		for i := range min(listed, n) {
			out = append(out, int(*(*uintptr)(unsafe.Pointer(&raw[8+i*word]))))
		}
		return out
	}
	return nil
}

// procs are the group's processes that run.
func (g *procGroup) procs() []bg.Running {
	pids := g.jobPIDs()
	if len(pids) == 0 {
		return nil
	}
	return bg.JobProcs(pids, g.created)
}

// empty reports whether no process of the group runs.
func (g *procGroup) empty() bool { return len(g.jobPIDs()) == 0 }

// kill ends every process of the group, unless this process leaves what it
// started running (LeaveRunning).
func (g *procGroup) kill() {
	if g.held() && !Leaving() {
		windows.TerminateJobObject(g.sys.job, 1)
	}
}

// release lets go of the group: what runs in it runs on.
func (g *procGroup) release() {
	if g.held() {
		windows.CloseHandle(g.sys.job)
		g.sys.job = 0
	}
}
