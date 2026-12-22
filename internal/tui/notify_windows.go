package tui

import (
	"runtime"
	"sync/atomic"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

// A notification on Windows comes from an icon in the notification area:
// Shell_NotifyIconW, which every Windows has. The text is handed over as
// data; no script and no other program runs, so no window can flash up.

// noticeMost is how long the icon stays when you do not come back to Kyro.
// It goes as soon as you do (endNotice), and Windows takes the notification
// away with it: with the screen locked the notification shows only when you
// are back, so an icon gone too early would lose it.
const noticeMost = 8 * time.Hour

// notifyIconData is NOTIFYICONDATAW.
type notifyIconData struct {
	size            uint32
	hwnd            uintptr
	id              uint32
	flags           uint32
	callbackMessage uint32
	icon            uintptr
	tip             [128]uint16
	state           uint32
	stateMask       uint32
	info            [256]uint16
	version         uint32
	infoTitle       [64]uint16
	infoFlags       uint32
	guid            windows.GUID
	balloonIcon     uintptr
}

const (
	nimAdd, nimDelete = 0, 2

	nifIcon, nifTip, nifInfo = 0x2, 0x4, 0x10

	// No sound (the terminal bell has rung), and none at all in quiet hours.
	niifNoSound, niifRespectQuietTime = 0x10, 0x80

	hwndMessage    = ^uintptr(2) // -3: a window that never shows
	idiApplication = 32512
)

var (
	user32              = windows.NewLazySystemDLL("user32.dll")
	procCreateWindowEx  = user32.NewProc("CreateWindowExW")
	procDestroyWindow   = user32.NewProc("DestroyWindow")
	procLoadIcon        = user32.NewProc("LoadIconW")
	procShellNotifyIcon = windows.NewLazySystemDLL("shell32.dll").NewProc("Shell_NotifyIconW")
	noticeWindow        atomic.Uintptr // the icon's window, while it is there
)

// shellNotify is Shell_NotifyIconW. A variable so tests can see what it is
// given without a desktop.
var shellNotify = func(message uintptr, d *notifyIconData) bool {
	if procShellNotifyIcon.Find() != nil {
		return false
	}
	r, _, _ := procShellNotifyIcon.Call(message, uintptr(unsafe.Pointer(d)))
	return r != 0
}

// shownNotice is one notification: closing done takes it away, and gone closes
// when it is.
type shownNotice struct{ done, gone chan struct{} }

// noticeNow is the notification there is, nil for none. Who takes it out of
// here closes its done.
var noticeNow atomic.Pointer[shownNotice]

// windowsNotice shows a notification, in the place of the one before it, and
// returns at once.
func windowsNotice(title, body string) {
	n := &shownNotice{make(chan struct{}), make(chan struct{})}
	if old := noticeNow.Swap(n); old != nil {
		close(old.done)
	}
	go func() {
		defer close(n.gone)
		// A window belongs to the thread that made it.
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		class, _ := windows.UTF16PtrFromString("STATIC")
		w, _, _ := procCreateWindowEx.Call(0, uintptr(unsafe.Pointer(class)), 0, 0, 0, 0, 0, 0, hwndMessage, 0, 0, 0)
		if w == 0 {
			return
		}
		defer procDestroyWindow.Call(w)
		d := noticeData(w, title, body)
		d.icon, _, _ = procLoadIcon.Call(0, idiApplication)
		if !shellNotify(nimAdd, d) {
			return // no desktop to show it on
		}
		select {
		case <-n.done:
		case <-time.After(noticeMost):
		}
		shellNotify(nimDelete, d)
	}()
}

// endNotice takes the notification away, if there is one: you are back at
// Kyro, or Kyro ends, which waits a moment for it, as Windows keeps the icon
// of a program that ended until the mouse passes over it.
func endNotice(wait time.Duration) {
	n := noticeNow.Swap(nil)
	if n == nil {
		return
	}
	close(n.done)
	if wait > 0 {
		select {
		case <-n.gone:
		case <-time.After(wait):
		}
	}
}

func noticeData(w uintptr, title, body string) *notifyIconData {
	d := &notifyIconData{hwnd: w, id: 1, flags: nifIcon | nifTip | nifInfo, infoFlags: niifNoSound | niifRespectQuietTime}
	d.size = uint32(unsafe.Sizeof(*d))
	if body == "" {
		body = " " // without text Windows shows nothing
	}
	fitUTF16(d.tip[:], title) // what the mouse on the icon says
	fitUTF16(d.infoTitle[:], title)
	fitUTF16(d.info[:], body)
	return d
}

// fitUTF16 puts s in a field of fixed size, which ends in a zero; what does
// not fit ends in "…". A character is never cut in half.
func fitUTF16(field []uint16, s string) {
	var out []uint16
	for _, r := range s {
		if r != 0 {
			out = utf16.AppendRune(out, r)
		}
	}
	if room := len(field) - 1; len(out) > room {
		cut := room - 1
		if utf16.IsSurrogate(rune(out[cut])) && out[cut] >= 0xDC00 {
			cut--
		}
		out = append(out[:cut], '…')
	}
	copy(field, out)
}
