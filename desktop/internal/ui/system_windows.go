//go:build windows

package ui

import (
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

const createNoWindow = 0x08000000

// hideConsole starts a console program without a console window.
func hideConsole(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= createNoWindow
	cmd.SysProcAttr.HideWindow = true
}

// setRawArgs gives a program its command line as written (explorer's
// /select,"path" is not quoted the usual way).
func setRawArgs(cmd *exec.Cmd, line string) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CmdLine = syscall.EscapeArg(cmd.Path) + " " + line
}

// shellOpen opens a file or folder in its app, as a double click does.
func shellOpen(p string) error {
	verb, _ := windows.UTF16PtrFromString("open")
	file, err := windows.UTF16PtrFromString(p)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, file, nil, nil, windows.SW_SHOWNORMAL)
}

// The taskbar button's progress (ITaskbarList3): working shows a moving
// bar, a session that needs you a full yellow one.
var (
	clsidTaskbarList = windows.GUID{Data1: 0x56FDF344, Data2: 0xFD6D, Data3: 0x11d0, Data4: [8]byte{0x95, 0x8A, 0x00, 0x60, 0x97, 0xC9, 0xA0, 0x90}}
	iidTaskbarList3  = windows.GUID{Data1: 0xea1afb91, Data2: 0x9e28, Data3: 0x4b86, Data4: [8]byte{0x90, 0xe9, 0x9e, 0x9f, 0x8a, 0x5e, 0xef, 0xaf}}
	ole32            = windows.NewLazySystemDLL("ole32.dll")
	coCreateInstance = ole32.NewProc("CoCreateInstance")
	taskbarList      unsafe.Pointer
)

const (
	tbpfNoProgress    = 0x0
	tbpfIndeterminate = 0x1
	tbpfPaused        = 0x8
	clsctxInproc      = 0x1
)

// vcall calls method n of a COM object.
func vcall(obj unsafe.Pointer, n int, args ...uintptr) uintptr {
	vtbl := *(*unsafe.Pointer)(obj)
	fn := *(*uintptr)(unsafe.Add(vtbl, uintptr(n)*unsafe.Sizeof(uintptr(0))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{uintptr(obj)}, args...)...)
	return r
}

// setTaskbar shows a state on the window's taskbar button: taskbarNone,
// taskbarWorking or taskbarNeedsYou. It runs on the window's thread.
func setTaskbar(hwnd uintptr, state int) {
	if hwnd == 0 {
		return
	}
	if taskbarList == nil {
		var obj unsafe.Pointer
		r, _, _ := coCreateInstance.Call(uintptr(unsafe.Pointer(&clsidTaskbarList)), 0, clsctxInproc,
			uintptr(unsafe.Pointer(&iidTaskbarList3)), uintptr(unsafe.Pointer(&obj)))
		if r != 0 || obj == nil {
			return
		}
		if vcall(obj, 3) != 0 { // HrInit
			return
		}
		taskbarList = obj
	}
	switch state {
	case taskbarWorking:
		vcall(taskbarList, 10, hwnd, tbpfIndeterminate) // SetProgressState
	case taskbarNeedsYou:
		vcall(taskbarList, 10, hwnd, tbpfPaused)
		vcall(taskbarList, 9, hwnd, 100, 100) // SetProgressValue: full
	default:
		vcall(taskbarList, 10, hwnd, tbpfNoProgress)
	}
}
