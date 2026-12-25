package tools

import (
	"bytes"
	"context"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// widthPage writes the window's width when it loads and again later, and
// sizes a canvas to it, as a game does.
const widthPage = `<!doctype html><meta name="viewport" content="width=device-width, initial-scale=1"><body style="margin:0">
<canvas id="c" style="display:block"></canvas>
<script>console.log("load " + innerWidth + " doc " + document.documentElement.clientWidth);
var c = document.getElementById("c"); c.width = innerWidth; c.height = 100;
setTimeout(function () { console.log("later " + innerWidth) }, 300)</script>`

// A page pictured at 390x844 is laid out 390 wide from the moment it
// loads, though the browser keeps its window at least 500 wide, and what
// the page writes to its console still comes back; a page that refuses to
// be framed is still pictured.
func TestPhonePictureIsPhoneWide(t *testing.T) {
	if FindBrowser() == "" {
		t.Skip("no browser installed")
	}
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "index.html"), []byte(widthPage), 0o644)
	env := &Env{Root: root, TmpDir: t.TempDir(), State: NewState()}
	look := func(target string) Shot {
		t.Helper()
		shot, err := Picture(context.Background(), env, target, 390, 844, time.Second)
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(shot.PNG))
		if err != nil {
			t.Fatal(err)
		}
		if b := img.Bounds(); b.Dx() != 390 || b.Dy() != 844 {
			t.Fatalf("%s: the picture is %dx%d", target, b.Dx(), b.Dy())
		}
		return shot
	}
	served := serve(t, "", widthPage)
	for _, target := range []string{"index.html", served, strings.Replace(served, "127.0.0.1", "localhost", 1)} {
		shot := look(target)
		got := strings.Join(shot.Console, "\n")
		if !strings.Contains(got, "load 390 doc 390") || !strings.Contains(got, "later 390") {
			t.Errorf("%s: the page is 390 wide from the start: %q", target, got)
		}
		if shot.ScriptErrors != 0 {
			t.Errorf("%s: %d script errors", target, shot.ScriptErrors)
		}
	}
	shot := look(serve(t, "DENY", widthPage))
	if got := strings.Join(shot.Console, "\n"); !strings.Contains(got, "load ") || strings.Contains(got, "Refused") {
		t.Errorf("a page that refuses frames is pictured as it is: %q", got)
	}
	if entries, _ := os.ReadDir(env.TmpDir); len(entries) != 4 {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("only the pictures stay in the scratch folder: %v", names)
	}
}

// serve serves page at a local address, with X-Frame-Options when frame is
// not empty.
func serve(t *testing.T, frame, page string) string {
	srv := pageServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if frame != "" {
			w.Header().Set("X-Frame-Options", frame)
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(page))
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/"
}

// chromeRefuses lists the ports above 1023 that Chrome will not open
// (ERR_UNSAFE_PORT). Windows can hand out free ports from 1024 up.
var chromeRefuses = map[int]bool{1719: true, 1720: true, 1723: true, 2049: true, 3659: true, 4045: true, 4190: true,
	5060: true, 5061: true, 6000: true, 6566: true, 6665: true, 6666: true, 6667: true, 6668: true, 6669: true,
	6679: true, 6697: true, 10080: true}

// pageServer is httptest.NewServer on a port Chrome opens.
func pageServer(h http.Handler) *httptest.Server {
	s := httptest.NewUnstartedServer(h)
	for chromeRefuses[s.Listener.Addr().(*net.TCPAddr).Port] {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			panic(err)
		}
		s.Listener.Close()
		s.Listener = l
	}
	s.Start()
	return s
}

func TestRefusedFrame(t *testing.T) {
	log := `[1:1:1129/050618.885333:INFO:CONSOLE:1] "Refused to display 'http://127.0.0.1:18767/' in a frame because it set 'X-Frame-Options' to 'deny'.", source: chrome-error://chromewebdata/ (1)`
	if !refusedFrame(log, "http://127.0.0.1:18767/page.html") {
		t.Error("the page itself refused")
	}
	if refusedFrame(log, "http://127.0.0.1:5173/") || refusedFrame(log, "file:///tmp/x/index.html") {
		t.Error("a frame of the page's own refused, not the page")
	}
	csp := `"Refused to frame 'http://localhost:3000/' because an ancestor violates the following Content Security Policy directive: "frame-ancestors 'none'".", source: (0)`
	if !refusedFrame(csp, "http://localhost:3000/") {
		t.Error("a frame-ancestors policy refuses too")
	}
}
