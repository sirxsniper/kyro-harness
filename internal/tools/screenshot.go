package tools

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/picture"
)

type Screenshot struct{}

func (Screenshot) Name() string { return "screenshot" }

func (Screenshot) Description() string {
	return "Picture a web page in a headless browser to check how it looks: all of it, in a view of 1280×800 by default; console messages and script errors come back too. A changed page (beyond a line or two) needs a wide (1280×800) and a narrow (390×844) picture of all of it after your last change. With window instead of url: the window of a desktop app or game you started with is_background."
}

func (Screenshot) Schema() map[string]any {
	return schema(nil, map[string]any{
		"url":       prop("string", "http(s) URL or local file."),
		"window":    prop("string", "Instead of url: the job (job 3), its PID or the window's title."),
		"width":     map[string]any{"type": "integer"},
		"height":    map[string]any{"type": "integer"},
		"full_page": prop("boolean", "All of the page, not only the top of it (default true)."),
		"wait_ms":   prop("integer", "Extra settle time (default 1500)."),
	})
}

// FindBrowser looks for Chrome, Chromium, Edge or Brave.
func FindBrowser() string {
	var cands []string
	switch runtime.GOOS {
	case "darwin":
		cands = []string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
			"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
		}
	case "windows":
		pf := os.Getenv("ProgramFiles")
		pf86 := os.Getenv("ProgramFiles(x86)")
		cands = []string{
			filepath.Join(pf, `Google\Chrome\Application\chrome.exe`),
			filepath.Join(pf86, `Google\Chrome\Application\chrome.exe`),
			filepath.Join(pf86, `Microsoft\Edge\Application\msedge.exe`),
		}
	default:
		for _, n := range []string{"chromium", "chromium-browser", "google-chrome", "google-chrome-stable", "microsoft-edge"} {
			if p, err := exec.LookPath(n); err == nil {
				return p
			}
		}
	}
	if p := os.Getenv("KYRO_BROWSER"); p != "" {
		return p
	}
	for _, c := range cands {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return ""
}

// lookNote is what a picture's result asks of the model: to hold it against
// the request, as the bench's judge does, and to fix what it shows.
const lookNote = "List what the request asks to see here; mark each seen, wrong or missing from the picture. Fix anything wrong and shoot again. Never call a visible fault a capture artifact: check it with browser (wait, scroll)."

// reviewNote is lookNote for a picture a changed screen needs: it counts
// once the model has written what it saw in it.
const reviewNote = "Before your next step, write for it seen:, wrong: and missing: (what the request asks to see here; none where none): it counts as proof once you have. Fix anything wrong and shoot again. Never call a visible fault a capture artifact: check it with browser (wait, scroll)."

// addPicture records a picture of the work, with why it is no proof (why:
// the page's own faults; something over the page, or only its top, are
// the picture's), and gives what its result asks of the model.
func addPicture(env *Env, p Pic, why []string) (Pic, string) {
	switch {
	case len(why) > 0:
		p.NoProof = strings.Join(why, " and ")
	case p.Covered != "":
		p.NoProof = "something covers the page: " + p.Covered
	case p.part():
		p.NoProof = fmt.Sprintf("it shows %s of the page's %d", p.partWords(), p.PageH)
	}
	env.State.inRoot(env.Root)
	p = env.State.AddPicture(p)
	switch {
	case len(why) > 0:
		return p, "This picture does not count as proof: " + p.NoProof + ". Fix it and take it again."
	case p.Covered != "":
		return p, lookNote + " It is no proof of the page under it: " + p.Covered + " is over it (an open menu, a dialog, a banner). If the request asks for that state, look at it as such; for the page, close it (Escape, or its close button) and picture the page again."
	case p.part():
		return p, lookNote + fmt.Sprintf(" It shows %s of the page's %d, so it is no proof of all of it: for that, picture all of it (browser screenshot with full, or the screenshot tool).", p.partWords(), p.PageH)
	case !p.Reviewed:
		return p, reviewNote + p.measured()
	}
	return p, lookNote + p.measured()
}

// measured is what Kyro measured of the page in a picture at a phone's
// width that may not fit it, for its review to judge ("" nothing).
func (p Pic) measured() string {
	if len(p.Layout) == 0 {
		return ""
	}
	return fmt.Sprintf(" Kyro measured at %d px: %s. Name under wrong: each that is a fault, and under seen: each that is meant.", p.W, strings.Join(p.Layout, "; "))
}

