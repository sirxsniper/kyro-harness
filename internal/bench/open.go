package bench

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// Opening a page, an address or a folder for the user: with the system's
// own opener, each given the target as one argument, never in a line a
// shell reads.

// CanOpen reports whether Kyro can open things on the user's screen, and
// why not: over SSH (SSH_CONNECTION or SSH_TTY set), the screen is another
// computer's; on Linux, no DISPLAY or WAYLAND_DISPLAY means no screen at
// all.
func CanOpen() (bool, string) {
	return canOpen(runtime.GOOS, os.Getenv)
}

func canOpen(goos string, env func(string) string) (bool, string) {
	if env("SSH_CONNECTION") != "" || env("SSH_TTY") != "" {
		return false, "over SSH"
	}
	switch goos {
	case "darwin", "windows":
		return true, ""
	}
	if env("DISPLAY") == "" && env("WAYLAND_DISPLAY") == "" {
		return false, "no display"
	}
	return true, ""
}

// openCommand is the program and arguments that open target on goos:
// xdg-open on Linux and the BSDs, open on macOS, and on Windows the
// shell's own handler for a file or an address.
func openCommand(goos, target string) (string, []string) {
	switch goos {
	case "darwin":
		return "open", []string{target}
	case "windows":
		return "rundll32", []string{"url.dll,FileProtocolHandler", target}
	}
	return "xdg-open", []string{target}
}

// startOpener starts the opener and leaves it to finish on its own.
var startOpener = func(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// Open opens a file, a folder or an address the way the system does: a
// page in the browser, a folder in the file manager.
func Open(target string) error {
	target = strings.TrimSpace(target)
	if target == "" || strings.HasPrefix(target, "-") {
		return errors.New("nothing to open")
	}
	if ok, why := CanOpen(); !ok {
		return errors.New("not opened: " + why)
	}
	name, args := openCommand(runtime.GOOS, target)
	return startOpener(name, args...)
}
