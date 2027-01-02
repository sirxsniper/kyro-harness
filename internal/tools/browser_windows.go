//go:build windows

package tools

import (
	"context"
	"fmt"
	"io"
	"os/exec"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// noRelaunch keep Chrome and Edge in the process Kyro starts. Started
// elevated (from an administrator's terminal, or the shell of an elevated
// program), either starts itself again de-elevated, with
// --do-not-de-elevate added, and the process started here ends at once;
// Edge started with a compatibility layer named in its environment
// (__COMPAT_LAYER) starts itself again without it, with
// --edge-skip-compat-layer-relaunch added. A browser that would do neither
// does the same with them as without; the others ignore them.
var noRelaunch = []string{"--do-not-de-elevate", "--edge-skip-compat-layer-relaunch"}

// browserProc is a browser's process with every process it starts, held in
// a job object that ends them all when Kyro ends, however it ends.
type browserProc struct {
	cmd  *exec.Cmd
	job  windows.Handle
	done chan struct{} // closed when the browser has ended: no process of it is left
	err  error         // how the process started here ended, once done is closed
	once sync.Once
}

var ntResumeProcess = windows.NewLazySystemDLL("ntdll.dll").NewProc("NtResumeProcess")

// startBrowser starts the browser stopped, puts it in its job and only
// then lets it run, so no process of it is ever outside the job.
func startBrowser(path string, args []string) (*browserProc, error) {
	return startBrowserLog(path, args, nil)
}

// startBrowserLog is startBrowser with the browser's stderr to log.
//
// The browser has ended when no process is left in its job, not when the
// process started here has: a browser that starts itself again for a
// reason noRelaunch does not cover ends that process at once and goes on
// in the new one, in the job.
func startBrowserLog(path string, args []string, log io.Writer) (*browserProc, error) {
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
	// The watcher's own handle to the job, which kill does not close.
	var watch windows.Handle
	me := windows.CurrentProcess()
	if err := windows.DuplicateHandle(me, job, me, &watch, 0, false, windows.DUPLICATE_SAME_ACCESS); err != nil {
		windows.CloseHandle(job)
		return nil, fmt.Errorf("the browser could not be started: %v", err)
	}
	cmd := exec.Command(path, args...)
	cmd.Stderr = log
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow | windows.CREATE_SUSPENDED}
	if err := cmd.Start(); err != nil {
		windows.CloseHandle(watch)
		windows.CloseHandle(job)
		return nil, fmt.Errorf("the browser could not be started: %v", err)
	}
	if err := intoJob(job, uint32(cmd.Process.Pid)); err != nil {
		cmd.Process.Kill()
		cmd.Wait()
		windows.CloseHandle(watch)
		windows.CloseHandle(job)
		return nil, fmt.Errorf("the browser could not be started: %v", err)
	}
	p := &browserProc{cmd: cmd, job: job, done: make(chan struct{})}
	go func() {
		p.err = cmd.Wait()
		// Nothing is left but on a hand-over, or while the rest of a
		// browser that was ended goes.
		for wait := 20 * time.Millisecond; jobProcesses(watch) > 0; wait = min(2*wait, 500*time.Millisecond) {
			time.Sleep(wait)
		}
		windows.CloseHandle(watch)
		close(p.done)
	}()
	return p, nil
}

// jobAccounting is JOBOBJECT_BASIC_ACCOUNTING_INFORMATION.
type jobAccounting struct {
	TotalUserTime, TotalKernelTime, ThisPeriodTotalUserTime, ThisPeriodTotalKernelTime int64
	TotalPageFaultCount, TotalProcesses, ActiveProcesses, TotalTerminatedProcesses     uint32
}

// jobProcesses is how many processes are running in job (none when that
// cannot be known).
func jobProcesses(job windows.Handle) uint32 {
	var a jobAccounting
	if err := windows.QueryInformationJobObject(job, windows.JobObjectBasicAccountingInformation, uintptr(unsafe.Pointer(&a)), uint32(unsafe.Sizeof(a)), nil); err != nil {
		return 0
	}
	return a.ActiveProcesses
}

// runBrowser runs the browser with its stderr to log until no process of
// it is left, or until ctx ends, which ends them all.
func runBrowser(ctx context.Context, path string, args []string, log io.Writer) error {
	p, err := startBrowserLog(path, args, log)
	if err != nil {
		return err
	}
	defer p.kill() // the job's handle: nothing is left in it by then
	select {
	case <-p.done:
		return p.err
	case <-ctx.Done():
		p.kill()
		<-p.done
		if p.err == nil {
			return ctx.Err()
		}
		return p.err
	}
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

// kill ends the browser and every process it started. It does not wait for
// them to be gone: done is closed when the browser is.
func (p *browserProc) kill() {
	p.once.Do(func() {
		windows.TerminateJobObject(p.job, 1)
		windows.CloseHandle(p.job)
	})
}
