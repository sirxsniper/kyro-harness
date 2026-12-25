package tools

import (
	"os"
	"path/filepath"
	"slices"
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
