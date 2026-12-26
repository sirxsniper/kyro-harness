package ui

import (
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/sirxsniper/kyro-harness/desktop/internal/api"
)

// The window's title and taskbar button follow the sessions (design spec
// 1): "Needs you · <session> — Kyro Desktop" while a session waits for an
// answer, "Working · <session> — Kyro Desktop" while one works (the one
// looked at first), else the session looked at, else the app's name.

const (
	taskbarNone = iota
	taskbarWorking
	taskbarNeedsYou
)

// titleFor is the window's title and taskbar state for the sessions now.
func titleFor(list []titleSession) (string, int) {
	const app = "Kyro Desktop"
	pick := func(match func(titleSession) bool) (titleSession, bool) {
		var found titleSession
		ok := false
		for _, s := range list {
			if match(s) {
				if s.focused {
					return s, true
				}
				if !ok {
					found, ok = s, true
				}
			}
		}
		return found, ok
	}
	name := func(s titleSession) string {
		t := strings.TrimSpace(s.title)
		if t == "" {
			t = s.folder
		}
		if r := []rune(t); len(r) > 60 {
			t = string(r[:59]) + "…"
		}
		return t
	}
	if s, ok := pick(func(s titleSession) bool { return s.state == "waiting" || s.desk == "needs_you" }); ok {
		return "Needs you · " + name(s) + " — " + app, taskbarNeedsYou
	}
	if s, ok := pick(func(s titleSession) bool { return s.state == "working" }); ok {
		w := "Working"
		if s.phase != "" {
			w += " · " + s.phase
		}
		return w + " · " + name(s) + " — " + app, taskbarWorking
	}
	if s, ok := pick(func(s titleSession) bool { return s.focused }); ok {
		return name(s) + " — " + app, taskbarNone
	}
	return app, taskbarNone
}

// titleSession is what the title needs of a session.
type titleSession struct {
	title, folder, state, desk, phase string
	focused                           bool
}

// retitle sets the window's title and taskbar button.
func (d *Desktop) retitle() {
	d.mu.Lock()
	var list []titleSession
	for i := 1; i <= d.next; i++ {
		s := d.sessions[sid(i)]
		if s == nil || s.info.State == "ended" {
			continue
		}
		list = append(list, titleSession{title: s.title, folder: baseName(s.info.Folder), state: s.state, desk: s.desk.State, phase: s.desk.Phase, focused: s.focused})
	}
	w := d.win
	d.mu.Unlock()
	title, bar := titleFor(list)
	d.sys.mu.Lock()
	same := d.sys.title == title && d.sys.taskbar == bar
	d.sys.title, d.sys.taskbar = title, bar
	d.sys.mu.Unlock()
	if same || w == nil {
		return
	}
	w.SetTitle(title)
	application.InvokeAsync(func() {
		setTaskbar(uintptr(w.NativeWindow()), bar)
		if bar == taskbarNeedsYou && !w.IsFocused() {
			w.Flash(true)
		}
	})
}

func baseName(p string) string {
	p = strings.TrimRight(strings.ReplaceAll(p, `\`, "/"), "/")
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}

// housekeeping runs beside the window until it closes: sessions nobody
// looked at that stayed idle end after prefs.idleSessionMinutes; old logs,
// blobs and attached files go (S7).
func (d *Desktop) housekeeping() {
	d.trimFiles()
	// Every 15 s, so a session ends close to its minute (a minute's tick
	// could let it run almost a minute more); a look at a few sessions.
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	n := 0
	for {
		select {
		case <-d.stop:
			return
		case now := <-t.C:
			mins := d.prefs.Get().IdleSessionMinutes
			if ended := d.endIdle(time.Duration(mins)*time.Minute, now); len(ended) > 0 {
				d.log.info("ended %d idle sessions", len(ended))
			}
			if n++; n%1440 == 0 {
				d.trimFiles() // every 6 hours
			}
		}
	}
}

var _ = api.EvWindow
