//go:build windows

package ui

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/png"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Capture part of the screen: Windows' own snipping (ms-screenclip:) puts
// the part chosen on the clipboard; the window waits for it there (looking
// only while it waits, every 200 ms) and attaches it as a PNG.

var (
	user32                         = windows.NewLazySystemDLL("user32.dll")
	kernel32                       = windows.NewLazySystemDLL("kernel32.dll")
	procGetClipboardSequenceNumber = user32.NewProc("GetClipboardSequenceNumber")
	procIsClipboardFormatAvailable = user32.NewProc("IsClipboardFormatAvailable")
	procOpenClipboard              = user32.NewProc("OpenClipboard")
	procCloseClipboard             = user32.NewProc("CloseClipboard")
	procGetClipboardData           = user32.NewProc("GetClipboardData")
	procRegisterClipboardFormat    = user32.NewProc("RegisterClipboardFormatW")
	procGlobalLock                 = kernel32.NewProc("GlobalLock")
	procGlobalUnlock               = kernel32.NewProc("GlobalUnlock")
	procGlobalSize                 = kernel32.NewProc("GlobalSize")
)

const (
	cfDIB   = 8
	cfDIBV5 = 17
)

// captureWait is how long the window waits for the part to be chosen.
const captureWait = 2 * time.Minute

// capturePNG starts the system's snipping and gives the part chosen as a
// PNG (nil when none was chosen in time).
func capturePNG() ([]byte, error) {
	seq, _, _ := procGetClipboardSequenceNumber.Call()
	if err := startHidden(explorer(), "ms-screenclip:"); err != nil {
		return nil, errors.New("Windows' snipping could not start: " + err.Error())
	}
	end := time.Now().Add(captureWait)
	for time.Now().Before(end) {
		time.Sleep(200 * time.Millisecond)
		if now, _, _ := procGetClipboardSequenceNumber.Call(); now == seq {
			continue
		}
		if b, ok := clipboardPicture(); ok {
			return b, nil
		}
		seq, _, _ = procGetClipboardSequenceNumber.Call() // something else was copied: wait on
	}
	return nil, nil
}

// clipboardPicture is the picture on the clipboard as a PNG: its PNG form
// when it has one, else its bitmap.
func clipboardPicture() ([]byte, bool) {
	name, _ := windows.UTF16PtrFromString("PNG")
	pngFormat, _, _ := procRegisterClipboardFormat.Call(uintptr(unsafe.Pointer(name)))
	opened := false
	for range 10 { // the snipping tool may still hold it
		if r, _, _ := procOpenClipboard.Call(0); r != 0 {
			opened = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !opened {
		return nil, false
	}
	defer procCloseClipboard.Call()
	if pngFormat != 0 {
		if r, _, _ := procIsClipboardFormatAvailable.Call(pngFormat); r != 0 {
			if b := clipboardBytes(pngFormat); len(b) > 8 && bytes.HasPrefix(b, []byte("\x89PNG")) {
				return b, true
			}
		}
	}
	for _, f := range []uintptr{cfDIBV5, cfDIB} {
		if r, _, _ := procIsClipboardFormatAvailable.Call(f); r == 0 {
			continue
		}
		if img, err := decodeDIB(clipboardBytes(f)); err == nil {
			var out bytes.Buffer
			if png.Encode(&out, img) == nil {
				return out.Bytes(), true
			}
		}
	}
	return nil, false
}

// clipboardBytes copies one form of what the open clipboard holds.
func clipboardBytes(format uintptr) []byte {
	h, _, _ := procGetClipboardData.Call(format)
	if h == 0 {
		return nil
	}
	p, _, _ := procGlobalLock.Call(h)
	if p == 0 {
		return nil
	}
	defer procGlobalUnlock.Call(h)
	n, _, _ := procGlobalSize.Call(h)
	if n == 0 || n > 512<<20 {
		return nil
	}
	return bytes.Clone(unsafe.Slice((*byte)(unsafe.Add(nil, p)), n)) // memory the clipboard owns, locked
}

// decodeDIB reads a device-independent bitmap (a BITMAPINFOHEADER or a
// later one, then its pixels) of 24 or 32 bits a pixel, as screen
// captures are.
func decodeDIB(b []byte) (image.Image, error) {
	if len(b) < 40 {
		return nil, errors.New("too short")
	}
	le := binary.LittleEndian
	size := int(le.Uint32(b[0:]))
	w, h := int(int32(le.Uint32(b[4:]))), int(int32(le.Uint32(b[8:])))
	bpp, compression, colours := int(le.Uint16(b[14:])), le.Uint32(b[16:]), int(le.Uint32(b[32:]))
	if size < 40 || size > len(b) || w <= 0 || h == 0 || w > 1<<15 || (bpp != 24 && bpp != 32) {
		return nil, errors.New("not a picture this reads")
	}
	topDown := h < 0
	if topDown {
		h = -h
	}
	off := size + colours*4
	rMask, gMask, bMask := uint32(0xff0000), uint32(0xff00), uint32(0xff)
	if compression == 3 { // BI_BITFIELDS
		if size == 40 {
			if len(b) < 52 {
				return nil, errors.New("too short")
			}
			rMask, gMask, bMask = le.Uint32(b[40:]), le.Uint32(b[44:]), le.Uint32(b[48:])
			off += 12
		} else if size >= 52 {
			rMask, gMask, bMask = le.Uint32(b[40:]), le.Uint32(b[44:]), le.Uint32(b[48:])
		}
	} else if compression != 0 {
		return nil, errors.New("a compressed bitmap")
	}
	stride := (w*bpp + 31) / 32 * 4
	if off+stride*h > len(b) {
		return nil, errors.New("too short")
	}
	channel := func(px, mask uint32) uint8 {
		if mask == 0 {
			return 0
		}
		shift := 0
		for mask&1 == 0 {
			mask >>= 1
			shift++
		}
		v := (px >> shift) & mask
		return uint8(v * 255 / mask)
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		row := b[off+stride*y:]
		dy := h - 1 - y
		if topDown {
			dy = y
		}
		for x := range w {
			var px uint32
			if bpp == 32 {
				px = le.Uint32(row[x*4:])
			} else {
				px = uint32(row[x*3]) | uint32(row[x*3+1])<<8 | uint32(row[x*3+2])<<16
			}
			img.SetNRGBA(x, dy, color.NRGBA{channel(px, rMask), channel(px, gMask), channel(px, bMask), 255})
		}
	}
	return img, nil
}

// clipboardPNG is the picture on the clipboard now as a PNG (nil: none).
func clipboardPNG() ([]byte, error) {
	if b, ok := clipboardPicture(); ok {
		return b, nil
	}
	return nil, nil
}
