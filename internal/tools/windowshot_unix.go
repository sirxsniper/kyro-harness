//go:build !windows

package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// windowShotsNeed says what a window shot needs that is not here.
func windowShotsNeed() string {
	if runtime.GOOS == "darwin" {
		return "macOS's screencapture is missing"
	}
	return "it needs a display, xdotool and ImageMagick's import"
}

// procParents is every process's parent, by PID, as ps lists them.
func procParents() (map[int]int, error) {
	out, err := exec.Command("ps", "-A", "-o", "pid=,ppid=").Output()
	if err != nil {
		return nil, err
	}
	m := map[int]int{}
	for _, l := range strings.Split(string(out), "\n") {
		f := strings.Fields(l)
		if len(f) != 2 {
			continue
		}
		pid, e1 := strconv.Atoi(f[0])
		parent, e2 := strconv.Atoi(f[1])
		if e1 == nil && e2 == nil {
			m[pid] = parent
		}
	}
	return m, nil
}

// bornAfter: a process's parent here is the one that started it.
func bornAfter(child, parent int) bool { return true }

// unixWindow is a window as the system lists it.
type unixWindow struct {
	id    string
	pid   int
	title string
	area  int
}

// captureWindow pictures the largest window of the processes pids whose
// title holds title ("" for any).
func captureWindow(ctx context.Context, pids map[int]bool, title string) (shotWindow, error) {
	var list []unixWindow
	var err error
	if runtime.GOOS == "darwin" {
		list, err = macWindows(ctx)
	} else {
		list, err = xWindows(ctx, pids)
	}
	if err != nil {
		return shotWindow{}, err
	}
	want := strings.ToLower(strings.TrimSpace(title))
	var best *unixWindow
	for i, w := range list {
		if !pids[w.pid] || w.area <= 0 || want != "" && !strings.Contains(strings.ToLower(w.title), want) {
			continue
		}
		if best == nil || w.area > best.area {
			best = &list[i]
		}
	}
	if best == nil {
		return shotWindow{}, errNoWindow
	}
	var png []byte
	if runtime.GOOS == "darwin" {
		dir, err := os.MkdirTemp("", "kyro-window-")
		if err != nil {
			return shotWindow{}, err
		}
		defer os.RemoveAll(dir)
		f := filepath.Join(dir, "w.png")
		if out, err := exec.CommandContext(ctx, "screencapture", "-x", "-o", "-l"+best.id, f).CombinedOutput(); err != nil {
			return shotWindow{}, fmt.Errorf("screencapture: %v %s", err, strings.TrimSpace(string(out)))
		}
		if png, err = os.ReadFile(f); err != nil {
			return shotWindow{}, err
		}
	} else if png, err = exec.CommandContext(ctx, "import", "-window", best.id, "png:-").Output(); err != nil {
		return shotWindow{}, fmt.Errorf("import: %v", err)
	}
	w, h := pngSize(png)
	return shotWindow{PNG: png, Title: best.title, W: w, H: h}, nil
}

// xWindows lists the visible windows of the processes pids, by xdotool.
func xWindows(ctx context.Context, pids map[int]bool) ([]unixWindow, error) {
	var list []unixWindow
	for pid := range pids {
		out, _ := exec.CommandContext(ctx, "xdotool", "search", "--onlyvisible", "--pid", strconv.Itoa(pid)).Output()
		for _, id := range strings.Fields(string(out)) {
			name, _ := exec.CommandContext(ctx, "xdotool", "getwindowname", id).Output()
			geo, _ := exec.CommandContext(ctx, "xdotool", "getwindowgeometry", "--shell", id).Output()
			w, h := 0, 0
			for _, l := range strings.Split(string(geo), "\n") {
				if v, ok := strings.CutPrefix(l, "WIDTH="); ok {
					w, _ = strconv.Atoi(strings.TrimSpace(v))
				}
				if v, ok := strings.CutPrefix(l, "HEIGHT="); ok {
					h, _ = strconv.Atoi(strings.TrimSpace(v))
				}
			}
			list = append(list, unixWindow{id: id, pid: pid, title: strings.TrimSpace(string(name)), area: w * h})
		}
	}
	return list, nil
}

// macScript lists the windows on screen with their owner, as JSON.
const macScript = `ObjC.import('CoreGraphics');
var l = ObjC.deepUnwrap(ObjC.castRefToObject($.CGWindowListCopyWindowInfo($.kCGWindowListOptionOnScreenOnly | $.kCGWindowListExcludeDesktopElements, $.kCGNullWindowID)));
JSON.stringify(l.map(function (w) { return [w.kCGWindowNumber, w.kCGWindowOwnerPID, w.kCGWindowName || w.kCGWindowOwnerName || '', w.kCGWindowBounds.Width * w.kCGWindowBounds.Height, w.kCGWindowLayer]; }));`

// macWindows lists the windows on screen, by the system's own list.
func macWindows(ctx context.Context) ([]unixWindow, error) {
	out, err := exec.CommandContext(ctx, "osascript", "-l", "JavaScript", "-e", macScript).Output()
	if err != nil {
		return nil, errors.New("the windows on screen could not be listed")
	}
	var rows [][]any
	if json.Unmarshal(out, &rows) != nil {
		return nil, errors.New("the windows on screen could not be read")
	}
	var list []unixWindow
	for _, r := range rows {
		if len(r) < 5 {
			continue
		}
		id, _ := r[0].(float64)
		pid, _ := r[1].(float64)
		name, _ := r[2].(string)
		area, _ := r[3].(float64)
		layer, _ := r[4].(float64)
		if layer != 0 {
			continue // menus, the dock and the like
		}
		list = append(list, unixWindow{id: strconv.Itoa(int(id)), pid: int(pid), title: name, area: int(area)})
	}
	return list, nil
}
