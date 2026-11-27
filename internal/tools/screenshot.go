package tools

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

type Screenshot struct{}

func (Screenshot) Name() string { return "screenshot" }

func (Screenshot) Description() string {
	return "Picture a web page in a headless browser to check how it looks; the page's console messages and script errors come back with it. For layout changes check 1280×800 and 390×844."
}

func (Screenshot) Schema() map[string]any {
	return schema([]string{"url"}, map[string]any{
		"url":     prop("string", "http(s) URL or local file."),
		"width":   prop("integer", "Pixels (default 1280)."),
		"height":  prop("integer", "Pixels (default 800)."),
		"wait_ms": prop("integer", "Extra settle time in ms (default 1500)."),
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

func (Screenshot) Run(ctx context.Context, env *Env, args map[string]any) Result {
	target := strings.TrimSpace(str(args, "url"))
	if target == "" {
		return errResult("url is required")
	}
	target, err := pageAddress(env.Root, target)
	if err != nil {
		return errResult("%v", err)
	}
	w, h := num(args, "width", 1280), num(args, "height", 800)
	w, h = clamp(w, 320, 3840), clamp(h, 320, 4000)
	wait := clamp(num(args, "wait_ms", 1500), 0, 15000)
	browser := FindBrowser()
	if _, err := os.Stat(browser); browser == "" || err != nil {
		return errResult("no Chrome, Chromium, Edge or Brave is installed here, so pages cannot be pictured; do not install one: say in your reply that the screen was not checked by eye")
	}
	dir := env.TmpDir
	if dir == "" {
		dir = os.TempDir()
	}
	os.MkdirAll(dir, 0o700)
	out := filepath.Join(dir, fmt.Sprintf("shot-%d.png", time.Now().UnixNano()))
	profile, _ := os.MkdirTemp(dir, "browser-")
	defer os.RemoveAll(profile)
	cctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, browser, "--headless=new", "--disable-gpu", "--hide-scrollbars", "--no-first-run",
		"--no-default-browser-check", "--user-data-dir="+profile,
		fmt.Sprintf("--window-size=%d,%d", w, h), fmt.Sprintf("--virtual-time-budget=%d", wait),
		"--enable-logging=stderr", "--v=0", "--screenshot="+out, "--", target)
	if runtime.GOOS == "linux" {
		cmd.Args = append(cmd.Args[:1], append([]string{"--no-sandbox"}, cmd.Args[1:]...)...)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &capped{w: &stderr, max: 4 << 20}
	runErr := cmd.Run()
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
		return errResult("screenshot failed: %v %s", err, firstLine(msg, 200))
	}
	b, err := os.ReadFile(out)
	if err != nil {
		return errResult("screenshot failed: no picture was written")
	}
	note := fmt.Sprintf("screenshot of %s at %d×%d", str(args, "url"), w, h)
	verified := env.State.RecordShot(note)
	msg := fmt.Sprintf("Screenshot attached (%d×%d), saved at %s. Look at it and say what is right and what is wrong.", w, h, out)
	if verified {
		msg += " Verified: checks had already passed and the screen is now checked."
	}
	display := fmt.Sprintf("%d×%d", w, h) // the line above names the page
	lines, failed := pageConsole(env, log)
	if len(lines) > 0 {
		msg += "\n\nPage console:\n  " + strings.Join(lines, "\n  ")
	}
	if failed > 0 {
		msg += "\nA script on the page failed: fix it before judging the picture."
		display += " · " + countText(failed, "script error", "script errors")
	}
	return Result{Content: msg, Images: []Image{{MIME: "image/png", Data: b, Note: note}}, Display: display}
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
		return (&url.URL{Scheme: "file", Path: p}).String(), nil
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
		return "", fmt.Errorf("only http, https and file addresses can be pictured, not %s", target)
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
