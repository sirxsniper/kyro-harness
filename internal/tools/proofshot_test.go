package tools

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// writePNG writes a picture w by h of two colours, as a page's is.
func writePNG(t *testing.T, p string, w, h int) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.NRGBA{uint8(x), uint8(y), 200, 255})
		}
	}
	var b bytes.Buffer
	png.Encode(&b, img)
	if err := os.WriteFile(p, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A picture the model took itself (Playwright, a capture of its own) and
// reads after the last change counts as a screenshot: wide at 1024 or more,
// narrow at a phone's width, also at twice or three times it; one of a
// single colour counts for nothing.
func TestReadOwnPictureCountsAsShot(t *testing.T) {
	withBrowser(t, true)
	env := newEnv(t)
	env.Checks = []string{"true"}
	run(t, env, WriteFile{}, map[string]any{"file_path": "index.html", "content": "<h1>x</h1>\n<p>a</p>\n<p>b</p>\n"})
	run(t, env, Verify{}, nil)
	blank := image.NewNRGBA(image.Rect(0, 0, 1280, 800))
	var b bytes.Buffer
	png.Encode(&b, blank)
	os.WriteFile(filepath.Join(env.Root, "blank.png"), b.Bytes(), 0o644)
	if r := run(t, env, ReadFile{}, map[string]any{"file_path": "blank.png"}); !strings.Contains(r.Content, "does not count as proof") {
		t.Fatalf("a blank picture: %s", r.Content)
	}
	writePNG(t, filepath.Join(env.Root, "desktop.png"), 1280, 800)
	writePNG(t, filepath.Join(env.Root, "phone.png"), 780, 1688) // 390 wide, twice over
	if r := run(t, env, ReadFile{}, map[string]any{"file_path": "desktop.png"}); !strings.Contains(r.Content, "counts as screenshot #") || !strings.Contains(r.Content, "write for it seen:") {
		t.Fatalf("a wide picture: %s", r.Content)
	}
	if env.State.ReviewPictures("", reviewed); !slices.Contains(env.State.ShotsMissing(), ShotNarrowName+" of index.html") {
		t.Fatalf("a wide picture, reviewed: %v", env.State.ShotsMissing())
	}
	run(t, env, ReadFile{}, map[string]any{"file_path": "phone.png"})
	if env.State.ReviewPictures("", reviewed); env.State.Unverified() {
		t.Fatal("a phone's picture, reviewed, completes it")
	}
	// One taken before the last change is not of the files as they are.
	run(t, env, WriteFile{}, map[string]any{"file_path": "index.html", "content": "<h1>y</h1>\n<p>c</p>\n<p>d</p>\n"})
	old := time.Now().Add(-time.Hour)
	os.Chtimes(filepath.Join(env.Root, "desktop.png"), old, old)
	if r := run(t, env, ReadFile{}, map[string]any{"file_path": "desktop.png"}); strings.Contains(r.Content, "counts as screenshot") {
		t.Fatalf("an old picture: %s", r.Content)
	}
}

// A screenshot of a page whose script fails, of an error page, or of a
// server that does not answer counts for nothing; one of a page that
// works does.
func TestShotWithScriptErrorsIsNotProof(t *testing.T) {
	if FindBrowser() == "" {
		t.Skip("no browser installed")
	}
	env := newEnv(t)
	env.Checks = []string{"true"}
	mux := http.NewServeMux()
	mux.HandleFunc("/ok", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<!doctype html><h1>Fine</h1>"))
	})
	mux.HandleFunc("/broken", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<!doctype html><h1>Broken</h1><script>undefinedCall()</script>"))
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	run(t, env, WriteFile{}, map[string]any{"file_path": "style.css", "content": "h1 { color: red }\np { margin: 0 }\nb { color: blue }\n"})
	run(t, env, Verify{}, nil)
	r := run(t, env, Screenshot{}, map[string]any{"url": srv.URL + "/broken"})
	if r.IsError || !strings.Contains(r.Content, "does not count as proof: the page logged 1 script error") || !slices.Contains(env.State.ShotsMissing(), ShotWideName) {
		t.Fatalf("a page with a script error: %s", r.Content)
	}
	r = run(t, env, Screenshot{}, map[string]any{"url": srv.URL + "/missing"})
	if r.IsError || !strings.Contains(r.Content, "status 404") || !slices.Contains(env.State.ShotsMissing(), ShotWideName) {
		t.Fatalf("an error page: %s", r.Content)
	}
	dead := httptest.NewServer(http.NotFoundHandler())
	gone := dead.URL
	dead.Close()
	if r := run(t, env, Screenshot{}, map[string]any{"url": gone}); !r.IsError || !strings.Contains(r.Content, "nothing answers") {
		t.Fatalf("a server not started: %s", r.Content)
	}
	if r := run(t, env, Screenshot{}, map[string]any{"url": fileAddress(filepath.Join(env.Root, "nope.html"))}); !r.IsError || !strings.Contains(r.Content, "there is no file") {
		t.Fatalf("a file that is not there: %s", r.Content)
	}
	before := time.Now()
	r = run(t, env, Screenshot{}, map[string]any{"url": srv.URL + "/ok"})
	if r.IsError || strings.Contains(r.Content, "does not count") || !strings.Contains(env.State.PictureStanding("", before), "Still to take after your last change: "+ShotNarrowName) {
		t.Fatalf("a page that works, wide: %s", r.Content)
	}
	if !strings.Contains(r.Content, "write for it seen:, wrong: and missing: (what the request asks to see here") {
		t.Fatalf("the picture is held against the request: %s", r.Content)
	}
	r = run(t, env, Screenshot{}, map[string]any{"url": srv.URL + "/ok", "width": 390, "height": 844})
	if r.IsError || !env.State.Unverified() {
		t.Fatalf("and narrow, not looked at yet: %s", r.Content)
	}
	if env.State.ReviewPictures("", reviewed+"\n"+reviewed); env.State.Unverified() {
		t.Fatal("both pictures, reviewed, verify it")
	}
}

// The browser sizes the page as a phone's, and its screenshots count as
// the shots they are: narrow on the phone, wide at the default, and none
// of a page whose script failed.
func TestBrowserViewportShots(t *testing.T) {
	u := newBrowserUser(t, nil)
	u.env.Checks = []string{"true"}
	run(t, u.env, WriteFile{}, map[string]any{"file_path": "style.css", "content": "h1 { color: red }\np { margin: 0 }\nb { color: blue }\n"})
	run(t, u.env, Verify{}, nil)
	page := serve(t, "", `<!doctype html><meta name="viewport" content="width=device-width"><p id="w"></p>
<script>function show() { document.getElementById("w").textContent = "wide " + innerWidth }
show(); addEventListener("resize", show); addEventListener("keydown", function (e) { document.title = "down " + e.key })</script>`)
	broken := serve(t, "", "<!doctype html><p>x</p><script>nope()</script>")
	u.do("open", list("url", broken))
	u.do("screenshot", nil, "does not count as proof", "script error")
	u.do("open", list("url", page), "wide 1280")
	u.do("viewport", list("mobile", true), "390×844, as a phone")
	u.do("read", nil, "wide 390")
	before := time.Now()
	u.do("screenshot", nil, "390×844", "write for it seen:")
	if got := u.env.State.PictureStanding("", before); !strings.Contains(got, "Still to take after your last change: "+ShotWideName) {
		t.Fatalf("after the narrow one: %q", got)
	}
	u.do("press", list("text", "ArrowRight", "hold_ms", 300), "Held ArrowRight for 300 ms", `"down ArrowRight"`)
	u.do("wait", list("ms", 200), "Waited 200 ms.")
	u.do("viewport", list("width", 1280, "height", 800), "1280×800")
	u.do("screenshot", nil, "Screenshot #3 of what is in view")
	if u.env.State.ReviewPictures("", reviewed+"\n"+reviewed); u.env.State.Unverified() {
		t.Fatal("a narrow and a wide shot after the checks, reviewed, verify the page")
	}
	if got := u.env.State.Pictures(before); len(got) != 2 || got[1].State != "after press ArrowRight" || !got[1].Full {
		t.Fatalf("the pictures say what they show: %+v", got)
	}
}

// A window is pictured only of a program this session started.
func TestWindowShotOnlyOfThisSessionsPrograms(t *testing.T) {
	old := WindowShotsWork
	WindowShotsWork = func() bool { return true }
	t.Cleanup(func() { WindowShotsWork = old })
	env := newEnv(t)
	env.BG = NewBackground()
	r := run(t, env, Screenshot{}, map[string]any{"window": "Calculator"})
	if !r.IsError || !strings.Contains(r.Content, "no program of this session is running") {
		t.Fatalf("no job: %s", r.Content)
	}
	if r := run(t, env, Screenshot{}, map[string]any{}); !r.IsError || !strings.Contains(r.Content, "url is required, or window") {
		t.Fatalf("neither: %s", r.Content)
	}
}

// A window of a program the session started is pictured (Windows; it opens
// a window off the screen for a moment, so it runs only when asked for with
// KYRO_WINDOW_TEST=1).
func TestWindowShotOfAJob(t *testing.T) {
	if runtime.GOOS != "windows" || os.Getenv("KYRO_WINDOW_TEST") == "" {
		t.Skip("opens a window: set KYRO_WINDOW_TEST=1 on Windows")
	}
	if _, err := exec.LookPath("powershell"); err != nil {
		t.Skip("no powershell")
	}
	env := newEnv(t)
	env.BG = NewBackground()
	t.Cleanup(env.BG.StopAll)
	script := filepath.Join(env.Root, "win.ps1")
	os.WriteFile(script, []byte("Add-Type -AssemblyName System.Windows.Forms\n"+
		"$f = New-Object System.Windows.Forms.Form\n$f.Text = 'Kyro window test'\n$f.StartPosition = 'Manual'\n"+
		"$f.Location = New-Object System.Drawing.Point(-3000, -3000)\n$f.Size = New-Object System.Drawing.Size(400, 300)\n$f.ShowInTaskbar = $false\n"+
		"$l = New-Object System.Windows.Forms.Label\n$l.Text = 'Hello from the window'\n$l.AutoSize = $true\n$f.Controls.Add($l)\n"+
		"$t = New-Object System.Windows.Forms.Timer\n$t.Interval = 20000\n$t.Add_Tick({ $f.Close() })\n$t.Start()\n[void]$f.ShowDialog()\n"), 0o644)
	r := run(t, env, RunShell{}, map[string]any{"command": "powershell -NoProfile -ExecutionPolicy Bypass -File " + filepath.ToSlash(script), "is_background": true})
	if r.IsError {
		t.Fatal(r.Content)
	}
	env.State.MarkChange(filepath.Join(env.Root, "app.py"), Delta{Made: true, Sized: true, Added: 9, Screen: ScreenWindow})
	shot := run(t, env, Screenshot{}, map[string]any{"window": "Kyro window test", "wait_ms": 500})
	if shot.IsError || len(shot.Images) != 1 || !strings.Contains(shot.Content, `"Kyro window test"`) {
		t.Fatalf("the window: %+v", shot.Content)
	}
	if w, h := pngSize(shot.Images[0].Data); w < 300 || h < 200 {
		t.Fatalf("the picture is %dx%d", w, h)
	}
	if env.State.WindowChanged() {
		t.Fatal("the window shot pictured the changed window")
	}
}
