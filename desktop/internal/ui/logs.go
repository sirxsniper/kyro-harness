package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// The window's own log (logs\desktop\desktop.log): warnings and errors
// and a few events, never a message's text or a key. The sessions' logs
// (their stderr) are beside it, one file a session, kept 7 days.

type appLog struct {
	mu   sync.Mutex
	path string
	f    *os.File
}

const logMax = 1 << 20 // the log is started again past 1 MB (the old one kept as .1)

func openAppLog(dir string) *appLog {
	l := &appLog{path: filepath.Join(dir, "desktop.log")}
	os.MkdirAll(dir, 0o700)
	if st, err := os.Stat(l.path); err == nil && st.Size() > logMax {
		os.Rename(l.path, l.path+".1")
	}
	if f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
		l.f = f
	}
	return l
}

func (l *appLog) write(level, format string, args ...any) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		return
	}
	line := strings.ReplaceAll(fmt.Sprintf(format, args...), "\n", " ")
	fmt.Fprintf(l.f, "%s %s %s\n", time.Now().Format("2006-01-02 15:04:05"), level, line)
}

func (l *appLog) warn(format string, args ...any) { l.write("WARN", format, args...) }
func (l *appLog) info(format string, args ...any) { l.write("INFO", format, args...) }

func (l *appLog) close() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f != nil {
		l.f.Close()
		l.f = nil
	}
}

// Ages after which files go.
const (
	sessionLogAge = 7 * 24 * time.Hour
	blobAge       = 14 * 24 * time.Hour
	attachAge     = 2 * 24 * time.Hour
)

// trimFiles removes the sessions' logs older than 7 days and, while no
// session runs (a running one may name any blob; a session writes again
// the blobs its events name), blobs older than 14 days and files handed to
// sessions older than 2 days.
func (d *Desktop) trimFiles() {
	now := time.Now()
	removeOld(d.Paths.Logs, sessionLogAge, now, func(name string) bool {
		return strings.HasSuffix(name, ".log") && name != "desktop.log"
	})
	d.mu.Lock()
	running := 0
	for _, s := range d.sessions {
		if s.info.State != "ended" {
			running++
		}
	}
	d.mu.Unlock()
	if running > 0 {
		return
	}
	removeOld(d.Paths.Blobs, blobAge, now, func(name string) bool { return blobRE.MatchString(name) || strings.HasSuffix(name, ".part") })
	removeOld(d.Paths.Attach, attachAge, now, func(string) bool { return true })
}

// removeOld removes the files under dir that keep says may go and that
// were last changed before age; folders left empty go too.
func removeOld(dir string, age time.Duration, now time.Time, keep func(name string) bool) {
	filepath.WalkDir(dir, func(p string, e os.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return nil
		}
		if !keep(e.Name()) {
			return nil
		}
		if fi, err := e.Info(); err == nil && now.Sub(fi.ModTime()) > age {
			os.Remove(p)
		}
		return nil
	})
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if e.IsDir() {
			os.Remove(filepath.Join(dir, e.Name())) // only when empty
		}
	}
}
