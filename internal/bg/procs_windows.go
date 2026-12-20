//go:build windows

package bg

import (
	"errors"
	"strconv"
	"unsafe"

	"golang.org/x/sys/windows"
)

const caseless = true

// Processes lists the processes on this computer: every one the system's
// snapshot names, with its program file and creation time when it can be
// opened with this user's rights.
func Processes() ([]Proc, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	var out []Proc
	for err = windows.Process32First(snap, &pe); err == nil; err = windows.Process32Next(snap, &pe) {
		p := Proc{PID: int(pe.ProcessID), PPID: int(pe.ParentProcessID), Name: windows.UTF16ToString(pe.ExeFile[:])}
		if p.PID != 0 {
			p.Image, p.Created, p.Err = inspect(p.PID)
		}
		out = append(out, p)
	}
	return out, nil
}

// inspect opens pid to read its program file and creation time.
func inspect(pid int) (image, created string, err error) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return "", "", openErr(err)
	}
	defer windows.CloseHandle(h)
	return handleInfo(h)
}

// handleInfo reads a process's program file and creation time through h.
func handleInfo(h windows.Handle) (image, created string, err error) {
	var ct, et, kt, ut windows.Filetime
	if err := windows.GetProcessTimes(h, &ct, &et, &kt, &ut); err != nil {
		return "", "", err
	}
	created = strconv.FormatUint(uint64(ct.HighDateTime)<<32|uint64(ct.LowDateTime), 10)
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return "", created, err
	}
	return windows.UTF16ToString(buf[:n]), created, nil
}

// openErr says why a process cannot be opened from here.
func openErr(err error) error {
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return ErrNoProcess
	}
	if errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return ErrNotOurs
	}
	return err
}

// CreatedOf is the creation time of process pid.
func CreatedOf(pid int) (string, error) {
	_, c, err := inspect(pid)
	if c != "" {
		return c, nil
	}
	return "", err
}

// ImageOf is the program file process pid runs, the file to read to prove
// what it is.
func ImageOf(pid int) (string, error) {
	img, _, err := inspect(pid)
	return img, err
}

// SelfCreated is this process's own creation time.
func SelfCreated() string {
	c, _ := handleInfoCreated(windows.CurrentProcess())
	return c
}

func handleInfoCreated(h windows.Handle) (string, error) {
	var ct, et, kt, ut windows.Filetime
	if err := windows.GetProcessTimes(h, &ct, &et, &kt, &ut); err != nil {
		return "", err
	}
	return strconv.FormatUint(uint64(ct.HighDateTime)<<32|uint64(ct.LowDateTime), 10), nil
}
