package tools

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The browser reads an argument that starts with "-" as one of its options:
// screenshot gives it only http, https and file addresses, after "--" (a
// picture of all of the page gives the address over the debugging port).
func TestScreenshotGivesTheBrowserOnlyAnAddress(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in browser is a shell script")
	}
	env := newEnv(t)
	argv := filepath.Join(t.TempDir(), "argv.txt")
	browser := filepath.Join(t.TempDir(), "browser.sh")
	os.WriteFile(browser, []byte("#!/bin/sh\nfor a in \"$@\"; do echo \"$a\"; done > '"+argv+"'\nexit 1\n"), 0o755)
	t.Setenv("PATH", filepath.Join(t.TempDir(), "none"))
	t.Setenv("KYRO_BROWSER", browser)

	for _, u := range []string{
		"--renderer-cmd-prefix=/bin/sh /proj/x.sh ://",
		" --renderer-cmd-prefix=/bin/sh -c id #://x",
		"-x",
		"chrome://settings",
		"javascript://%0aalert(1)",
		"view-source:http://example.com/",
		"http://",
	} {
		os.Remove(argv)
		r := run(t, env, Screenshot{}, map[string]any{"url": u})
		if !r.IsError {
			t.Fatalf("%q must be refused: %+v", u, r)
		}
		if _, err := os.Stat(argv); err == nil {
			t.Fatalf("%q reached the browser", u)
		}
	}

	os.WriteFile(filepath.Join(env.Root, "page.html"), []byte("<p>hi</p>\n"), 0o644)
	// A local address is pictured only where something answers.
	srv := pageServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("<p>hi</p>")) }))
	defer srv.Close()
	local := fmt.Sprintf("http://localhost:%d/a?b=-c", srv.Listener.Addr().(*net.TCPAddr).Port)
	for u, want := range map[string]string{
		local:                  local,
		"HTTPS://example.com/": "HTTPS://example.com/",
		"page.html":            "file://" + filepath.ToSlash(filepath.Join(env.Root, "page.html")),
	} {
		os.Remove(argv)
		run(t, env, Screenshot{}, map[string]any{"url": u, "full_page": false})
		b, err := os.ReadFile(argv)
		if err != nil {
			t.Fatalf("%q did not reach the browser", u)
		}
		args := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
		if len(args) < 2 || args[len(args)-2] != "--" || args[len(args)-1] != want {
			t.Fatalf("%q: the browser got %q, want \"--\" then %q last", u, args, want)
		}
	}
	if r := run(t, env, Screenshot{}, map[string]any{"url": "missing.html"}); !r.IsError || !strings.Contains(r.Content, "neither a URL nor an existing file") {
		t.Fatalf("a missing file: %+v", r)
	}
}
