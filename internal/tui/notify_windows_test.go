package tui

import (
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
	"unsafe"

	tea "github.com/charmbracelet/bubbletea"
	"golang.org/x/sys/windows"
)

type shellCall struct {
	message uintptr
	d       notifyIconData
}

// catchNotices gives what Windows would be told, and tells it nothing.
func catchNotices(t *testing.T) chan shellCall {
	t.Helper()
	calls := make(chan shellCall, 10)
	oldShell, oldWrite := shellNotify, termWrite
	shellNotify = func(message uintptr, d *notifyIconData) bool {
		calls <- shellCall{message, *d}
		return true
	}
	termWrite = func(string) {}
	t.Cleanup(func() {
		endNotice(5 * time.Second)
		shellNotify, termWrite = oldShell, oldWrite
	})
	t.Setenv("SSH_CONNECTION", "")
	return calls
}

func nextCall(t *testing.T, calls chan shellCall) shellCall {
	t.Helper()
	select {
	case c := <-calls:
		return c
	case <-time.After(5 * time.Second):
		t.Fatal("Windows was told nothing")
	}
	return shellCall{}
}

// On Windows the notification is handed to the system as it is, whatever is
// in the text, without waiting for it; it goes when you are back at Kyro.
func TestDesktopNotificationOnWindows(t *testing.T) {
	calls := catchNotices(t)
	hostile := "Approve \"x\"; $(Remove-Item C:\\) `calc` <b>&amp;</b> %PATH%?"
	sendAlert("on", "Kyro needs you · 日本", hostile)
	c := nextCall(t, calls)
	d := c.d
	if c.message != nimAdd || d.hwnd == 0 || d.flags&nifInfo == 0 || d.size != uint32(unsafe.Sizeof(d)) {
		t.Fatalf("message %d, %+v", c.message, d)
	}
	if got := windows.UTF16ToString(d.infoTitle[:]); got != "Kyro needs you · 日本" {
		t.Fatalf("title %q", got)
	}
	if got := windows.UTF16ToString(d.info[:]); got != hostile {
		t.Fatalf("text %q", got)
	}
	m, _ := alertModel(t, "")
	m.Update(tea.FocusMsg{})
	if gone := nextCall(t, calls); gone.message != nimDelete || gone.d.hwnd != d.hwnd || gone.d.id != d.id {
		t.Fatalf("back at Kyro: message %d", gone.message)
	}

	// A newer one takes the place of the one before, and a key ends it.
	windowsNotice("one", "1")
	nextCall(t, calls)
	windowsNotice("two", "2")
	seen := map[uintptr]int{}
	for range 2 {
		seen[nextCall(t, calls).message]++
	}
	if seen[nimAdd] != 1 || seen[nimDelete] != 1 {
		t.Fatalf("two in a row: %v", seen)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
	if c := nextCall(t, calls); c.message != nimDelete {
		t.Fatalf("a key: message %d", c.message)
	}
}

// Neither with the setting on bell only, nor over SSH, where the desktop is
// not the one you are at.
func TestNoWindowsNotificationWhenNotWanted(t *testing.T) {
	calls := catchNotices(t)
	sendAlert("bell", "Kyro needs you", "x")
	os.Setenv("SSH_CONNECTION", "10.0.0.1 1 10.0.0.2 22")
	sendAlert("on", "Kyro needs you", "x")
	if noticeNow.Load() != nil || len(calls) != 0 {
		t.Fatal("a notification was shown")
	}
}

func TestFitUTF16(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"abc", "abc"},
		{"abcdefg", "abcdefg"},
		{"abcdefgh", "abcdef…"},
		{"abcde😀x", "abcde…"}, // the pair would be cut in half
		{"a\x00b", "ab"},
		{"\xff!", "\uFFFD!"},
	} {
		var field [8]uint16
		fitUTF16(field[:], c.in)
		if got := windows.UTF16ToString(field[:]); got != c.want || field[7] != 0 {
			t.Errorf("%q: %q, want %q", c.in, got, c.want)
		}
	}
	// The sizes Windows knows (NOTIFYICONDATAW), and no more than fits.
	d := noticeData(1, strings.Repeat("t", 300), strings.Repeat("b", 300))
	units := func(field []uint16) int { return len(utf16.Encode([]rune(windows.UTF16ToString(field)))) }
	if units(d.tip[:]) != 127 || units(d.infoTitle[:]) != 63 || units(d.info[:]) != 255 {
		t.Fatalf("long text: %d, %d, %d", units(d.tip[:]), units(d.infoTitle[:]), units(d.info[:]))
	}
	if unsafe.Sizeof(uintptr(0)) == 8 && d.size != 976 {
		t.Fatalf("NOTIFYICONDATAW is 976 bytes, not %d", d.size)
	}
}