func (Screenshot) Run(ctx context.Context, env *Env, args map[string]any) Result {
	target := withPort(env, strings.TrimSpace(str(args, "url")))
	wait := clamp(num(args, "wait_ms", 1500), 0, 15000)
	if win := strings.TrimSpace(str(args, "window")); win != "" && target == "" {
		return shootWindow(ctx, env, win, time.Duration(wait)*time.Millisecond)
	}
	if target == "" {
		return errResult("url is required, or window for a program's own window")
	}
	if msg := urlRefusal(env, target); msg != "" {
		return errResult("%s", msg)
	}
	w, h := num(args, "width", 1280), num(args, "height", 800)
	w, h = clamp(w, 320, 3840), clamp(h, 320, 4000)
	full := args["full_page"] == nil || boolean(args, "full_page")
	// A page that does not answer is not pictured: the browser would show
	// its own error page. One that answers with an error is, but the
	// picture proves nothing.
	status, fault, err := pageStatus(ctx, env.Root, target)
	if err != nil {
		return errResult("%v", err)
	}
	address, err := pageAddress(env.Root, target)
	if err != nil {
		return errResult("%v", err)
	}
	pic := Pic{Address: address, Place: pagePlace(env.Root, address), W: w, H: h, Owner: env.Owner}
	var shot Shot
	if full {
		var view pageAnswer
		shot, view, err = PictureAll(ctx, env, target, w, h, time.Duration(wait)*time.Millisecond)
		pic = view.picture(pic, true)
	} else {
		shot, err = Picture(ctx, env, target, w, h, time.Duration(wait)*time.Millisecond)
	}
	if err != nil {
		return errResult("%v", err)
	}
	var why []string
	if status >= 400 {
		why = append(why, fmt.Sprintf("the page answered with status %d", status))
	}
	if fault != "" {
		why = append(why, fault)
	}
	if shot.ScriptErrors > 0 {
		why = append(why, "the page logged "+countText(shot.ScriptErrors, "script error", "script errors"))
	}
	pic, look := addPicture(env, pic, why)
	msg := fmt.Sprintf("Screenshot #%d attached (%s), saved at %s. %s", pic.N, pic.sizeWords(), shot.Path, look)
	display := fmt.Sprintf("%d×%d", w, h) // the line above names the page
	if pic.Full {
		display += " · full page"
	}
	if status >= 400 {
		display += fmt.Sprintf(" · status %d", status)
	}
	if len(shot.Console) > 0 {
		msg += "\n\nPage console:\n  " + strings.Join(shot.Console, "\n  ")
	}
	switch {
	case shot.ScriptErrors > 0 && blockedOnDisk(shot.Console) && (!strings.Contains(target, "://") || strings.HasPrefix(strings.ToLower(target), "file:")):
		msg += "\nThe browser does not load this page's scripts or data from disk: " + serveHint(env)
	case shot.ScriptErrors > 0:
		msg += "\nA script on the page failed: fix it before judging the picture."
	}
	if shot.ScriptErrors > 0 {
		display += " · " + countText(shot.ScriptErrors, "script error", "script errors")
	}
	png, _ := picture.Fit("image/png", shot.PNG)
	return Result{Content: msg, Images: []Image{{MIME: "image/png", Data: png, Note: pic.Line()}}, Display: display, Link: shot.Path}
}

