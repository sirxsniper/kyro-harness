package tui

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// consoleFontInfoEx is CONSOLE_FONT_INFOEX.
type consoleFontInfoEx struct {
	size       uint32
	font       uint32
	fontSize   [2]int16
	fontFamily uint32
	fontWeight uint32
	faceName   [32]uint16
}

var procGetCurrentConsoleFontEx = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetCurrentConsoleFontEx")

// consoleFontFace is the font the console host draws this program's output
// with ("" when the output is no console, or it cannot be read).
func consoleFontFace() string {
	if procGetCurrentConsoleFontEx.Find() != nil {
		return ""
	}
	h, err := windows.GetStdHandle(windows.STD_OUTPUT_HANDLE)
	if err != nil || h == windows.InvalidHandle || h == 0 {
		return ""
	}
	var info consoleFontInfoEx
	info.size = uint32(unsafe.Sizeof(info))
	if r, _, _ := procGetCurrentConsoleFontEx.Call(uintptr(h), 0, uintptr(unsafe.Pointer(&info))); r == 0 {
		return ""
	}
	return windows.UTF16ToString(info.faceName[:])
}
