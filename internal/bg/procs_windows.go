//go:build windows

package bg

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

const caseless = true

// Processes lists the processes on this computer: every one the system's
// snapshot names, with its program file and creation time when it can be
// opened with this user's rights, and its program file alone when it cannot.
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
			var other bool
			p.Image, p.Created, other, p.Err = inspectOwned(p.PID)
			if other {
				continue // another user's: never looked at (kyro --kill run as SYSTEM)
			}
			if p.Image == "" && errors.Is(p.Err, ErrNotOurs) {
				p.Image = imageUnopened(p.PID)
			}
		}
		out = append(out, p)
	}
	return out, nil
}

// imageUnopened is the program file of a process that cannot be opened from
// here (run as administrator), which the system names without opening it:
// "" when it does not.
func imageUnopened(pid int) string {
	buf := make([]uint16, 1024)
	q := struct { // SYSTEM_PROCESS_ID_INFORMATION
		pid  uintptr
		name windows.NTUnicodeString
	}{uintptr(pid), windows.NTUnicodeString{MaximumLength: uint16(len(buf) * 2), Buffer: &buf[0]}}
	if err := windows.NtQuerySystemInformation(windows.SystemProcessIdInformation, unsafe.Pointer(&q), uint32(unsafe.Sizeof(q)), nil); err != nil {
		return ""
	}
	return drivePath(q.name.String())
}

// drivePath is a system path (\Device\HarddiskVolume3\…) with its drive
// letter, or in the form that opens without one.
func drivePath(dev string) string {
	if dev == "" {
		return ""
	}
	drives, _ := windows.GetLogicalDrives()
	for i := 0; i < 26; i++ {
		if drives&(1<<i) == 0 {
			continue
		}
		drive := string(rune('A'+i)) + ":"
		name, err := windows.UTF16PtrFromString(drive)
		if err != nil {
			continue
		}
		var to [512]uint16
		if n, err := windows.QueryDosDevice(name, &to[0], uint32(len(to))); err != nil || n == 0 {
			continue
		}
		if rest, ok := strings.CutPrefix(dev, windows.UTF16ToString(to[:])+`\`); ok {
			return drive + `\` + rest
		}
	}
	return `\?\GLOBALROOT` + dev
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

// inspectOwned is inspect for the process list: other is set for a process
// that runs as another user (its token names another account). One whose
// token cannot be read (run as administrator, from a normal terminal) is
// kept, with ErrNotOurs.
func inspectOwned(pid int) (image, created string, other bool, err error) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return "", "", false, openErr(err)
	}
	defer windows.CloseHandle(h)
	image, created, err = handleInfo(h)
	if oerr := ownerOK(h); oerr != nil {
		if errors.Is(oerr, errOtherUser) {
			return image, created, true, oerr
		}
		if err == nil {
			err = oerr
		}
	}
	return image, created, false, err
}

// errOtherUser is a process whose token names another account.
var errOtherUser = fmt.Errorf("%w: it runs as another user", ErrNotOurs)

// ownerOK checks that the process behind h runs as this process's user,
// from its token: ErrNotOurs when its token cannot be read, errOtherUser
// when it names another account.
func ownerOK(h windows.Handle) error {
	var tok windows.Token
	if err := windows.OpenProcessToken(h, windows.TOKEN_QUERY, &tok); err != nil {
		return ErrNotOurs
	}
	defer tok.Close()
	tu, err := tok.GetTokenUser()
	if err != nil {
		return ErrNotOurs
	}
	me, err := selfSID()
	if err != nil {
		return err
	}
	if !windows.EqualSid(tu.User.Sid, me) {
		return errOtherUser
	}
	return nil
}

var (
	selfOnce sync.Once
	selfSid  *windows.SID
	selfErr  error
)

// selfSID is the account this process runs as.
func selfSID() (*windows.SID, error) {
	selfOnce.Do(func() {
		tu, err := windows.GetCurrentProcessToken().GetTokenUser()
		if err != nil {
			selfErr = err
			return
		}
		selfSid, selfErr = tu.User.Sid.Copy()
	})
	return selfSid, selfErr
}

// OwnedByMe checks that process pid runs as this user: ErrNotOurs when it
// does not, or when that cannot be told from here.
func OwnedByMe(pid int) error {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return openErr(err)
	}
	defer windows.CloseHandle(h)
	return ownerOK(h)
}

// stillActive is GetExitCodeProcess's code for a process that runs.
const stillActive = 259

// handleInfo reads a process's program file and creation time through h.
// A process that has ended is no process, even while another program holds
// a handle to it (a Git Bash or Cygwin program keeps one to its parent):
// its object stays, with its creation time, after it ended.
func handleInfo(h windows.Handle) (image, created string, err error) {
	var code uint32
	if err := windows.GetExitCodeProcess(h, &code); err == nil && code != stillActive {
		return "", "", ErrNoProcess
	}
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