// pageStatus is the status a page served over http answers a request with
// (0 for a file, or when it is not known), and the error the page shows
// in its body when it shows one ("" for none). The request is a browser's
// (its Accept and User-Agent): a server that sends a single-page app's
// index for every route only to browsers would answer it 404 otherwise.
// An address where nothing answers, or a file that is not there, is an
// error that says so.
func pageStatus(ctx context.Context, root, target string) (status int, fault string, err error) {
	if !strings.Contains(target, "://") {
		return 0, "", nil // a project file: pageAddress says when it is not there
	}
	u, err := url.Parse(target)
	if err != nil {
		return 0, "", nil
	}
	switch strings.ToLower(u.Scheme) {
	case "file":
		p := filePath(u)
		if p != "" && !filepath.IsAbs(p) {
			p = Resolve(root, p)
		}
		if _, err := os.Stat(p); err != nil {
			return 0, "", fmt.Errorf("there is no file at %s: give the page's own path", p)
		}
		return 0, "", nil
	case "http", "https":
	default:
		return 0, "", nil
	}
	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(c, http.MethodGet, target, nil)
	if err != nil {
		return 0, "", nil
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		var dns *net.DNSError
		var op *net.OpError
		switch {
		case ctx.Err() != nil:
			return 0, "", ctx.Err()
		case errors.As(err, &dns):
			return 0, "", fmt.Errorf("there is no such site: %s", u.Host)
		case errors.As(err, &op) && op.Op == "dial":
			return 0, "", fmt.Errorf("nothing answers at %s: start its server first (run_shell_command with is_background), wait until it listens, then take the screenshot", u.Host)
		}
		return 0, "", nil // a certificate a browser may still take: let it try
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	return resp.StatusCode, pageFault(body), nil
}

// filePath is the path of a file address. file:///C:/x and file:///x are
// the path after the host's empty place; file://C:/x, which a browser
// opens too, has the drive where the host goes; file://server/share/x is
// a Windows share.
func filePath(u *url.URL) string {
	p, host := u.Path, u.Host
	switch {
	case host == "" || strings.EqualFold(host, "localhost"):
		if runtime.GOOS == "windows" {
			p = strings.TrimPrefix(p, "/") // /C:/x is C:/x
		}
	case len(host) == 2 && host[1] == ':':
		p = host + p
	case runtime.GOOS == "windows":
		p = "//" + host + p
	}
	return filepath.FromSlash(p)
}

// rePageFault is an error a page shows in its body while it answers 200:
// PHP's (with or without its HTML) and a Python traceback.
var rePageFault = regexp.MustCompile(`(?:<b>)?(?:Fatal error|Parse error|Warning)(?:</b>)?:  ?[^\n]{0,400}? on line (?:<b>)?\d+|Traceback \(most recent call last\)`)

// pageFault is what a page's body says of an error it shows ("" when it
// shows none).
func pageFault(body []byte) string {
	m := rePageFault.Find(body)
	switch {
	case m == nil:
		return ""
	case bytes.HasPrefix(m, []byte("Traceback")):
		return "the page shows a Python traceback"
	}
	return "the page shows a PHP error"
}

// serveHint is how a page opened from disk is served instead: on the
// agent's own port, which the picture's address takes as $KYRO_PORT.
func serveHint(env *Env) string {
	port := "8000"
	if env.Port != 0 {
		port = "$KYRO_PORT"
	}
	return fmt.Sprintf("serve its folder (python -m http.server %s with is_background) and picture http://localhost:%s/ instead.", port, port)
}

// blockedOnDisk reports whether a page opened from a file logged that the
// browser would not load its scripts or data from disk (modules, fetch):
// it works only when served.
func blockedOnDisk(console []string) bool {
	for _, l := range console {
		low := strings.ToLower(l)
		if strings.Contains(low, "cors policy") || strings.Contains(low, "origin 'null'") || strings.Contains(low, "cross origin requests are only supported") {
			return true
		}
	}
	return false
}

// PictureAll pictures all of a page, w pixels wide in a view h high, in a
// headless browser of its own that Kyro drives (the browser tool's): the
// picture is as high as the page, at most fullMost. It gives what the page
// wrote to its console and the page as it was pictured: how high it is and
// what covers it.
func PictureAll(ctx context.Context, env *Env, target string, w, h int, wait time.Duration) (Shot, pageAnswer, error) {
	address, err := pageAddress(env.Root, target)
	if err != nil {
		return Shot{}, pageAnswer{}, err
	}
	c, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	// The page goes wherever it leads, as it does in a screenshot.
	r, err := launchBrowser(c, env.TmpDir, 0, func(string) permission.Decision { return permission.Allow })
	if err != nil {
		if strings.Contains(err.Error(), "no Chrome") {
			err = errors.New("no Chrome, Chromium, Edge or Brave is installed here, so pages cannot be pictured; do not install one: say in your reply that the screen was not checked by eye")
		}
		return Shot{}, pageAnswer{}, err
	}
	defer r.close()
	r.mu.Lock()
	r.chatty, r.pass = true, address
	r.mu.Unlock()
	if err := r.size(c, w, h, false); err != nil {
		return Shot{}, pageAnswer{}, fmt.Errorf("screenshot failed: %v", err)
	}
	var nav struct{ ErrorText string }
	if err := r.call(c, "Page.navigate", map[string]any{"url": address}, &nav); err != nil {
		return Shot{}, pageAnswer{}, fmt.Errorf("screenshot failed: %v", err)
	}
	if e := strings.TrimPrefix(nav.ErrorText, "net::"); e != "" {
		return Shot{}, pageAnswer{}, fmt.Errorf("screenshot failed: the browser could not open %s (%s)", shortAddress(address), e)
	}
	if _, err := r.settle(c, 10*time.Second); err != nil {
		return Shot{}, pageAnswer{}, fmt.Errorf("screenshot failed: %v", err)
	}
	select {
	case <-c.Done():
		return Shot{}, pageAnswer{}, errors.New("screenshot failed: the page took more than 45 seconds")
	case <-time.After(wait):
	}
	png, view, err := r.capture(c, true)
	if err != nil {
		if c.Err() != nil && ctx.Err() == nil {
			err = errors.New("the page took more than 45 seconds")
		}
		return Shot{}, pageAnswer{}, fmt.Errorf("screenshot failed: %v", err)
	}
	dir := env.TmpDir
	if dir == "" {
		dir = os.TempDir()
	}
	out := filepath.Join(dir, fmt.Sprintf("shot-%d.png", fileStamp()))
	if err := os.WriteFile(out, png, 0o600); err != nil {
		return Shot{}, pageAnswer{}, fmt.Errorf("the picture could not be saved: %v", err)
	}
	shot := Shot{PNG: png, Path: out}
	r.mu.Lock()
	lines, _ := r.log.since(0, consoleShow)
	shot.ScriptErrors = r.docErrors
	r.mu.Unlock()
	for _, l := range lines {
		shot.Console = append(shot.Console, env.Secrets.Scrub(l))
	}
	return shot, view, nil
}

// Shot is a picture of a page, with what the page wrote to its console.
type Shot struct {
	PNG          []byte
	Path         string   // where the picture was saved, in the scratch folder
	Console      []string // the first console messages, each with where it came from
	ScriptErrors int      // how many of all of them are script errors
}

// narrowest is the narrowest window a headless browser opens: a page
// pictured in a narrower one is still laid out this wide, then cut.
const narrowest = 500

// Picture pictures a page, an http, https or file address or a file under
// env.Root, w by h pixels in a headless browser, given wait to settle.
// Under the narrowest window the page is held in a frame w by h on a page
// of its own, so it is laid out w wide from the start; a page that cannot
// be framed so, or refuses to be, is pictured in the window as it is.
func Picture(ctx context.Context, env *Env, target string, w, h int, wait time.Duration) (Shot, error) {
	target, err := pageAddress(env.Root, target)
	if err != nil {
		return Shot{}, err
	}
	browser := FindBrowser()
	if _, err := os.Stat(browser); browser == "" || err != nil {
		return Shot{}, errors.New("no Chrome, Chromium, Edge or Brave is installed here, so pages cannot be pictured; do not install one: say in your reply that the screen was not checked by eye")
	}
	dir := env.TmpDir
	if dir == "" {
		dir = os.TempDir()
	}
	os.MkdirAll(dir, 0o700)
	if w < narrowest {
		if frame, stop := framePage(dir, target, w, h); frame != "" {
			shot, log, err := shoot(ctx, browser, dir, frame, w, h, wait)
			stop()
			if err != nil {
				return Shot{}, err
			}
			if !refusedFrame(log, target) {
				shot.Console, shot.ScriptErrors = pageConsole(env, log)
				return shot, nil
			}
			os.Remove(shot.Path)
		}
	}
	shot, log, err := shoot(ctx, browser, dir, target, w, h, wait)
	if err != nil {
		return Shot{}, err
	}
	shot.Console, shot.ScriptErrors = pageConsole(env, log)
	return shot, nil
}

// framePage is the address of a page that holds target in a frame w by h,
// and what ends it, or "" when target cannot be framed so. A frame from
// another site is laid out and timed apart from the page around it, so the
// page is on the target's own site: a file beside other files for a file,
// and for a page served on this machine over http a server of its own on
// the same host, for as long as the picture takes.
func framePage(dir, target string, w, h int) (string, func()) {
	page := []byte(fmt.Sprintf(`<!doctype html><meta charset="utf-8"><style>html,body{margin:0;overflow:hidden}iframe{border:0;width:%dpx;height:%dpx;display:block}</style><iframe src="%s"></iframe>`, w, h, html.EscapeString(target)))
	u, err := url.Parse(target)
	if err != nil {
		return "", nil
	}
	switch strings.ToLower(u.Scheme) {
	case "file":
		p := filepath.Join(dir, fmt.Sprintf("frame-%d.html", fileStamp()))
		if os.WriteFile(p, page, 0o600) != nil {
			return "", nil
		}
		return fileAddress(p), func() { os.Remove(p) }
	case "http":
		host := u.Hostname()
		ips := []string{host}
		if strings.EqualFold(host, "localhost") {
			ips = []string{"127.0.0.1", "::1"}
		} else if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
			return "", nil
		}
		first, err := net.Listen("tcp", net.JoinHostPort(ips[0], "0"))
		if err != nil {
			return "", nil
		}
		port := strconv.Itoa(first.Addr().(*net.TCPAddr).Port)
		srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
			rw.Header().Set("Content-Type", "text/html; charset=utf-8")
			rw.Header().Set("Cache-Control", "no-store")
			rw.Write(page)
		})}
		go srv.Serve(first)
		for _, ip := range ips[1:] {
			if l, err := net.Listen("tcp", net.JoinHostPort(ip, port)); err == nil {
				go srv.Serve(l)
			}
		}
		return "http://" + net.JoinHostPort(host, port) + "/", func() { srv.Close() }
	}
	return "", nil
}

