package session

import (
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/sirxsniper/kyro-harness/internal/flock"
)

// A session file is locked while a Kyro writes to it, so a second Kyro
// (kyro -c in another window) does not glue its conversation onto it. The
// lock is advisory: it never stops reading the file, and the system drops
// it when the process ends. Where a disk cannot lock, Kyro goes on without.

// ErrInUse is returned by Append for a session another Kyro has open.
var ErrInUse = errors.New("this session is open in another Kyro window")

// fileLock is one session file locked by this process; the logs of this
// process that write to the same file share it.
type fileLock struct {
	key string
	f   *os.File
	n   int
}

var locks = struct {
	sync.Mutex
	held map[string]*fileLock
}{held: map[string]*fileLock{}}

// takeLock locks path for this process. It gives ErrInUse when another
// process holds it, and nil (no lock) when the file cannot be locked.
func takeLock(path string) (*fileLock, error) {
	key := path
	if abs, err := filepath.Abs(path); err == nil {
		key = abs
	}
	locks.Lock()
	defer locks.Unlock()
	if l := locks.held[key]; l != nil {
		l.n++
		return l, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, nil
	}
	ok, err := flock.Lock(f)
	switch {
	case !ok:
		f.Close()
		return nil, ErrInUse
	case err != nil: // this disk cannot lock: carry on without
		f.Close()
		return nil, nil
	}
	l := &fileLock{key: key, f: f, n: 1}
	locks.held[key] = l
	return l, nil
}

// release gives the lock back once no log of this process uses it.
func (l *fileLock) release() {
	if l == nil {
		return
	}
	locks.Lock()
	defer locks.Unlock()
	if l.n--; l.n > 0 {
		return
	}
	flock.Unlock(l.f)
	l.f.Close()
	delete(locks.held, l.key)
}

// InUse reports whether another Kyro Code has the session at path open
// now: its lock is taken and given back at once. A session this process
// has open counts too. A file that cannot be opened or locked is not in use.
func InUse(path string) bool {
	key := path
	if abs, err := filepath.Abs(path); err == nil {
		key = abs
	}
	locks.Lock()
	defer locks.Unlock()
	if locks.held[key] != nil {
		return true
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	ok, err := flock.Lock(f)
	if !ok {
		return true
	}
	if err == nil {
		flock.Unlock(f)
	}
	return false
}
