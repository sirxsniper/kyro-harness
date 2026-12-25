package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// fakeBrowser stands in for Chromium: it writes a picture where it is told
// and prints the given log lines on stderr, as Chromium does with
// --enable-logging=stderr.
func fakeBrowser(t *testing.T, log string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in browser is a shell script")
	}
	dir := t.TempDir()
	logFile := filepath.Join(dir, "log.txt")
	os.WriteFile(logFile, []byte(log), 0o644)
	// Shell built-ins only: PATH leads nowhere, so no real browser is found.
	script := "#!/bin/sh\nfor a in \"$@\"; do case \"$a\" in --screenshot=*) printf 'PNG' > \"${a#--screenshot=}\";; esac; done\n" +
		"while IFS= read -r l; do printf '%s\\n' \"$l\" >&2; done < '" + logFile + "'\n"
	browser := filepath.Join(dir, "browser.sh")
	os.WriteFile(browser, []byte(script), 0o755)
	t.Setenv("PATH", filepath.Join(dir, "none"))
	t.Setenv("KYRO_BROWSER", browser)
}

// A page whose script throws: the picture comes back with the page's
// console, where each message came from, and a warning to fix the script
// before judging the picture.
func TestScreenshotGivesThePageConsole(t *testing.T) {
	env := newEnv(t)
	page := filepath.Join(env.Root, "web", "index.html")
	os.MkdirAll(filepath.Dir(page), 0o755)
	os.WriteFile(page, []byte("<p>Hello</p>"), 0o644)
	fakeBrowser(t, strings.Join([]string{
		"[1:1:1127/101010.1:INFO:CONSOLE:3] \"first log line\", source: file://" + filepath.ToSlash(page) + " (3)",
		"[1:1:1127/101010.2:INFO:CONSOLE(5)] \"Uncaught TypeError: Cannot set properties of null (setting 'textContent')\", source: file://" + filepath.ToSlash(page) + " (5)",
		"[1:1:1127/101010.3:INFO:CONSOLE:9] \"from the app\", source: http://localhost:8080/static/app.js?v=2 (9)",
		"[1:1:1127/101010.4:WARNING:other.cc(12)] not a console line",
	}, "\n")+"\n")
	r := run(t, env, Screenshot{}, map[string]any{"url": "web/index.html", "full_page": false})
	if r.IsError || len(r.Images) != 1 {
		t.Fatalf("%+v", r)
	}
	want := "\n\nPage console:\n" +
		"  first log line (web/index.html:3)\n" +
		"  Uncaught TypeError: Cannot set properties of null (setting 'textContent') (web/index.html:5)\n" +
		"  from the app (/static/app.js:9)\n" +
		"A script on the page failed: fix it before judging the picture."
	if !strings.HasSuffix(r.Content, want) {
		t.Fatalf("got\n%s", r.Content)
	}
	if r.Display != "1280×800 · 1 script error" {
		t.Fatalf("display %q", r.Display)
	}
}

// A clean page has no console block; a chatty one gives the first 12
// messages, each cut, with the user's secrets hidden.
func TestScreenshotConsoleIsShortAndClean(t *testing.T) {
	env := newEnv(t)
	os.WriteFile(filepath.Join(env.Root, "p.html"), []byte("<p>x</p>"), 0o644)
	fakeBrowser(t, "[1:1:1:INFO:other.cc(1)] started\n")
	if r := run(t, env, Screenshot{}, map[string]any{"url": "p.html", "full_page": false}); r.IsError || strings.Contains(r.Content, "Page console") || r.Display != "1280×800" {
		t.Fatalf("a clean page: %+v", r)
	}

	env.Secrets = NewSecrets()
	env.Secrets.Keep("password: Hunter2!x")
	var log strings.Builder
	for i := 1; i <= 50; i++ {
		fmt.Fprintf(&log, "[1:1:1:INFO:CONSOLE:%d] \"message %d Hunter2!x %s\", source: http://localhost/a.js (%d)\n", i, i, strings.Repeat("y", 300), i)
	}
	fakeBrowser(t, log.String())
	r := run(t, env, Screenshot{}, map[string]any{"url": "p.html", "full_page": false})
	block := r.Content[strings.Index(r.Content, "Page console:"):]
	if n := strings.Count(block, "\n  message "); n != 12 {
		t.Fatalf("%d messages, want 12", n)
	}
	if strings.Contains(r.Content, "Hunter2!x") || strings.Contains(r.Content, "message 13 ") {
		t.Fatalf("secret or message 13 shown")
	}
	for _, l := range strings.Split(block, "\n")[1:] {
		if len([]rune(l)) > 2+201+len(" (/a.js:12)") {
			t.Fatalf("a message is not cut: %d characters", len([]rune(l)))
		}
	}
}