// refusedFrame reports whether the browser's log says target refused to be
// shown in a frame (X-Frame-Options, or a frame-ancestors policy); a frame
// the page holds itself that refuses is the page's own matter.
func refusedFrame(log, target string) bool {
	u, err := url.Parse(target)
	if err != nil || u.Host == "" {
		return false
	}
	origin := u.Scheme + "://" + u.Host
	for _, l := range strings.Split(log, "\n") {
		for _, says := range []string{"Refused to display '", "Refused to frame '"} {
			if _, rest, ok := strings.Cut(l, says); ok && (strings.HasPrefix(rest, origin+"/") || strings.HasPrefix(rest, origin+"'")) {
				return true
			}
		}
	}
	return false
}

// shoot runs the browser once on address with a w by h window, and gives
// the picture and the browser's log.
func shoot(ctx context.Context, browser, dir, address string, w, h int, wait time.Duration) (Shot, string, error) {
	out := filepath.Join(dir, fmt.Sprintf("shot-%d.png", fileStamp()))
	profile, _ := os.MkdirTemp(dir, "browser-")
	defer os.RemoveAll(profile)
	cctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	var stderr bytes.Buffer
	// Until no process of the browser is left, not only the one started
	// (browser_windows.go).
	runErr := runBrowser(cctx, browser, shotArgs(profile, out, address, w, h, wait), &capped{w: &stderr, max: 4 << 20})
	// Windows writes the log to the profile, which goes when this returns.
	log := stderr.String()
	if b, err := os.ReadFile(filepath.Join(profile, "chrome_debug.log")); err == nil {
		log += "\n" + string(b)
	}
	if err := runErr; err != nil && !fileExists(out) {
		msg := strings.TrimSpace(stderr.String())
		// The log says much; its first error says why.
		for _, l := range strings.Split(msg, "\n") {
			if strings.Contains(l, ":ERROR:") || strings.Contains(l, ":FATAL:") {
				msg = l
				break
			}
		}
		if errors.Is(cctx.Err(), context.DeadlineExceeded) {
			msg = "the page took more than 45 seconds"
		}
		return Shot{}, "", fmt.Errorf("screenshot failed: %v %s", err, firstLine(msg, 200))
	}
	b, err := os.ReadFile(out)
	if err != nil {
		return Shot{}, "", errors.New("screenshot failed: no picture was written")
	}
	return Shot{PNG: b, Path: out}, log, nil
}

