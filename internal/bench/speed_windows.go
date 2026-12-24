//go:build windows

package bench

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
	"unsafe"

	"github.com/charmbracelet/x/ansi"
	"golang.org/x/sys/windows"
)

// screenAvailable reports whether the screen can be measured here: a
// pseudo console (ConPTY) is made for each run, and screenRun says when
// this Windows has none.
func screenAvailable() error { return nil }

// screenRun starts exe in a pseudo console (ConPTY, as Windows Terminal
// gives a program) and times the start screen. With exe "" it times the
// console itself: cmd prints the marker straight away. answer makes the
// console reply to Kyro's colour and cursor questions, as a terminal does,
// where the console passes the questions on.
func screenRun(ctx context.Context, exe, dir, home string, idle time.Duration, answer bool) (screenResult, error) {
	var res screenResult
	// The console's input and output: the program reads inR and writes
	// outW through the console; this side writes inW and reads outR.
	var inR, inW, outR, outW windows.Handle
	if err := windows.CreatePipe(&inR, &inW, nil, 0); err != nil {
		return res, err
	}
	if err := windows.CreatePipe(&outR, &outW, nil, 0); err != nil {
		windows.CloseHandle(inR)
		windows.CloseHandle(inW)
		return res, err
	}
	var pty windows.Handle
	err := windows.CreatePseudoConsole(windows.Coord{X: 120, Y: 40}, inR, outW, 0, &pty)
	windows.CloseHandle(inR) // the console holds its own copies
	windows.CloseHandle(outW)
	if err != nil {
		windows.CloseHandle(inW)
		windows.CloseHandle(outR)
		return res, fmt.Errorf("this Windows has no pseudo console: %w", err)
	}
	in, out := os.NewFile(uintptr(inW), "console-in"), os.NewFile(uintptr(outR), "console-out")
	// The program is ended first, then the console, then the pipes: the
	// reader of out ends with them.
	defer windows.ClosePseudoConsole(pty)
	defer in.Close()
	defer out.Close()

	attrs, err := windows.NewProcThreadAttributeList(1)
	if err != nil {
		return res, err
	}
	defer attrs.Delete()
	// The attribute's value is the console handle itself, passed where a
	// pointer goes.
	if err := attrs.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, *(*unsafe.Pointer)(unsafe.Pointer(&pty)), unsafe.Sizeof(pty)); err != nil {
		return res, err
	}
	si := &windows.StartupInfoEx{ProcThreadAttributeList: attrs.List()}
	si.Cb = uint32(unsafe.Sizeof(*si))
	// With this process's own standard handles redirected (a pipe, a
	// file), CreateProcess would duplicate them into the program, which
	// would then write past the console. Null handles are replaced by the
	// program's own console's.
	si.Flags = windows.STARTF_USESTDHANDLES

	cmdline := windows.ComposeCommandLine([]string{exe})
	if exe == "" {
		shell := os.Getenv("ComSpec")
		if shell == "" {
			shell = "cmd.exe"
		}
		cmdline = windows.ComposeCommandLine([]string{shell, "/d", "/q", "/c", "echo " + startMarker})
	}
	env := append(withoutVar(os.Environ(), "KYRO_HOME"), "KYRO_HOME="+home, "TERM=xterm-256color", "COLORTERM=truecolor")
	cmd16, err := windows.UTF16PtrFromString(cmdline)
	if err != nil {
		return res, err
	}
	dir16, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return res, err
	}
	var pi windows.ProcessInformation
	start := time.Now()
	if err := windows.CreateProcess(nil, cmd16, nil, nil, false, windows.CREATE_UNICODE_ENVIRONMENT|windows.EXTENDED_STARTUPINFO_PRESENT, envBlock(env), dir16, &si.StartupInfo, &pi); err != nil {
		return res, fmt.Errorf("cannot start %s: %w", cmdline, err)
	}
	windows.CloseHandle(pi.Thread)
	defer windows.CloseHandle(pi.Process)
	defer windows.TerminateProcess(pi.Process, 0)

	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	found := make(chan struct{})
	go func() {
		var seen bytes.Buffer
		buf := make([]byte, 32<<10)
		var once, osc, dsr bool
		for {
			n, err := out.Read(buf)
			if n > 0 {
				if seen.Len() == 0 {
					res.firstByte = ms(time.Since(start))
				}
				seen.Write(buf[:n])
				if answer {
					if !osc && bytes.Contains(seen.Bytes(), []byte("\x1b]11;?")) {
						osc = true
						in.WriteString("\x1b]11;rgb:1c1c/1c1c/1c1c\x1b\\")
					}
					if !dsr && bytes.Contains(seen.Bytes(), []byte("\x1b[6n")) {
						dsr = true
						in.WriteString("\x1b[1;1R")
					}
				}
				// The console draws the screen anew, with its own
				// sequences between the words: the text alone is searched.
				if !once && strings.Contains(ansi.Strip(seen.String()), startMarker) {
					once = true
					res.frame = ms(time.Since(start))
					close(found)
				}
			}
			if err != nil {
				return
			}
		}
	}()
	select {
	case <-found:
	case <-cctx.Done():
		return res, errors.New("the start screen did not appear within 20 seconds")
	}
	if idle > 0 && exe != "" {
		select {
		case <-time.After(idle):
		case <-ctx.Done():
			return res, ctx.Err()
		}
		res.rssKB, res.peakKB = memoryOfProcess(pi.Process)
	}
	return res, nil
}

// envBlock is env as CreateProcess takes it: each entry in UTF-16 ending in
// a zero, and a zero after the last.
func envBlock(env []string) *uint16 {
	var b []uint16
	for _, e := range env {
		u, err := windows.UTF16FromString(e)
		if err != nil {
			continue
		}
		b = append(b, u...)
	}
	b = append(b, 0)
	return &b[0]
}

var (
	kernel32                 = windows.NewLazySystemDLL("kernel32.dll")
	procGetProcessMemoryInfo = kernel32.NewProc("K32GetProcessMemoryInfo")
)

// processMemoryCounters is PROCESS_MEMORY_COUNTERS.
type processMemoryCounters struct {
	CB                         uint32
	PageFaultCount             uint32
	PeakWorkingSetSize         uintptr
	WorkingSetSize             uintptr
	QuotaPeakPagedPoolUsage    uintptr
	QuotaPagedPoolUsage        uintptr
	QuotaPeakNonPagedPoolUsage uintptr
	QuotaNonPagedPoolUsage     uintptr
	PagefileUsage              uintptr
	PeakPagefileUsage          uintptr
}

// memoryOfProcess reads a process's working set and its peak, in KB (0, 0
// when the system will not say).
func memoryOfProcess(h windows.Handle) (rss, peak int) {
	var mc processMemoryCounters
	mc.CB = uint32(unsafe.Sizeof(mc))
	r, _, _ := procGetProcessMemoryInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&mc)), uintptr(mc.CB))
	if r == 0 {
		return 0, 0
	}
	return int(mc.WorkingSetSize / 1024), int(mc.PeakWorkingSetSize / 1024)
}
