package tools

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// pageWork is a project whose files changed as written: each a page, a
// style sheet or a script, with its body.
func pageWork(t *testing.T, files map[string]string) (*Env, string) {
	t.Helper()
	root := t.TempDir()
	env := &Env{Root: root, TmpDir: t.TempDir(), State: NewState()}
	var names []string
	for name := range files {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		p := filepath.Join(root, name)
		os.WriteFile(p, []byte(files[name]), 0o644)
		markFile(env, p, nil, fileHead(p), true)
	}
	env.State.inRoot(root)
	return env, root
}

// A style sheet and a script are pictured by the pages that load them: a
// page of its own asks for its own pictures once, never for those of "any
// page" beside them; where no page changed, they ask for any page's, once.
func TestStylesPicturedByTheirPage(t *testing.T) {
	withBrowser(t, true)
	env, _ := pageWork(t, map[string]string{
		"index.html": `<!doctype html><link rel="stylesheet" href="style.css"><h1>Harbour Beans</h1><script src="app.js"></script>`,
		"style.css":  "body{margin:0}\n.hero{display:flex}\n",
		"app.js":     "document.title = 'x';\n",
	})
	s := env.State
	want := []string{ShotWideName + " of index.html", ShotNarrowName + " of index.html"}
	if got := s.ShotsMissing(); !slices.Equal(got, want) {
		t.Fatalf("missing: %q", got)
	}
	before := s.now()
	s.AddPicture(Pic{Address: "http://localhost:8262/", Place: "/", W: 1280, H: 800, Full: true})
	if got := s.PictureStanding("", before); got != "Still to take after your last change: "+ShotNarrowName+" of index.html." {
		t.Fatalf("still to take: %q", got)
	}
	css, _ := pageWork(t, map[string]string{"style.css": "body{margin:0}\n.hero{display:flex}\n"})
	if got := css.State.ShotsMissing(); !slices.Equal(got, []string{ShotWideName, ShotNarrowName}) {
		t.Fatalf("a style sheet alone: %q", got)
	}
}

// A picture at a phone's width says what Kyro measured of the page that
// may not fit it, for the review to judge.
func TestMeasuredAtPhoneWidth(t *testing.T) {
	withBrowser(t, true)
	env, _ := pageWork(t, map[string]string{"index.html": "<!doctype html><h1>Shop</h1>\n<p>Open daily.</p>\n"})
	p, look := addPicture(env, Pic{Address: "http://localhost:8000/", Place: "/", W: 390, H: 844, Full: true,
		Layout: []string{`h1 "Harbour Beans" is 177 px wide, beside a block 87 px wide`}}, nil)
	if !strings.HasSuffix(look, ` Kyro measured at 390 px: h1 "Harbour Beans" is 177 px wide, beside a block 87 px wide. Say in wrong: whether each is a fault.`) || p.Reviewed {
		t.Fatalf("measured: %s", look)
	}
	if _, look := addPicture(env, Pic{Address: "http://localhost:8000/", Place: "/", W: 1280, H: 800, Full: true}, nil); strings.Contains(look, "measured") {
		t.Fatalf("nothing measured: %s", look)
	}
}

// squeezedPage is a hero that keeps its picture beside its text at a
// phone's width, unless stacked; a short footer row and a price row sit
// side by side on one line, as they may.
func squeezedPage(stacked bool) string {
	stack := ""
	if stacked {
		stack = "@media (max-width: 480px) { .hero { flex-direction: column } }"
	}
	return `<!doctype html><meta name="viewport" content="width=device-width, initial-scale=1">
<style>body{margin:0;font:16px sans-serif} .hero{display:flex;gap:16px;padding:20px} .cup{width:160px;height:120px;flex:none;background:#c98a4b}
.text{flex:1} h1{font-size:34px;margin:0} .row{display:flex;justify-content:space-between;padding:0 20px} ` + stack + `</style>
<div class="hero"><div class="text"><h1>Harbour Beans</h1><p>Freshly roasted by the harbour, brewed to slow you down.</p></div><div class="cup"></div></div>
<div class="row"><h3>Espresso</h3><span>$3.50</span></div>
<footer class="row"><p>© 2026 Harbour Beans</p><p>Made by the water</p></footer>`
}

// A picture at a phone's width says what Kyro measured of the page that
// does not fit it: a row of text squeezed beside a block, and a page wider
// than the view; a page that stacks, and short rows on one line, say
// nothing.
func TestPhonePictureMeasuresTheLayout(t *testing.T) {
	if FindBrowser() == "" {
		t.Skip("no browser installed")
	}
	env := newEnv(t)
	env.State.MarkChanged(filepath.Join(env.Root, "style.css"))
	shoot := func(page string, w int) string {
		t.Helper()
		r := run(t, env, Screenshot{}, map[string]any{"url": serve(t, "", page), "width": w, "height": 844})
		if r.IsError {
			t.Fatalf("%+v", r)
		}
		return r.Content
	}
	got := shoot(squeezedPage(false), 390)
	if !strings.Contains(got, ` Kyro measured at 390 px: h1 "Harbour Beans" is `) || !strings.Contains(got, `; p "Freshly roasted by the harbour`) ||
		!strings.Contains(got, "beside a block 160 px wide") || strings.Contains(got, "Espresso") || strings.Contains(got, "2026") {
		t.Fatalf("a hero that did not stack: %s", got)
	}
	if got := shoot(squeezedPage(true), 390); strings.Contains(got, "measured") {
		t.Fatalf("a hero that stacks: %s", got)
	}
	if got := shoot(squeezedPage(false), 1280); strings.Contains(got, "measured") {
		t.Fatalf("wide, nothing is measured: %s", got)
	}
	wide := squeezedPage(true) + `<div style="width:600px;height:10px"></div>`
	if got := shoot(wide, 390); !strings.Contains(got, "Kyro measured at 390 px: the page is 600 px wide, so it scrolls sideways by 210 px. Say in wrong:") {
		t.Fatalf("a page wider than the phone: %s", got)
	}
}