// shotArgs are the browser's options for a picture of address in out, with
// a w by h window and its profile in profile.
func shotArgs(profile, out, address string, w, h int, wait time.Duration) []string {
	args := []string{"--headless=new", "--disable-gpu", "--hide-scrollbars", "--no-first-run",
		"--no-default-browser-check", "--user-data-dir=" + profile,
		fmt.Sprintf("--window-size=%d,%d", w, h), fmt.Sprintf("--virtual-time-budget=%d", wait.Milliseconds()),
		"--enable-logging=stderr", "--v=0"}
	args = append(append(args, noRelaunch...), "--screenshot="+out, "--", address)
	if runtime.GOOS == "linux" {
		args = append([]string{"--no-sandbox"}, args...)
	}
	return args
}

// fileAddress is the file address of a local path, on every system.
func fileAddress(p string) string {
	s := filepath.ToSlash(p)
	if !strings.HasPrefix(s, "/") {
		s = "/" + s // C:/x is /C:/x
	}
	return (&url.URL{Scheme: "file", Path: s}).String()
}

// pageAddress is the address the browser is given for a screenshot: an
// http, https or file address, or a local file (as a file address). The
// browser reads an argument that starts with "-" as one of its options, so
// nothing else gets through.
func pageAddress(root, target string) (string, error) {
	if strings.HasPrefix(target, "-") {
		return "", fmt.Errorf("%s is not a web address or a file; give an http, https or file address", target)
	}
	if !strings.Contains(target, "://") {
		p := Resolve(root, target)
		if _, err := os.Stat(p); err != nil {
			return "", fmt.Errorf("%s is neither a URL nor an existing file", target)
		}
		return fileAddress(p), nil
	}
	u, err := url.Parse(target)
	if err != nil {
		return "", fmt.Errorf("%s is not a valid address", target)
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		if u.Host == "" {
			return "", fmt.Errorf("%s has no host", target)
		}
	case "file":
	default:
		return "", fmt.Errorf("only http, https and file addresses open in a browser, not %s", target)
	}
	return target, nil
}

