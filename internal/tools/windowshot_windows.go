package tools

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32                           = windows.NewLazySystemDLL("user32.dll")
	gdi32                            = windows.NewLazySystemDLL("gdi32.dll")
	procPrintWindow                  = user32.NewProc("PrintWindow")
	procGetWindowRect                = user32.NewProc("GetWindowRect")
	procGetWindowTextW               = user32.NewProc("GetWindowTextW")
	procIsIconic                     = user32.NewProc("IsIconic")
	procGetDC                        = user32.NewProc("GetDC")
	procReleaseDC                    = user32.NewProc("ReleaseDC")
	procSetThreadDpiAwarenessContext = user32.NewProc("SetThreadDpiAwarenessContext")
	procCreateCompatibleDC           = gdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBitmap       = gdi32.NewProc("CreateCompatibleBitmap")
	procSelectObject                 = gdi32.NewProc("SelectObject")
	procDeleteObject                 = gdi32.NewProc("DeleteObject")
	procDeleteDC                     = gdi32.NewProc("DeleteDC")
	procGetDIBits                    = gdi32.NewProc("GetDIBits")
)

// windowShotsNeed says what a window shot needs that is not here.
func windowShotsNeed() string { return "Windows' own window capture failed" }

// procParents is every process's parent, by PID.
func procParents() (map[int]int, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snap)
	out := map[int]int{}
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		out[int(e.ProcessID)] = int(e.ParentProcessID)
	}
	return out, nil
}

// bornAfter reports whether child started after parent: Windows reuses the
// number of a process that ended, so a process whose parent number is a
// job's may be older than the job, and none of its.
func bornAfter(child, parent int) bool {
	c, ok1 := procStart(child)
	p, ok2 := procStart(parent)
	return ok1 && ok2 && c >= p
}

func procStart(pid int) (int64, bool) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return 0, false
	}
	defer windows.CloseHandle(h)
	var made, ended, kernel, user windows.Filetime
	if windows.GetProcessTimes(h, &made, &ended, &kernel, &user) != nil {
		return 0, false
	}
	return made.Nanoseconds(), true
}

type winRect struct{ Left, Top, Right, Bottom int32 }

// A window search: EnumWindows calls enumWindow for each window, which
// keeps the largest visible one of the processes pids whose title holds
// want. Go keeps every callback it makes for good, and a program may make
// only so many, so there is one, made once, and one search at a time.
var (
	searchMu   sync.Mutex
	search     windowSearch
	enumWindow = syscall.NewCallback(func(h windows.HWND, _ uintptr) uintptr {
		search.look(h)
		return 1
	})
)

type windowSearch struct {
	pids  map[int]bool
	want  string
	best  windows.HWND
	title string
	area  int64
}

// largestWindow is the largest visible window of the processes pids whose
// title holds want ("" for any; in lower case), and its title; 0 for none.
func largestWindow(pids map[int]bool, want string) (windows.HWND, string) {
	searchMu.Lock()
	defer searchMu.Unlock()
	search = windowSearch{pids: pids, want: want}
	windows.EnumWindows(enumWindow, nil)
	best, title := search.best, search.title
	search = windowSearch{}
	return best, title
}

// look weighs one window for the search.
func (s *windowSearch) look(h windows.HWND) {
	var pid uint32
	if _, err := windows.GetWindowThreadProcessId(h, &pid); err != nil || !s.pids[int(pid)] || !windows.IsWindowVisible(h) {
		return
	}
	if iconic, _, _ := procIsIconic.Call(uintptr(h)); iconic != 0 {
		return
	}
	var r winRect
	if ok, _, _ := procGetWindowRect.Call(uintptr(h), uintptr(unsafe.Pointer(&r))); ok == 0 {
		return
	}
	area := int64(r.Right-r.Left) * int64(r.Bottom-r.Top)
	buf := make([]uint16, 512)
	n, _, _ := procGetWindowTextW.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	name := windows.UTF16ToString(buf[:n])
	if area <= 0 || s.want != "" && !strings.Contains(strings.ToLower(name), s.want) {
		return
	}
	if area > s.area {
		s.best, s.title, s.area = h, name, area
	}
}

// captureWindow pictures the largest visible window of the processes pids
// whose title holds title ("" for any), with Windows' own PrintWindow: the
// window as it draws itself, whatever covers it.
func captureWindow(ctx context.Context, pids map[int]bool, title string) (shotWindow, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if procSetThreadDpiAwarenessContext.Find() == nil {
		// Its real pixels, not the ones a program unaware of the screen's
		// scale is told of.
		old, _, _ := procSetThreadDpiAwarenessContext.Call(^uintptr(3)) // per monitor v2 (-4)
		if old != 0 {
			defer procSetThreadDpiAwarenessContext.Call(old)
		}
	}
	best, bestTitle := largestWindow(pids, strings.ToLower(strings.TrimSpace(title)))
	if best == 0 {
		return shotWindow{}, errNoWindow
	}
	if ctx.Err() != nil {
		return shotWindow{}, ctx.Err()
	}
	var r winRect
	procGetWindowRect.Call(uintptr(best), uintptr(unsafe.Pointer(&r)))
	w, h := int(r.Right-r.Left), int(r.Bottom-r.Top)
	if w <= 0 || h <= 0 || w > 16384 || h > 16384 {
		return shotWindow{}, errors.New("the window has no size Kyro can picture")
	}
	screen, _, _ := procGetDC.Call(0)
	if screen == 0 {
		return shotWindow{}, errors.New("no screen to draw on (is this a session with a desktop?)")
	}
	defer procReleaseDC.Call(0, screen)
	mem, _, _ := procCreateCompatibleDC.Call(screen)
	if mem == 0 {
		return shotWindow{}, errors.New("no memory to draw the window in")
	}
	defer procDeleteDC.Call(mem)
	bmp, _, _ := procCreateCompatibleBitmap.Call(screen, uintptr(w), uintptr(h))
	if bmp == 0 {
		return shotWindow{}, errors.New("no memory to draw the window in")
	}
	defer procDeleteObject.Call(bmp)
	old, _, _ := procSelectObject.Call(mem, bmp)
	const fullContent = 2 // PW_RENDERFULLCONTENT: what a GPU draws too
	if ok, _, _ := procPrintWindow.Call(uintptr(best), mem, fullContent); ok == 0 {
		if ok, _, _ := procPrintWindow.Call(uintptr(best), mem, 0); ok == 0 {
			procSelectObject.Call(mem, old)
			return shotWindow{}, errors.New("Windows would not draw the window")
		}
	}
	procSelectObject.Call(mem, old)
	type bitmapInfoHeader struct {
		Size                        uint32
		Width, Height               int32
		Planes, BitCount            uint16
		Compression, SizeImage      uint32
		XPerMeter, YPerMeter        int32
		ColorsUsed, ColorsImportant uint32
	}
	info := struct {
		Header bitmapInfoHeader
		Colors [4]uint32
	}{Header: bitmapInfoHeader{Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32}} // top-down, BI_RGB
	info.Header.Size = uint32(unsafe.Sizeof(info.Header))
	pix := make([]byte, w*h*4)
	if n, _, _ := procGetDIBits.Call(mem, bmp, 0, uintptr(h), uintptr(unsafe.Pointer(&pix[0])), uintptr(unsafe.Pointer(&info)), 0); n == 0 {
		return shotWindow{}, errors.New("the window's picture could not be read")
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = pix[i+2], pix[i+1], pix[i], 255 // BGRA to RGBA
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		return shotWindow{}, err
	}
	return shotWindow{PNG: b.Bytes(), Title: bestTitle, W: w, H: h}, nil
}
