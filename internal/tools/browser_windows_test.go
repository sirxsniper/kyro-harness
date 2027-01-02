//go:build windows

package tools

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// fakePID is the process number the fake browser's second process wrote
// to file, once it has.
func fakePID(t *testing.T, file string) uint32 {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if b, err := os.ReadFile(file); err == nil && len(b) > 0 {
			n, err := strconv.ParseUint(string(b), 10, 32)
			if err != nil {
				t.Fatalf("the fake browser wrote %q", b)
			}
			return uint32(n)
		}
	}
	t.Fatal("the fake browser did not start itself again")
	return 0
}

// processRuns reports whether process pid is still running.
func processRuns(pid uint32) bool {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, pid)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	ev, _ := windows.WaitForSingleObject(h, 0)
	return ev == uint32(windows.WAIT_TIMEOUT)
}

// A browser that starts itself again (as Chrome and Edge started elevated
// do, for a reason noRelaunch might not cover) ends the process Kyro
// started at once and goes on in the new one: it is not taken for ended
// until that one has ended too, by itself or because Kyro ended it.
func TestBrowserThatStartsAgainIsWatched(t *testing.T) {
	dir := t.TempDir()
	pidFile, stop := filepath.Join(dir, "pid"), filepath.Join(dir, "stop")
	t.Setenv("KYRO_TEST_FAKE_BROWSER", "hand")
	t.Setenv("KYRO_TEST_FAKE_BROWSER_PID", pidFile)
	t.Setenv("KYRO_TEST_FAKE_BROWSER_STOP", stop)
	for _, ends := range []string{"by itself", "when ended"} {
		os.Remove(pidFile)
		os.Remove(stop)
		p, err := startBrowser(os.Args[0], []string{"--headless=new", "--user-data-dir=" + dir, "about:blank"})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.kill)
		pid := fakePID(t, pidFile)
		select {
		case <-p.done:
			t.Fatal("taken for ended as it started itself again")
		case <-time.After(700 * time.Millisecond):
		}
		if !processRuns(pid) {
			t.Fatal("the browser's second process is not running")
		}
		if ends == "by itself" {
			os.WriteFile(stop, nil, 0o600)
		} else {
			p.kill()
		}
		select {
		case <-p.done:
		case <-time.After(15 * time.Second):
			t.Fatalf("not taken for ended %s", ends)
		}
		if processRuns(pid) {
			t.Fatalf("taken for ended %s while its second process runs", ends)
		}
		p.kill()
	}
}

// A picture from a browser that starts itself again is made by its new
// process: it is waited for, not taken as never made. One from a browser
// that goes on in the process started comes with its log, as always.
func TestPictureOfABrowserThatStartsAgain(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "pid")
	t.Setenv("KYRO_TEST_FAKE_BROWSER_PID", pidFile)
	for _, mode := range []string{"hand", "browser"} {
		os.Remove(pidFile)
		t.Setenv("KYRO_TEST_FAKE_BROWSER", mode)
		shot, log, err := shoot(context.Background(), os.Args[0], dir, "file:///C:/page.html", 390, 844, 0)
		if err != nil || len(shot.PNG) == 0 {
			t.Fatalf("%s: no picture (%v)", mode, err)
		}
		if pid := fakePID(t, pidFile); processRuns(pid) {
			t.Fatalf("%s: the picture was taken while the browser ran", mode)
		}
		if mode == "browser" && !strings.Contains(log, `"drawn"`) {
			t.Fatalf("the browser's log is not kept: %q", log)
		}
	}
}

// Edge started with a compatibility layer named in its environment
// (__COMPAT_LAYER, which Windows's Administrator protection sets, as
// programs and users may) starts itself again without it: the page and the
// picture work all the same, the picture with what the page logged.
func TestEdgeWithACompatibilityLayer(t *testing.T) {
	edge := filepath.Join(os.Getenv("ProgramFiles(x86)"), `Microsoft\Edge\Application\msedge.exe`)
	if _, err := os.Stat(edge); err != nil {
		t.Skip("Edge is not installed")
	}
	t.Setenv("KYRO_BROWSER", edge)
	t.Setenv("__COMPAT_LAYER", "RunAsInvoker")
	u := newBrowserUser(t, nil)
	page := filepath.Join(u.env.Root, "page.html")
	if err := os.WriteFile(page, []byte(`<!doctype html><title>Edge</title><p>Two people.</p><script>console.log("drawn")</script>`), 0o600); err != nil {
		t.Fatal(err)
	}
	u.do("open", list("url", fileAddress(page)), "Two people.")
	closeBrowsers(5 * time.Minute)
	shot, log, err := shoot(context.Background(), edge, t.TempDir(), fileAddress(page), 390, 844, 500*time.Millisecond)
	if err != nil || len(shot.PNG) == 0 {
		t.Fatalf("no picture: %v", err)
	}
	if !strings.Contains(log, `"drawn"`) {
		t.Fatalf("what the page logged is not in the browser's log: %q", log[max(0, len(log)-2000):])
	}
}