// reConsole is a page's console message in the browser's log, in the
// forms Chromium has written it: CONSOLE(12)] or CONSOLE:12].
var reConsole = regexp.MustCompile(`CONSOLE(?:\(\d+\)|:\d+)?\] "(.*)", source: (.*?) \((\d+)\)$`)

// consoleShow is the most console messages a screenshot gives.
const consoleShow = 12

// pageConsole is what the page wrote to its console, from the browser's
// log: the first messages, each cut to 200 characters with the user's
// secrets hidden and where it came from, and how many of all of them are
// script errors.
func pageConsole(env *Env, log string) (lines []string, scriptErrors int) {
	for _, l := range strings.Split(log, "\n") {
		m := reConsole.FindStringSubmatch(strings.TrimRight(l, "\r"))
		if m == nil {
			continue
		}
		msg := m[1]
		if strings.HasPrefix(msg, "Uncaught") || strings.Contains(msg, "Error") {
			scriptErrors++
		}
		if len(lines) == consoleShow {
			continue
		}
		msg = env.Secrets.Scrub(msg)
		if r := []rune(msg); len(r) > 200 {
			msg = string(r[:200]) + "…"
		}
		where := "line " + m[3]
		if src := consoleSource(env.Root, m[2]); src != "" {
			where = src + ":" + m[3]
		}
		lines = append(lines, msg+" ("+env.Secrets.Scrub(where)+")")
	}
	return lines, scriptErrors
}

// consoleSource is where a console message came from, short: a file of the
// project relative to it, or the path of a web address.
func consoleSource(root, src string) string {
	u, err := url.Parse(src)
	if err != nil || u.Scheme == "" {
		return src
	}
	switch strings.ToLower(u.Scheme) {
	case "file":
		p := u.Path
		if runtime.GOOS == "windows" {
			p = strings.TrimPrefix(p, "/") // /C:/x is C:/x
		}
		return filepath.ToSlash(Rel(root, filepath.FromSlash(p)))
	case "http", "https":
		if u.Path == "" {
			return "/"
		}
		return u.Path
	}
	return src
}

func fileExists(p string) bool { fi, err := os.Stat(p); return err == nil && fi.Size() > 0 }

func clamp(v, lo, hi int) int { return max(lo, min(hi, v)) }
