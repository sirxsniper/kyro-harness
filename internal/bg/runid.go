package bg

import (
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/sirxsniper/kyro-harness/internal/flock"
)

// RunID is a background session's id, the one people type: the first 6
// hex characters of its remote id (kyro-3f2a9c... gives 3f2a9c), so the
// same conversation keeps the same id across restarts. Only one process can
// run a remote id, so a running id is unique; when another running session
// (taken: its remote id, by run id) has an id starting with the same
// characters, it takes 8, then 10, and so on.
func RunID(remoteID string, taken map[string]string) string {
	hex := strings.TrimPrefix(remoteID, "kyro-")
	for n := 6; n <= len(hex); n += 2 {
		id := hex[:n]
		clash := false
		for runID, other := range taken {
			if other == remoteID {
				continue // the same conversation: its own id
			}
			if strings.HasPrefix(runID, id) {
				clash = true
				break
			}
		}
		if !clash {
			return id
		}
	}
	return hex
}

// RunningIDs are the running background sessions' run ids, with their
// remote ids.
func RunningIDs(sessions []Entry) map[string]string {
	out := map[string]string{}
	for _, e := range sessions {
		if e.ID == "" {
			continue
		}
		r := ""
		if e.Remote != nil {
			r = e.Remote.Session
		}
		out[e.ID] = r
	}
	return out
}

// Match is the running background session, or the one that ended, whose
// run id starts with prefix (at least 4 characters, or the whole id).
// ambiguous lists the ids when more than one does.
func Match(prefix string, ids []string) (id string, ambiguous []string) {
	p := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(prefix), "kyro-"))
	var hits []string
	for _, cand := range ids {
		if cand == p {
			return cand, nil
		}
		if len(p) >= 4 && strings.HasPrefix(cand, p) {
			hits = append(hits, cand)
		}
	}
	if len(hits) == 1 {
		return hits[0], nil
	}
	return "", hits
}

// remoteLockPath is the lock file of remote id session.
func remoteLockPath(session string) string {
	return filepath.Join(Dir(), "remote", session+".lock")
}

// RemoteLock is a remote id's lock held by this process.
type RemoteLock struct {
	id string
	f  *os.File // nil where the disk cannot lock
	n  int
}

// remoteLocks are the remote locks this process holds: a link turned off
// and at once on again takes the lock the ending one still holds.
var remoteLocks = struct {
	sync.Mutex
	held map[string]*RemoteLock
}{held: map[string]*RemoteLock{}}

// LockRemote takes remote id session's lock for this process, so no other
// process sends the same remote id at once: the system drops it when the
// process ends. ok is false when another process holds it. Where the disk
// cannot lock, it goes on without.
func LockRemote(session string) (l *RemoteLock, ok bool, err error) {
	remoteLocks.Lock()
	defer remoteLocks.Unlock()
	if h := remoteLocks.held[session]; h != nil {
		h.n++
		return h, true, nil
	}
	l = &RemoteLock{id: session, n: 1}
	p := remoteLockPath(session)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		remoteLocks.held[session] = l
		return l, true, nil
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		remoteLocks.held[session] = l
		return l, true, nil
	}
	locked, lerr := flock.Lock(f)
	if !locked {
		f.Close()
		return nil, false, nil
	}
	if lerr != nil {
		f.Close()
		remoteLocks.held[session] = l
		return l, true, nil
	}
	f.Truncate(0)
	f.WriteAt([]byte(itoa(os.Getpid())+"\n"), 0)
	l.f = f
	remoteLocks.held[session] = l
	return l, true, nil
}

// UnlockRemote gives a remote lock back once nothing of this process uses
// it.
func UnlockRemote(l *RemoteLock) {
	if l == nil {
		return
	}
	remoteLocks.Lock()
	defer remoteLocks.Unlock()
	if l.n--; l.n > 0 {
		return
	}
	if remoteLocks.held[l.id] == l {
		delete(remoteLocks.held, l.id)
	}
	if l.f != nil {
		flock.Unlock(l.f)
		l.f.Close()
		l.f = nil
	}
}

// RemoteHeld reports whether a process holds remote id session's lock
// now, this one included.
func RemoteHeld(session string) bool {
	remoteLocks.Lock()
	h := remoteLocks.held[session]
	remoteLocks.Unlock()
	if h != nil {
		return true
	}
	f, err := os.OpenFile(remoteLockPath(session), os.O_RDWR, 0o600)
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

// Holder is the registered Kyro Code that runs remote id session now, from
// either registry; false when none is registered.
func Holder(session string) (Entry, bool) {
	sessions, procs := Clean()
	for _, e := range append(sessions, procs...) {
		if e.Remote != nil && e.Remote.Session == session {
			return e, true
		}
	}
	return Entry{}, false
}

// HolderOf is the registered Kyro Code that has the conversation at log
// open now; false when none is registered.
func HolderOf(log string) (Entry, bool) {
	sessions, procs := Clean()
	for _, e := range append(sessions, procs...) {
		if samePath(e.Conversation.Log, log) {
			return e, true
		}
	}
	return Entry{}, false
}
