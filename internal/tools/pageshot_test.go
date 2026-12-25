package tools

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"
)

// widthProbe is a page that writes how wide it is laid out.
const widthProbe = `<!doctype html><meta name="viewport" content="width=device-width"><p id="w"></p>
<script>document.getElementById("w").textContent = "laid out " + innerWidth + "x" + innerHeight</script>`

// open lays the page out at the size it is given, from the start: a phone's,
// or any other.
func TestBrowserOpensAtTheSizeAsked(t *testing.T) {
	u := newBrowserUser(t, nil)
	page := serve(t, "", widthProbe)
	u.do("open", list("url", page, "width", 390, "height", 844), "laid out 390x844", "The page is 390×844.")
	if r := u.try("screenshot"); !strings.Contains(r.Content, "(390×844)") {
		t.Fatalf("the picture is the size opened at: %s", r.Content)
	}
	u.do("open", list("url", page, "mobile", true), "The page is 390×844.")
	u.do("open", list("url", page), "laid out 390x844") // the size holds, as a viewport's does
	if got := BrowserWords(map[string]any{"action": "open", "url": page, "width": 1024}, nil); got != "open "+page+" at 1024×800" {
		t.Fatalf("words: %q", got)
	}
}

// menuPage has a menu that opens fixed over the page, a fixed header and a
// form under them.
const menuPage = `<!doctype html><meta name="viewport" content="width=device-width"><style>body{margin:0;font:16px sans-serif}
header{position:fixed;top:0;left:0;right:0;height:60px;background:#222;color:#fff}
#menu{display:none;position:fixed;top:60px;left:0;right:0;bottom:0;background:#fff;z-index:5}
#menu.open{display:block} main{padding-top:70px} section{height:400px;border-bottom:1px solid #ccc}</style>
<header><button id="b" onclick="document.getElementById('menu').classList.toggle('open')">Menu</button></header>
<nav id="menu"><a href="#a">Coffee</a></nav>
<main><section>Hero</section><section><form><label>Name <input name="n"></label><button type="button">Send</button></form></section><section>Hours</section></main>`

// stickyMenuPage has a sticky header whose menu opens below it, over the
// form, as a landing page's often does.
const stickyMenuPage = `<!doctype html><meta name="viewport" content="width=device-width"><style>body{margin:0;font:16px sans-serif}
.site-header{position:sticky;top:0;height:60px;background:#222;color:#fff;z-index:10}
.site-nav{display:none;position:absolute;top:100%;left:0;right:0;height:600px;background:#fff}
.site-nav.open{display:block} section{height:400px;border-bottom:1px solid #ccc}</style>
<header class="site-header"><button onclick="document.querySelector('.site-nav').classList.toggle('open')">Menu</button><nav class="site-nav"><a href="#a">Coffee</a></nav></header>
<main><section><form><label>Name <input name="n"></label><button type="button">Send</button></form></section><section>Hours</section></main>`

