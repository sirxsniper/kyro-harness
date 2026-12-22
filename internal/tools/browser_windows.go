//go:build windows

package tools

import (
	"fmt"
	"os/exec"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// browserProc is a browser's process with every process it starts, held in
// a job object that ends them all when Kyro ends, however it ends.
type browserProc struct {
	cmd  *exec.Cmd
	job  windows.Handle
	done chan struct{} // closed when the browser has ended
	once sync.Once
}

var ntResumeProcess = windows.NewLazySystemDLL("ntdll.dll").NewProc("NtResumeProcess")

// startBrowser starts the browser stopped, puts it in its job and only
// then lets it run, so no process of it is ever outside the job.
func startBrowser(path string, args []string) (*browserProc, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, fmt.Errorf("the browser could not be started: %v", err)
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		windows.CloseHandle(job)
		return nil, fmt.Errorf("the browser could not be started: %v", err)
	}
	cmd := exec.Command(path, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow | windows.CREATE_SUSPENDED}
	if err := cmd.Start(); err != nil {
		windows.CloseHandle(job)
		return nil, fmt.Errorf("the browser could not be started: %v", err)
	}
	if err := intoJob(job, uint32(cmd.Process.Pid)); err != nil {
		cmd.Process.Kill()
		cmd.Wait()
		windows.CloseHandle(job)
		return nil, fmt.Errorf("the browser could not be started: %v", err)
	}
	p := &browserProc{cmd: cmd, job: job, done: make(chan struct{})}
	go func() {
		cmd.Wait()
		close(p.done)
	}()
	return p, nil
}

func intoJob(job windows.Handle, pid uint32) error {
	h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE|windows.PROCESS_SUSPEND_RESUME, false, pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	if err := windows.AssignProcessToJobObject(job, h); err != nil {
		return err
	}
	if status, _, _ := ntResumeProcess.Call(uintptr(h)); status != 0 {
		return windows.NTStatus(status)
	}
	return nil
}

// jobProcesses is how many processes of a job are still there.
func jobProcesses(job windows.Handle) uint32 {
	var info struct {
		userTime, kernelTime, periodUserTime, periodKernelTime int64
		pageFaults, total, active, terminated                  uint32
	}
	if windows.QueryInformationJobObject(job, windows.JobObjectBasicAccountingInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil) != nil {
		return 0
	}
	return info.active
}

// kill ends the browser and every process it started, and waits a moment
// for the last of them: while one is there, its profile cannot be removed.
func (p *browserProc) kill() {
	p.once.Do(func() {
		windows.TerminateJobObject(p.job, 1)
		for i := 0; i < 150 && jobProcesses(p.job) > 0; i++ {
			time.Sleep(20 * time.Millisecond)
		}
		windows.CloseHandle(p.job)
	})
	<-p.done
}
