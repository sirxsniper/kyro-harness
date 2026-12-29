package tools

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/png" // the pictures are PNG
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/picture"
)

// A desktop app, a game or an Electron app draws its own window, which no
// browser pictures. The screenshot tool's window pictures it: only a window
// of a program this session started in the background (a job, or what the
// job started), so none of the user's other windows is ever pictured.

// windowFind is how long a window shot looks for the window of a program
// that is still starting.
var windowFind = 10 * time.Second

// errNoWindow is a program with no window open (yet).
var errNoWindow = errors.New("no window")

// shotWindow is one window pictured: the picture, its title and its size.
type shotWindow struct {
	PNG   []byte
	Title string
	W, H  int
}

// shootWindow pictures the window of a program the session started: which
// names its job (job 3, or 3), its PID or its window's title.
func shootWindow(ctx context.Context, env *Env, which string, wait time.Duration) Result {
	if !WindowShotsWork() {
		return errResult("a program's window cannot be pictured here (%s); do not install anything: say in your reply that the window was not checked by eye", windowShotsNeed())
	}
	pids, title, what, err := windowProcs(env, which)
	if err != nil {
		return errResult("%v", err)
	}
	select {
	case <-ctx.Done():
		return errResult("stopped")
	case <-time.After(wait):
	}
	var got shotWindow
	for start := time.Now(); ; {
		got, err = captureWindow(ctx, pids(), title)
		if err == nil || !errors.Is(err, errNoWindow) || time.Since(start) > windowFind || ctx.Err() != nil {
			break
		}
		select {
		case <-ctx.Done():
		case <-time.After(300 * time.Millisecond):
		}
	}
	switch {
	case ctx.Err() != nil:
		return errResult("stopped")
	case errors.Is(err, errNoWindow):
		return errResult("%s has no window open after %d seconds: is it a program with a window, still running (jobs output)? A window opens only from a command started with is_background", what, int(windowFind.Seconds()))
	case err != nil:
		return errResult("the window could not be pictured: %v", err)
	}
	dir := env.TmpDir
	if dir == "" {
		dir = os.TempDir()
	}
	os.MkdirAll(dir, 0o700)
	path := filepath.Join(dir, fmt.Sprintf("window-%d.png", fileStamp()))
	if err := os.WriteFile(path, got.PNG, 0o600); err != nil {
		return errResult("the picture could not be saved: %v", err)
	}
	name := what
	if got.Title != "" {
		name = quoted(got.Title, 60)
	}
	var why []string
	if blankPicture(got.PNG) {
		why = append(why, "the window shows nothing but one colour")
	}
	p, look := addPicture(env, Pic{Place: "window " + name, W: got.W, H: got.H, Window: true, Owner: env.Owner}, why)
	msg := fmt.Sprintf("Window %s pictured as #%d (%d×%d), saved at %s. %s", name, p.N, got.W, got.H, path, strings.Replace(look, "check it with browser (wait, scroll)", "wait and picture it again", 1))
	png, _ := picture.Fit("image/png", got.PNG)
	return Result{Content: msg, Images: []Image{{MIME: "image/png", Data: png, Note: p.Line()}}, Display: fmt.Sprintf("window %d×%d", got.W, got.H), Link: path}
}

// windowProcs reads which program a window shot is of: a job's number, or
// a PID of one of the session's jobs or of what they started, or else a
// title to find among their windows. It gives the processes to look in (as
// a function: a job's children come and go while it starts), the title to
// match ("" for any) and how to name the program.
func windowProcs(env *Env, which string) (pids func() map[int]bool, title, what string, err error) {
	var roots []int
	byID := map[int]int{}
	for _, it := range env.bg().List() {
		if it.Kind == KindShell && it.Running && it.PID > 0 {
			roots = append(roots, it.PID)
			byID[it.ID] = it.PID
		}
	}
	if len(roots) == 0 {
		return nil, "", "", errors.New("no program of this session is running: start the app or game with run_shell_command and is_background, then picture its window by its job")
	}
	all := func(from []int) func() map[int]bool {
		return func() map[int]bool { return procTree(from) }
	}
	w := strings.TrimSpace(which)
	low := strings.ToLower(w)
	num := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(low, "job"), "pid"))
	if n, e := strconv.Atoi(strings.TrimPrefix(num, " ")); e == nil {
		if pid, ok := byID[n]; ok && !strings.HasPrefix(low, "pid") {
			return all([]int{pid}), "", fmt.Sprintf("job %d", n), nil
		}
		if procTree(roots)[n] {
			return all([]int{n}), "", fmt.Sprintf("PID %d", n), nil
		}
		return nil, "", "", fmt.Errorf("%s is not a program this session started and still runs: give the job's number (jobs list) or a window title", w)
	}
	return all(roots), w, quoted(w, 60), nil
}