// A picture with an open menu over the page is no proof of the page under
// it, and says what covers it, also when the menu opens from a sticky
// header; a fixed or sticky header does not cover the page, nor does a
// fixed layer with no page under it (an app, a game).
func TestCoveredPictureIsNoProof(t *testing.T) {
	u := newBrowserUser(t, nil)
	u.env.State.MarkChanged(u.env.Root + "/style.css")
	page := serve(t, "", menuPage)
	u.do("open", list("url", page, "mobile", true))
	r := u.do("screenshot", list("full", true), "write for it seen:")
	if strings.Contains(r, "covers") {
		t.Fatalf("a fixed header covers nothing: %s", r)
	}
	u.do("click", list("ref", u.ref(`button "Menu"`)))
	r = u.do("screenshot", list("full", true), "It is no proof of the page under it: nav#menu (", "% of the view) is over it")
	pics := u.env.State.Pictures(u.env.State.now().Add(-time.Hour))
	last := pics[len(pics)-1]
	if last.NoProof == "" || !strings.HasPrefix(last.Covered, "nav#menu") || last.State != `after click on button "Menu"` || !strings.Contains(last.Line(), "covered by nav#menu") {
		t.Fatalf("the picture: %+v", last)
	}
	sticky := serve(t, "", stickyMenuPage)
	u.do("open", list("url", sticky, "mobile", true))
	if r := u.do("screenshot", list("full", true)); strings.Contains(r, "covers") || strings.Contains(r, "no proof") {
		t.Fatalf("a sticky header covers nothing: %s", r)
	}
	u.do("click", list("ref", u.ref(`button "Menu"`)))
	u.do("screenshot", list("full", true), "It is no proof of the page under it: header.site-header (")
	app := serve(t, "", `<!doctype html><style>body{margin:0}#app{position:fixed;inset:0;background:#036}</style><div id="app"><canvas width="300" height="150"></canvas><p>Score 0</p></div>`)
	u.do("open", list("url", app))
	if r := u.do("screenshot", nil); strings.Contains(r, "no proof") {
		t.Fatalf("an app that fills the window is the page: %s", r)
	}
}

// heroPage is a page a screen high, then more below it.
const heroPage = `<!doctype html><meta name="viewport" content="width=device-width"><style>body{margin:0}.hero{height:100vh;background:#c00}.rest{height:1500px;background:#0c0}</style>
<div class="hero"></div><div class="rest"></div>`

// A screenshot pictures all of the page by default, laid out in a view of
// the size given, so a part a screen high stays a screen high; with
// full_page false it is the top of the page. The browser's screenshot with
// full does the same, and one of what is in view of a longer page is no
// proof of all of it.
func TestPicturesOfAllOfThePage(t *testing.T) {
	if FindBrowser() == "" {
		t.Skip("no browser installed")
	}
	env := newEnv(t)
	env.State.MarkChanged(env.Root + "/style.css")
	page := serve(t, "", heroPage)
	size := func(r Result) (image.Image, int, int) {
		t.Helper()
		b, err := os.ReadFile(r.Link) // as taken: the model's copy is scaled to fit
		if r.IsError || err != nil {
			t.Fatalf("%v: %+v", err, r)
		}
		img, err := png.Decode(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		return img, img.Bounds().Dx(), img.Bounds().Dy()
	}
	r := run(t, env, Screenshot{}, map[string]any{"url": page, "width": 390, "height": 844})
	img, w, h := size(r)
	red := func(y int) bool { c, _, _, _ := img.At(10, y).RGBA(); return c>>8 > 150 }
	if w != 390 || h != 844+1500 || !red(840) || red(850) || !strings.Contains(r.Content, "the whole page 2344 px high") || r.Display != "390×844 · full page" {
		t.Fatalf("all of the page: %dx%d, red at 840 %v and 850 %v: %s (%s)", w, h, red(840), red(850), r.Content, r.Display)
	}
	if _, w, h := size(run(t, env, Screenshot{}, map[string]any{"url": page, "width": 390, "height": 844, "full_page": false})); w != 390 || h != 844 {
		t.Fatalf("the top of it: %dx%d", w, h)
	}

	u := newBrowserUser(t, nil)
	u.env.State.MarkChanged(u.env.Root + "/style.css")
	u.do("open", list("url", page))
	r = u.try("screenshot")
	if _, w, h := size(r); w != 1280 || h != 800 || !strings.Contains(r.Content, "It shows the top 800 px of the page's 2300, so it is no proof of all of it") {
		t.Fatalf("what is in view: %dx%d: %s", w, h, r.Content)
	}
	r = u.try("screenshot", "full", true)
	if _, w, h := size(r); w != 1280 || h != 2300 || !strings.Contains(r.Content, "write for it seen:") {
		t.Fatalf("all of it: %dx%d: %s", w, h, r.Content)
	}
}
