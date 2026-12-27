//go:build windows

package main

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// firstBox asks whether to install, with what the install adds and the
// update check: a task dialog with a "Check for updates" tick (check is
// how it starts) and the privacy policy as a link. Where no task dialog
// can be shown, two message boxes ask the same. install is false when
// the user cancelled.
func firstBox(t Target, p Payload, o Options, check bool) (install, checkUpdates bool) {
	have := exists(filepath.Join(t.Desktop, AppName+".lnk"))
	user := os.Getenv("USERNAME")
	title := AppName + " Setup"
	ins, changes, updates := firstBoxText(p.Version, user, t.Dir, o.Desktop, have, "untick Check for updates below",
		func(text, url string) string { return `<a href="` + url + `">` + text + `</a>` })
	if pressed, ticked, ok := taskDialog(title, ins, changes+"\n\n"+updates, "Install", "Check for updates", check); ok {
		return pressed == idOK, ticked
	}
	ins, changes, updates = firstBoxText(p.Version, user, t.Dir, o.Desktop, have, "answer No to the next question",
		func(text, url string) string { return text + ": " + url })
	if box(ins+"\n\n"+changes+"\n\n"+updates, title, windows.MB_OKCANCEL|windows.MB_ICONQUESTION) != idOK {
		return false, check
	}
	def := uint32(windows.MB_DEFBUTTON1)
	if !check {
		def = windows.MB_DEFBUTTON2
	}
	return true, box("Check for updates?\n\n"+AppName+" asks GitHub whether a newer version is out, a minute after it starts and then every two hours. You can change this later in Settings › Updates and about.",
		title, windows.MB_YESNO|windows.MB_ICONQUESTION|def) == idYes
}

var (
	comctl32               = windows.NewLazySystemDLL("comctl32.dll")
	procTaskDialogIndirect = comctl32.NewProc("TaskDialogIndirect")
	shell32                = windows.NewLazySystemDLL("shell32.dll")
	procExtractIconExW     = shell32.NewProc("ExtractIconExW")
	user32                 = windows.NewLazySystemDLL("user32.dll")
	procDestroyIcon        = user32.NewProc("DestroyIcon")
)

// Task dialog values (commctrl.h).
const (
	tdfEnableHyperlinks        = 0x0001
	tdfUseHiconMain            = 0x0002
	tdfAllowDialogCancellation = 0x0008
	tdfVerificationFlagChecked = 0x0100
	tdcbfCancelButton          = 0x0008
	tdnHyperlinkClicked        = 3
	tdInformationIcon          = 0xFFFD // MAKEINTRESOURCEW(-3)
)

// taskDialog shows a task dialog (Common Controls 6, which the setup's
// manifest asks for) with one button of its own (button, as IDOK) and
// Cancel, a tick under them (verify, ticked at first when checked), the
// app's icon and links in content that open in the browser. ok is false
// when no task dialog could be shown.
func taskDialog(title, instruction, content, button, verify string, checked bool) (pressed int32, ticked, ok bool) {
	if procTaskDialogIndirect.Find() != nil {
		return 0, false, false // Common Controls 5: no task dialogs
	}
	var pin runtime.Pinner
	defer pin.Unpin()
	str := func(s string) uint64 {
		p, err := windows.UTF16PtrFromString(s)
		if err != nil {
			p, _ = windows.UTF16PtrFromString(strings.ReplaceAll(s, "\x00", ""))
		}
		pin.Pin(p)
		return uint64(uintptr(unsafe.Pointer(p)))
	}
	// TASKDIALOG_BUTTON and TASKDIALOGCONFIG are packed to 1 byte
	// (commctrl.h's pshpack1), so they are written byte by byte: 64-bit
	// Windows, 12 and 160 bytes.
	btn := make([]byte, 12)
	pin.Pin(&btn[0])
	binary.LittleEndian.PutUint32(btn[0:], idOK)
	binary.LittleEndian.PutUint64(btn[4:], str(button))

	flags := uint32(tdfEnableHyperlinks | tdfAllowDialogCancellation)
	if checked {
		flags |= tdfVerificationFlagChecked
	}
	icon := uint64(tdInformationIcon)
	if h := appIcon(); h != 0 {
		defer procDestroyIcon.Call(h)
		flags |= tdfUseHiconMain
		icon = uint64(h)
	}
	cfg := make([]byte, 160)
	le := binary.LittleEndian
	le.PutUint32(cfg[0:], 160)                    // cbSize
	le.PutUint32(cfg[20:], flags)                 // dwFlags
	le.PutUint32(cfg[24:], tdcbfCancelButton)     // dwCommonButtons
	le.PutUint64(cfg[28:], str(title))            // pszWindowTitle
	le.PutUint64(cfg[36:], icon)                  // hMainIcon / pszMainIcon
	le.PutUint64(cfg[44:], str(instruction))      // pszMainInstruction
	le.PutUint64(cfg[52:], str(content))          // pszContent
	le.PutUint32(cfg[60:], 1)                     // cButtons
	le.PutUint64(cfg[64:], uint64(ptr(&btn[0])))  // pButtons
	le.PutUint32(cfg[72:], idOK)                  // nDefaultButton
	le.PutUint64(cfg[92:], str(verify))           // pszVerificationText
	le.PutUint64(cfg[140:], uint64(linkOpener())) // pfCallback
	le.PutUint32(cfg[156:], 280)                  // cxWidth, in dialog units: the folder on one line

	var answer, tick int32
	hr, _, _ := procTaskDialogIndirect.Call(uintptr(unsafe.Pointer(&cfg[0])), uintptr(unsafe.Pointer(&answer)), 0, uintptr(unsafe.Pointer(&tick)))
	if int32(hr) < 0 {
		logLine("the task dialog failed: 0x" + strconv.FormatUint(uint64(uint32(hr)), 16))
		return 0, false, false
	}
	return answer, tick != 0, true
}

func ptr(b *byte) uintptr { return uintptr(unsafe.Pointer(b)) }

// appIcon is the setup's own icon (the app's), large; 0 when it has none
// (a test build).
func appIcon() uintptr {
	self, err := os.Executable()
	if err != nil {
		return 0
	}
	p, err := windows.UTF16PtrFromString(self)
	if err != nil {
		return 0
	}
	var large uintptr
	procExtractIconExW.Call(uintptr(unsafe.Pointer(p)), 0, uintptr(unsafe.Pointer(&large)), 0, 1)
	return large
}

// linkOpener is the task dialog's callback: a link clicked opens in the
// browser (https only: the links are the setup's own).
var linkOpener = sync.OnceValue(func() uintptr {
	return windows.NewCallback(func(hwnd, msg, wParam, lParam, data uintptr) uintptr {
		if msg != tdnHyperlinkClicked || lParam == 0 {
			return 0
		}
		url := windows.UTF16PtrToString(*(**uint16)(unsafe.Pointer(&lParam)))
		if strings.HasPrefix(url, "https://") {
			verb, _ := windows.UTF16PtrFromString("open")
			target, _ := windows.UTF16PtrFromString(url)
			windows.ShellExecute(windows.Handle(hwnd), verb, target, nil, nil, windows.SW_SHOWNORMAL)
		}
		return 0
	})
})
