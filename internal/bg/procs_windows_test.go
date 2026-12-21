//go:build windows

package bg

import (
	"os"
	"testing"
)

// The system names a process's program file without opening it.
func TestImageUnopened(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if got := imageUnopened(os.Getpid()); !samePath(got, exe) {
		t.Fatalf("this test runs %s, not %q", exe, got)
	}
	if got := imageUnopened(1<<30 + 4); got != "" {
		t.Fatalf("no such process, yet %q", got)
	}
	if got := drivePath(`\Device\NoSuchVolume\kyro.exe`); got != `\?\GLOBALROOT\Device\NoSuchVolume\kyro.exe` {
		t.Fatal(got)
	}
}
