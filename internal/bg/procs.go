package bg

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// Proc is one process of this user, as the system lists it.
type Proc struct {
	PID, PPID int
	Created   string // the system's own creation time, as text ("" when it cannot be read)
	Image     string // the program file it runs ("" when it cannot be read)
	Name      string // the program file's name, as the process list gives it
	Err       error  // why it cannot be opened from here (another user, an administrator's)
}

// ErrNoProcess is a process that is not running (any more).
var ErrNoProcess = errors.New("no such process")

// ErrNotOurs is a process this user cannot open: another user's, or one run
// as administrator from a normal terminal.
var ErrNotOurs = errors.New("cannot be ended from here")

// candidateName reports whether a program file's name looks like Kyro
// Code's: kyro or kyro.exe, or a name starting with kyro- or kyro. (a
// release asset, an update's kyro.exe.old-1234, a renamed build). A name
// is only a reason to look closer, never to end anything: the engine's
// kyro.exe is a candidate too, and Identify turns it away.
func candidateName(name string) bool {
	n := strings.ToLower(filepath.Base(name))
	return n == "kyro" || n == "kyro.exe" || strings.HasPrefix(n, "kyro-") || strings.HasPrefix(n, "kyro.")
}

// samePath reports whether two paths name the same file.
func samePath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if filepath.Clean(a) == filepath.Clean(b) || strings.EqualFold(filepath.Clean(a), filepath.Clean(b)) && caseless {
		return true
	}
	fa, err1 := os.Stat(a)
	fb, err2 := os.Stat(b)
	return err1 == nil && err2 == nil && os.SameFile(fa, fb)
}

// inside reports whether path lies inside dir.
func inside(path, dir string) bool {
	if path == "" || dir == "" {
		return false
	}
	rel, err := filepath.Rel(filepath.Clean(dir), filepath.Clean(path))
	if err != nil {
		return false
	}
	if caseless {
		if r2, err := filepath.Rel(strings.ToLower(filepath.Clean(dir)), strings.ToLower(filepath.Clean(path))); err == nil {
			rel = r2
		}
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// procTable lists the processes; a variable so tests can give a table of
// their own.
var procTable = Processes