// procTree is the processes from roots and every process they started, as
// far down as it goes.
func procTree(roots []int) map[int]bool {
	in := map[int]bool{}
	for _, p := range roots {
		in[p] = true
	}
	parents, err := procParents()
	if err != nil {
		return in
	}
	for grew := true; grew; {
		grew = false
		for pid, parent := range parents {
			if in[parent] && !in[pid] && pid != parent && bornAfter(pid, parent) {
				in[pid], grew = true, true
			}
		}
	}
	return in
}

// pngSize is a picture's width and height (0 when it cannot be read).
func pngSize(b []byte) (w, h int) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return 0, 0
	}
	return cfg.Width, cfg.Height
}

// blankPicture reports whether a picture is all one colour: a window that
// drew nothing.
func blankPicture(b []byte) bool {
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return false
	}
	r := img.Bounds()
	if r.Dx() < 2 || r.Dy() < 2 {
		return true
	}
	first := img.At(r.Min.X, r.Min.Y)
	r0, g0, b0, _ := first.RGBA()
	for y := 0; y < 24; y++ {
		for x := 0; x < 24; x++ {
			c := img.At(r.Min.X+x*(r.Dx()-1)/23, r.Min.Y+y*(r.Dy()-1)/23)
			r1, g1, b1, _ := c.RGBA()
			if r1 != r0 || g1 != g0 || b1 != b0 {
				return false
			}
		}
	}
	return true
}

// phoneWidths are the widths a phone lays a page out at; a picture of one
// is often taken at two or three times as many pixels.
var phoneWidths = []int{360, 375, 390, 393, 412, 414, 428, 430}

// ownShot counts a picture the model took itself (a Playwright shot, a
// desktop capture saved to a file) and now reads as a screenshot, when it
// was made after the last change and a changed screen needs pictures: a
// wide one at 1024 pixels or more, a narrow one at a phone's width. It says
// what it counted for ("" when nothing).
func ownShot(env *Env, p string, fi os.FileInfo, b []byte) string {
	page, window := env.State.UIChanged(), env.State.WindowChanged()
	last := env.State.LastChange()
	if !page && !window || last.IsZero() || fi.ModTime().Before(last) {
		return ""
	}
	base := filepath.Base(p)
	if env.TmpDir != "" && strings.EqualFold(filepath.Dir(p), filepath.Clean(env.TmpDir)) && (strings.HasPrefix(base, "shot-") || strings.HasPrefix(base, "window-")) {
		return "" // Kyro's own, counted when it was taken
	}
	w, h := pngSize(b)
	if w == 0 {
		return ""
	}
	width := w
	for _, pw := range phoneWidths {
		if w == pw || w == 2*pw || w == 3*pw {
			width = pw
		}
	}
	var why []string
	if blankPicture(b) {
		why = append(why, "it shows nothing but one colour")
	}
	// It is shown at most picture.MaxEdge pixels on its long side, so what
	// the model sees of the page is the size it is shown at, per pixel of
	// the page: Kyro's own full-page picture (fullMost pixels of the page,
	// at one pixel each) is shown at MaxEdge/fullMost of a pixel for each.
	// One shown smaller than that is too small to see the page (kd-014:
	// 1280×16876 shown at 151×2000 and 780×52764 at 30×2000 counted as the
	// wide and the narrow picture, and the model described details it could
	// not see). A phone's picture at 2x or 3x has two or three pixels for
	// each of the page's, so 780×9000 (shown at 173×2000) shows more of
	// each than Kyro's own 390×5000 (156×2000); a picture wider than
	// MaxEdge is judged the same way.
	sw, sh := w, h
	if long := max(w, h); long > picture.MaxEdge {
		sw, sh = max(1, w*picture.MaxEdge/long), max(1, h*picture.MaxEdge/long)
	}
	if sw*fullMost < width*picture.MaxEdge {
		held := fmt.Sprintf("%d px of the page", h*width/w)
		if w > h {
			held = fmt.Sprintf("a page %d px wide", width)
		}
		why = append(why, fmt.Sprintf("it holds %s, so it is shown to you shrunk to %d×%d, too small to see the page; picture at most %d px of it at a time", held, sw, sh, fullMost))
	}
	pic, look := addPicture(env, Pic{Place: filepath.ToSlash(Rel(env.Root, p)), W: width, H: h, Own: true, Owner: env.Owner}, why)
	if len(why) > 0 {
		return " " + look
	}
	return fmt.Sprintf(" It counts as screenshot #%d taken after your last change. %s", pic.N, look)
}
