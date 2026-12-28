package cloud

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/picture"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// runTool runs one of Kyro Cloud's tools on live in a project at root,
// with the progress lines it says.
func runTool(t *testing.T, live *Live, name, root string, args map[string]any) (tools.Result, []string) {
	t.Helper()
	var lines []string
	var mu sync.Mutex
	env := &tools.Env{Root: root, Progress: func(l string) { mu.Lock(); lines = append(lines, l); mu.Unlock() }}
	_, _, caps := live.Get()
	for _, tl := range Tools(live, caps) {
		if tl.Name() == name {
			return tl.Run(context.Background(), env, args), lines
		}
	}
	t.Fatalf("no tool %s", name)
	return tools.Result{}, nil
}

func liveOn(svc *Service) *Live { return NewLive(svc, State{On: true}, svc.Caps) }

// A new picture: progress said, the done event decoded, the PNG saved under
// the media folder by its date and the prompt's first words, shown as
// Media and never as Images.
func TestMakePicture(t *testing.T) {
	f := newFake(t)
	svc := f.service(nil)
	root := t.TempDir()
	res, lines := runTool(t, liveOn(svc), "make_picture", root, map[string]any{"prompt": "A red fox sitting in fresh snow at sunrise, photo", "size": "landscape"})
	if res.IsError {
		t.Fatal(res.Content)
	}
	want := filepath.Join(svc.Home, "media", filepath.Base(mustFolder(t, svc, root)), "2026-12-28-153012-a-red-fox-sitting-in-fresh.png")
	if res.Link != want || len(res.Media) != 1 || res.Media[0].Path != want || len(res.Images) != 0 {
		t.Fatalf("result: %+v", res)
	}
	m := res.Media[0]
	if m.Kind != "image" || m.MIME != "image/png" || m.Width != 64 || m.Height != 48 || len(m.SHA) != 64 || m.Data == nil {
		t.Fatalf("media: %+v", m)
	}
	if !strings.Contains(res.Content, "Made the picture with Kyro Cloud (Sparky Image, 64×48 PNG,") || !strings.Contains(res.Content, want) ||
		res.Display != "picture · 2026-12-28-153012-a-red-fox-sitting-in-fresh.png · 64×48" {
		t.Fatalf("words: %q / %q", res.Content, res.Display)
	}
	if !slices.Contains(lines, "Kyro Cloud is making the picture") {
		t.Fatalf("progress: %q", lines)
	}
	got := f.requests()[0]
	if got.path != "/v1/cloud/images/generations" || got.accept != "text/event-stream" || got.json["size"] != "landscape" || got.json["model"] != nil || got.json["n"] != nil {
		t.Fatalf("request: %+v", got)
	}
	if b, _ := os.ReadFile(want); picture.Sniff(b) != "image/png" {
		t.Fatal("the file is not the PNG")
	}
	if _, err := os.Stat(want + ".part"); !os.IsNotExist(err) {
		t.Fatal("a .part file is left")
	}
}

func mustFolder(t *testing.T, svc *Service, root string) string {
	d, err := Folder(svc.Home, root, "")
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// An older console answers JSON, with whitespace before it that kept the
// connection open; an error event and an error answer are the console's
// plain words; a picture that is not one (an HTML page) is refused.
func TestPictureAnswers(t *testing.T) {
	f := newFake(t)
	svc := f.service(nil)
	root := t.TempDir()
	f.picture = func(w http.ResponseWriter, r *http.Request, rec fakeReq) {
		w.Header().Set("Content-Type", "application/json")
		b, _ := json.Marshal(map[string]any{"data": []any{pngItem(20, 10)}, "model": "Sparky-Image"})
		fmt.Fprintf(w, "   \n  %s", b)
	}
	if res, _ := runTool(t, liveOn(svc), "make_picture", root, map[string]any{"prompt": "a cat"}); res.IsError || res.Media[0].Width != 20 {
		t.Fatalf("JSON: %+v", res)
	}
	f.picture = func(w http.ResponseWriter, r *http.Request, rec fakeReq) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: error\ndata: {\"error\":{\"code\":\"cloud_busy\",\"message\":\"Kyro Cloud's picture maker is busy with other pictures. Kyro tried for 4 minutes; try again in a few minutes.\"}}\n\n")
	}
	if res, _ := runTool(t, liveOn(svc), "make_picture", root, map[string]any{"prompt": "a cat"}); !res.IsError || !strings.HasPrefix(res.Content, "Kyro Cloud's picture maker is busy") || res.Display != res.Content {
		t.Fatalf("error event: %+v", res)
	}
	f.picture = func(w http.ResponseWriter, r *http.Request, rec fakeReq) {
		sseDone(w, []any{map[string]any{"b64_json": base64.StdEncoding.EncodeToString([]byte("<html><body>Bad gateway</body></html>"))}})
	}
	if res, _ := runTool(t, liveOn(svc), "make_picture", root, map[string]any{"prompt": "a cat"}); !res.IsError || res.Content != "Kyro Cloud sent something that is not a picture." {
		t.Fatalf("html: %+v", res)
	}
	f.picture = func(w http.ResponseWriter, r *http.Request, rec fakeReq) {
		cloudError(w, 503, "cloud_pictures_full", "Kyro Cloud cannot take more pictures in chats right now (8 conversations hold pictures). Try again in a minute, or start a new conversation.")
	}
	if res, _ := runTool(t, liveOn(svc), "make_picture", root, map[string]any{"prompt": "a cat"}); !res.IsError || !strings.HasPrefix(res.Content, "Kyro Cloud cannot take more pictures") {
		t.Fatalf("503: %+v", res)
	}
}

// Switched off for the account: the call answers the console's line, and
// the live state is off at once, so the next call answers it with no
// request; a state that is off from the start never sends one.
func TestSwitchedOffAnswersTheLine(t *testing.T) {
	f := newFake(t)
	svc := f.service(nil)
	root := t.TempDir()
	const line = "Kyro Cloud is switched off for your account. Ask the console's owner to switch it on."
	f.picture = func(w http.ResponseWriter, r *http.Request, rec fakeReq) { cloudError(w, 403, "cloud_off", line) }
	live := liveOn(svc)
	var told []State
	live.Changed = func(st State) { told = append(told, st) }
	if res, _ := runTool(t, live, "make_picture", root, map[string]any{"prompt": "a cat"}); !res.IsError || res.Content != line {
		t.Fatalf("first: %+v", res)
	}
	if _, st, _ := live.Get(); st.On || st.Code != CodeOff || len(told) != 1 {
		t.Fatalf("live: %+v, told %v", st, told)
	}
	n := len(f.requests())
	if res, _ := runTool(t, live, "make_song", root, map[string]any{"prompt": "a song"}); !res.IsError || res.Content != line || len(f.requests()) != n {
		t.Fatalf("second: %+v (%d requests, was %d)", res, len(f.requests()), n)
	}
	off := NewLive(nil, State{Code: CodeSignedOut, Line: "Kyro Cloud needs your Kyro sign-in on kyro: sign in with /connect."}, Defaults())
	if res, _ := runTool(t, off, "retouch_picture", root, map[string]any{"image": "a.png", "action": "upscale"}); !res.IsError || !strings.HasPrefix(res.Content, "Kyro Cloud needs your Kyro sign-in on kyro") {
		t.Fatalf("signed out: %+v", res)
	}
	// A subagent never uses them.
	env := &tools.Env{Root: root, Sub: "explorer"}
	if res := (pictureTool{live: liveOn(svc)}).Run(context.Background(), env, map[string]any{"prompt": "x"}); !res.IsError || !strings.Contains(res.Content, "main conversation only") {
		t.Fatalf("subagent: %+v", res)
	}
}

// A call that went out signed out reads the sign-in's own line (the
// transport's made 401, with provider.SignInHeader), never "HTTP 401".
func TestSignedOutCallSaysTheSignInLine(t *testing.T) {
	f := newFake(t)
	svc := f.service(nil)
	for given, want := range map[string]string{
		"Not signed in to this Kyro console: sign in with /connect.": "Kyro Cloud needs your Kyro sign-in on kyro: sign in with /connect.",
		"Your Kyro sign-in has ended: sign in again with /connect.":  "Your Kyro sign-in has ended: sign in again with /connect.",
	} {
		f.picture = func(w http.ResponseWriter, r *http.Request, rec fakeReq) {
			w.Header().Set(provider.SignInHeader, given)
			cloudError(w, 401, "sign_in", given)
		}
		if res, _ := runTool(t, liveOn(svc), "make_picture", t.TempDir(), map[string]any{"prompt": "a cat"}); !res.IsError || res.Content != want || strings.Contains(res.Content, "HTTP") {
			t.Fatalf("%s: %+v", given, res)
		}
	}
}

// A change sends the console what it takes, in its parts: the prompt, steps
// (8 with fine), one picture as image or 2-3 as image[]; never size, model,
// n or response_format, which the console writes itself. A 4000×3000
// picture goes fitted within 2048 and 4 MP.
func TestEditParts(t *testing.T) {
	f := newFake(t)
	svc := f.service(nil)
	root := t.TempDir()
	big := pngOf(4000, 3000)
	os.WriteFile(filepath.Join(root, "big.png"), big, 0o644)
	os.WriteFile(filepath.Join(root, "b.png"), pngOf(300, 200), 0o644)
	os.WriteFile(filepath.Join(root, "mask.png"), pngOf(300, 200), 0o644)
	res, lines := runTool(t, liveOn(svc), "make_picture", root, map[string]any{"prompt": "make the sky purple", "images": []any{"big.png"}, "size": "portrait", "fine": true})
	if res.IsError || !strings.HasPrefix(res.Content, "Changed the picture") || !strings.Contains(res.Content, "a change keeps the first picture's shape") {
		t.Fatalf("%+v", res)
	}
	got := f.requests()[0]
	if got.path != "/v1/cloud/images/edits" || !slices.Equal(got.parts, []string{"prompt", "steps", "image"}) || got.fields["steps"] != "8" {
		t.Fatalf("parts: %+v", got)
	}
	if w, h, _ := picture.Size(got.files["image"][0]); w != 2048 || h != 1536 {
		t.Fatalf("fitted to %d×%d", w, h)
	}
	if !slices.ContainsFunc(lines, func(l string) bool { return strings.Contains(l, "scaled from 4000×3000 to 2048×1536") }) {
		t.Fatalf("progress: %q", lines)
	}
	runTool(t, liveOn(svc), "make_picture", root, map[string]any{"prompt": "put them together", "images": []any{"b.png", "b.png"}, "mask": "mask.png"})
	got = f.requests()[1]
	if !slices.Equal(got.parts, []string{"prompt", "steps", "image[]", "image[]", "mask"}) || got.fields["steps"] != "4" {
		t.Fatalf("two pictures: %+v", got.parts)
	}
	for _, r := range f.requests() {
		for _, p := range r.parts {
			if p == "size" || p == "model" || p == "n" || p == "response_format" {
				t.Fatalf("sent %s", p)
			}
		}
	}
	// Inputs Kyro Cloud does not take are said plainly.
	os.WriteFile(filepath.Join(root, "page.html"), []byte("<html></html>"), 0o644)
	os.WriteFile(filepath.Join(root, "photo.jpg.png"), []byte("not really"), 0o644)
	for args, want := range map[string]string{
		`["missing.png"]`: "There is no picture at missing.png.",
		`["page.html"]`:   "page.html is not a PNG, JPEG or WebP picture.",
	} {
		var list []any
		json.Unmarshal([]byte(args), &list)
		if res, _ := runTool(t, liveOn(svc), "make_picture", root, map[string]any{"prompt": "x", "images": list}); !res.IsError || res.Content != want {
			t.Errorf("%s: %q", args, res.Content)
		}
	}
	if res, _ := runTool(t, liveOn(svc), "make_picture", root, map[string]any{"prompt": "x", "images": []any{"b.png"}, "mask": "page.html"}); !res.IsError || !strings.Contains(res.Content, "a mask must be one") {
		t.Errorf("mask: %q", res.Content)
	}
}

// A 413 makes the pictures smaller (long edge 1536) and sends them again,
// once.
func TestTooLargeShrinksOnce(t *testing.T) {
	f := newFake(t)
	svc := f.service(nil)
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "big.png"), pngOf(4000, 3000), 0o644)
	calls, always := 0, false
	f.picture = func(w http.ResponseWriter, r *http.Request, rec fakeReq) {
		calls++
		if calls == 1 || always {
			cloudError(w, 413, "too_large", "The pictures are larger than Kyro Cloud takes (32 MB in all).")
			return
		}
		sseDone(w, []any{pngItem(64, 48)})
	}
	res, _ := runTool(t, liveOn(svc), "make_picture", root, map[string]any{"prompt": "x", "images": []any{"big.png"}})
	reqs := f.requests()
	if res.IsError || len(reqs) != 2 {
		t.Fatalf("%+v, %d requests", res, len(reqs))
	}
	if w, h, _ := picture.Size(reqs[1].files["image"][0]); w != 1536 || h != 1152 {
		t.Fatalf("again at %d×%d", w, h)
	}
	always = true // every try 413: refused after the one smaller try
	if res, _ := runTool(t, liveOn(svc), "make_picture", root, map[string]any{"prompt": "x", "images": []any{"big.png"}}); !res.IsError || len(f.requests()) != 4 {
		t.Fatalf("twice: %+v %d", res, len(f.requests()))
	}
}

// Another app of the account is making a picture (429 cloud_queue): Kyro
// waits its Retry-After and tries again.
func TestQueueWaitsRetryAfter(t *testing.T) {
	f := newFake(t)
	var slept []time.Duration
	svc := f.service(&slept)
	calls := 0
	f.picture = func(w http.ResponseWriter, r *http.Request, rec fakeReq) {
		if calls++; calls == 1 {
			cloudError(w, 429, "cloud_queue", "One of your pictures is still being made. Wait for it.", "Retry-After", "7", "X-Should-Retry", "true")
			return
		}
		sseDone(w, []any{pngItem(8, 8)})
	}
	res, lines := runTool(t, liveOn(svc), "make_picture", t.TempDir(), map[string]any{"prompt": "x"})
	if res.IsError || !slices.Equal(slept, []time.Duration{7 * time.Second}) || !slices.Contains(lines, "Waiting for your other Kyro Cloud picture to finish") {
		t.Fatalf("%+v slept %v lines %q", res, slept, lines)
	}
}

// Two pictures at once in one process are made one after the other.
func TestOnePictureAtATime(t *testing.T) {
	f := newFake(t)
	f.hold = 150 * time.Millisecond
	svc := f.service(nil)
	root := t.TempDir()
	var wg sync.WaitGroup
	for i := range 2 {
		wg.Go(func() {
			if res, _ := runTool(t, liveOn(svc), "make_picture", root, map[string]any{"prompt": fmt.Sprintf("picture %d", i)}); res.IsError {
				t.Error(res.Content)
			}
		})
	}
	wg.Wait()
	if f.most != 1 || len(f.requests()) != 2 {
		t.Fatalf("at most %d at once, %d requests", f.most, len(f.requests()))
	}
}

// Names: a clash gets -2; save_as is in the project, takes the file's real
// extension and never overwrites.
func TestNamesAndSaveAs(t *testing.T) {
	f := newFake(t)
	svc := f.service(nil)
	root := t.TempDir()
	a, _ := runTool(t, liveOn(svc), "make_picture", root, map[string]any{"prompt": "Hero banner!"})
	b, _ := runTool(t, liveOn(svc), "make_picture", root, map[string]any{"prompt": "Hero banner!"})
	if filepath.Base(a.Link) != "2026-12-28-153012-hero-banner.png" || filepath.Base(b.Link) != "2026-12-28-153012-hero-banner-2.png" {
		t.Fatalf("names: %s %s", a.Link, b.Link)
	}
	c, _ := runTool(t, liveOn(svc), "make_picture", root, map[string]any{"prompt": "hero", "save_as": "assets/hero.jpg"})
	if want := filepath.Join(root, "assets", "hero.png"); c.IsError || c.Link != want {
		t.Fatalf("save_as: %+v", c)
	}
	d, _ := runTool(t, liveOn(svc), "make_picture", root, map[string]any{"prompt": "hero", "save_as": "assets/hero.png"})
	if !d.IsError || d.Content != "There is already a file at "+filepath.Join(root, "assets", "hero.png")+". Give another save_as." {
		t.Fatalf("taken: %+v", d)
	}
	if slugOf("   ", "picture") != "picture" || slugOf("Ünïcode ü and 123 more words than six here", "x") != "ncode-and-123-more-words-than" {
		t.Fatalf("slug: %q %q", slugOf("   ", "picture"), slugOf("Ünïcode ü and 123 more words than six here", "x"))
	}
	custom := filepath.Join(t.TempDir(), "made", "{project}")
	if dir, _ := Folder(svc.Home, root, custom); !strings.HasSuffix(dir, filepath.Base(mustFolder(t, svc, root))) || strings.Contains(dir, "{project}") {
		t.Fatalf("custom folder: %s", dir)
	}
}

// A save_as that names a folder is refused before anything is sent: "."
// and "assets/.." would have written <project>.png beside the project,
// "assets/" and the folder assets an assets.png beside the folder.
func TestSaveAsFolderRefused(t *testing.T) {
	f := newFake(t)
	svc := f.service(nil)
	root := filepath.Join(t.TempDir(), "proj")
	os.MkdirAll(filepath.Join(root, "assets"), 0o755)
	os.WriteFile(filepath.Join(root, "face.png"), pngOf(64, 64), 0o644)
	for _, c := range []struct{ tool, saveAs, example string }{
		{"make_picture", ".", "picture.png"},
		{"make_picture", "assets/..", "picture.png"},
		{"make_picture", "assets/", "assets/picture.png"},
		{"make_picture", `assets\`, "assets/picture.png"},
		{"make_picture", "assets", "assets/picture.png"},
		{"make_picture", root, filepath.ToSlash(filepath.Join(root, "picture.png"))},
		{"retouch_picture", ".", "picture.gif"},
		{"make_song", "assets/x/..", "assets/song.mp3"},
	} {
		args := map[string]any{"prompt": "a fox", "save_as": c.saveAs}
		if c.tool == "retouch_picture" {
			args = map[string]any{"image": "face.png", "action": "animate", "save_as": c.saveAs}
		}
		res, _ := runTool(t, liveOn(svc), c.tool, root, args)
		if want := "save_as " + c.saveAs + " is a folder: give it a file name, such as " + c.example + "."; !res.IsError || res.Content != want {
			t.Errorf("%s %q: %+v, want %q", c.tool, c.saveAs, res, want)
		}
	}
	if n := len(f.requests()); n != 0 {
		t.Fatalf("%d requests were sent", n)
	}
	for _, p := range []string{root + ".png", root + ".gif", root + ".mp3", filepath.Join(root, "assets.png")} {
		if _, err := os.Stat(p); err == nil {
			t.Errorf("%s was written", p)
		}
	}
	// A file in the folder is fine, its extension the file's own.
	if res, _ := runTool(t, liveOn(svc), "make_picture", root, map[string]any{"prompt": "a fox", "save_as": "assets/fox.jpg"}); res.IsError || res.Link != filepath.Join(root, "assets", "fox.png") {
		t.Fatalf("a file: %+v", res)
	}
	// A refused save_as makes no folder.
	os.WriteFile(filepath.Join(root, "x.png"), []byte("mine"), 0o644)
	if res, _ := runTool(t, liveOn(svc), "make_picture", root, map[string]any{"prompt": "a fox", "save_as": "x.png"}); !res.IsError {
		t.Fatalf("taken: %+v", res)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "x.png")); string(b) != "mine" {
		t.Fatal("the user's x.png was written over")
	}
}

// Upscaling a 1024×1024 picture 4× would pass 4 MP: Kyro sends 2× and the
// result says so. A small one goes 4×.
func TestUpscaleStaysWithin4MP(t *testing.T) {
	f := newFake(t)
	svc := f.service(nil)
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "big.png"), pngOf(1024, 1024), 0o644)
	os.WriteFile(filepath.Join(root, "small.png"), pngOf(400, 400), 0o644)
	res, _ := runTool(t, liveOn(svc), "retouch_picture", root, map[string]any{"image": "big.png", "action": "upscale", "scale": 4})
	got := f.requests()[0]
	if res.IsError || got.path != "/v1/cloud/images/upscale" || got.fields["scale"] != "2" || !strings.Contains(res.Content, "made 2× so it stays within 4 megapixels") {
		t.Fatalf("%+v / %+v", res, got)
	}
	runTool(t, liveOn(svc), "retouch_picture", root, map[string]any{"image": "small.png", "action": "upscale"})
	if got := f.requests()[1]; got.fields["scale"] != "4" || !slices.Equal(got.parts, []string{"scale", "image"}) {
		t.Fatalf("small: %+v", got)
	}
	runTool(t, liveOn(svc), "retouch_picture", root, map[string]any{"image": "small.png", "action": "remove_background"})
	if got := f.requests()[2]; got.path != "/v1/cloud/images/remove-background" || !slices.Equal(got.parts, []string{"image"}) {
		t.Fatalf("remove background: %+v", got)
	}
}

// An animation: the GIF and the WebP saved, one Media item (the GIF) with
// its first frame as a PNG still, saved beside it, and the WebP in Also.
func TestAnimateSavesBoth(t *testing.T) {
	f := newFake(t)
	svc := f.service(nil)
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "face.png"), pngOf(300, 300), 0o644)
	f.picture = func(w http.ResponseWriter, r *http.Request, rec fakeReq) {
		g, wp := gifOf(), webpOf()
		sseDone(w, []any{map[string]any{"b64_json": base64.StdEncoding.EncodeToString(g), "mime": "image/gif", "width": 32, "height": 32, "bytes": len(g), "frames": 2},
			map[string]any{"b64_json": base64.StdEncoding.EncodeToString(wp), "mime": "image/webp", "bytes": len(wp)}})
	}
	res, _ := runTool(t, liveOn(svc), "retouch_picture", root, map[string]any{"image": "face.png", "action": "animate", "motion": "wink"})
	if res.IsError || len(res.Media) != 1 {
		t.Fatalf("%+v", res)
	}
	m := res.Media[0]
	if m.MIME != "image/gif" || picture.Sniff(m.Poster) != "image/png" || len(m.Also) != 1 || !strings.HasSuffix(m.Also[0], ".webp") {
		t.Fatalf("media: %+v", m)
	}
	for _, p := range []string{m.Path, m.Also[0], strings.TrimSuffix(m.Path, ".gif") + ".poster.png"} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	if !strings.Contains(res.Content, "saved the animation as "+m.Path+" and "+m.Also[0]) || !strings.Contains(filepath.Base(m.Path), "face-wink-animated") {
		t.Fatalf("content: %s", res.Content)
	}
	if got := f.requests()[0]; got.fields["motion"] != "wink" {
		t.Fatalf("motion: %+v", got)
	}
	// With save_as the WebP and the still go beside the GIF, never over a
	// file that is there: the user's own anim.poster.png stays.
	mine := filepath.Join(root, "anim.poster.png")
	os.WriteFile(mine, []byte("mine"), 0o644)
	res, _ = runTool(t, liveOn(svc), "retouch_picture", root, map[string]any{"image": "face.png", "action": "animate", "save_as": "anim.gif"})
	if res.IsError || len(res.Media) != 1 {
		t.Fatalf("save_as: %+v", res)
	}
	m = res.Media[0]
	if m.Path != filepath.Join(root, "anim.gif") || len(m.Also) != 1 || m.Also[0] != filepath.Join(root, "anim.webp") {
		t.Fatalf("save_as: %s %v", m.Path, m.Also)
	}
	if b, _ := os.ReadFile(mine); string(b) != "mine" {
		t.Fatal("the user's anim.poster.png was written over")
	}
	if b, err := os.ReadFile(filepath.Join(root, "anim.poster-2.png")); err != nil || picture.Sniff(b) != "image/png" {
		t.Fatalf("the still: %v", err)
	}
	// Again with anim.gif's name free but the WebP's taken: anim-2.webp.
	os.Rename(filepath.Join(root, "anim.gif"), filepath.Join(root, "moved.gif"))
	res, _ = runTool(t, liveOn(svc), "retouch_picture", root, map[string]any{"image": "face.png", "action": "animate", "save_as": "anim.gif"})
	if res.IsError || res.Media[0].Also[0] != filepath.Join(root, "anim-2.webp") {
		t.Fatalf("webp taken: %+v", res)
	}
}

// A song: its start told to wait (429, Retry-After 1), then polled through
// writing the lyrics, queued and running, then downloaded into a .part file
// renamed when whole, with its .txt beside it.
func TestSong(t *testing.T) {
	f := newFake(t)
	var slept []time.Duration
	svc := f.service(&slept)
	root := t.TempDir()
	starts := 0
	f.songStart = func(w http.ResponseWriter) bool {
		if starts++; starts == 1 {
			cloudError(w, 429, "cloud_queue", "Kyro Cloud is making other songs. Try again in 1 seconds.", "Retry-After", "1", "X-Should-Retry", "true")
			return true
		}
		return false
	}
	one := 1
	f.songStates = []map[string]any{{"status": "writing_lyrics"}, {"status": "queued", "queue_position": one}, {"status": "running"},
		{"status": "succeeded", "title": "Fox Steps", "style": "folk, acoustic guitar", "lyrics": "[Verse 1]\nSoft steps in the snow", "format": "wav", "duration_s": 1.0}}
	res, lines := runTool(t, liveOn(svc), "make_song", root, map[string]any{"prompt": "A song called Fox Steps", "duration_s": 20, "format": "wav"})
	if res.IsError {
		t.Fatal(res.Content)
	}
	if len(res.Media) != 1 || res.Media[0].Kind != "audio" || res.Media[0].MIME != "audio/wav" || res.Media[0].Title != "Fox Steps" || res.Media[0].Data != nil {
		t.Fatalf("media: %+v", res.Media)
	}
	path := res.Media[0].Path
	if filepath.Base(path) != "2026-12-28-153012-fox-steps.wav" || res.Display != "song · 2026-12-28-153012-fox-steps.wav · 0:01" {
		t.Fatalf("%s / %s", path, res.Display)
	}
	if b, _ := os.ReadFile(path); !bytes.Equal(b, f.audio) {
		t.Fatal("the file is not the song")
	}
	if _, err := os.Stat(path + ".part"); !os.IsNotExist(err) {
		t.Fatal("a .part file is left")
	}
	txt, _ := os.ReadFile(strings.TrimSuffix(path, ".wav") + ".txt")
	if !strings.HasPrefix(string(txt), "Title: Fox Steps\nStyle: folk, acoustic guitar\nMade with Kyro Cloud (sparky-music-flash) on 2026-12-28. Personal use only") ||
		!strings.Contains(string(txt), "Soft steps in the snow") {
		t.Fatalf("txt: %q", txt)
	}
	for _, want := range []string{"Kyro Cloud is making other songs; trying again in 1 s", "Writing the lyrics…", "Queued (1 ahead)…"} {
		if !slices.Contains(lines, want) {
			t.Errorf("no progress %q in %q", want, lines)
		}
	}
	if !strings.Contains(res.Content, `Made the song "Fox Steps" with Kyro Cloud (sparky-music-flash, 0:01 WAV,`) || !strings.Contains(res.Content, "Lyrics as sung: [Verse 1]") ||
		!strings.HasSuffix(res.Content, "Personal use only.") || slept[0] != time.Second {
		t.Fatalf("content: %s / slept %v", res.Content, slept)
	}
	sent := f.requests()[1].json
	if sent["duration"] != float64(20) || sent["format"] != "wav" || sent["model"] != nil {
		t.Fatalf("sent: %v", sent)
	}
	// song_id fetches the one still being made: no new start.
	f.polled = 3
	before := len(f.requests())
	res, _ = runTool(t, liveOn(svc), "make_song", root, map[string]any{"prompt": "x", "song_id": "ks1_abcdefghijklmnopqrstuvwxyz0123456789"})
	for _, r := range f.requests()[before:] {
		if r.method == http.MethodPost {
			t.Fatal("song_id started a new song")
		}
	}
	if res.IsError || !strings.HasSuffix(res.Media[0].Path, "fox-steps-2.wav") {
		t.Fatalf("song_id: %+v", res)
	}
	// What the console would refuse is refused first.
	for args, want := range map[string]string{
		`{"prompt":"x","duration_s":400}`:                "Songs can be at most 5 minutes for your account.",
		`{"prompt":"x","duration_s":200,"format":"wav"}`: "A WAV song can be at most 2 minutes here; ask for mp3 for a longer one.",
	} {
		var a map[string]any
		json.Unmarshal([]byte(args), &a)
		if res, _ := runTool(t, liveOn(svc), "make_song", root, a); !res.IsError || res.Content != want {
			t.Errorf("%s: %q", args, res.Content)
		}
	}
}

// Esc while Kyro waits for a song, or Kyro's own wait running out, leaves
// it running at Kyro Cloud: the result gives its id and how to fetch it,
// and is no failure.
func TestSongStopped(t *testing.T) {
	f := newFake(t)
	svc := f.service(nil)
	f.songStates = []map[string]any{{"status": "running"}}
	ctx, cancel := context.WithCancel(context.Background())
	polls := 0
	svc.Sleep = func(c context.Context, d time.Duration) error {
		if polls++; polls == 2 {
			cancel()
		}
		return c.Err()
	}
	_, err := svc.Song(ctx, SongRequest{Prompt: "x", Root: t.TempDir()}, nil)
	var st *Stopped
	if !errors.As(err, &st) || st.SongID != "ks1_abcdefghijklmnopqrstuvwxyz0123456789" || st.Waited {
		t.Fatalf("Esc: %v", err)
	}
	old := songWait
	songWait = func(int) time.Duration { return 80 * time.Millisecond }
	defer func() { songWait = old }()
	svc.Sleep = func(c context.Context, d time.Duration) error { time.Sleep(20 * time.Millisecond); return c.Err() }
	res := (songTool{live: liveOn(svc), max: 300}).Run(context.Background(), &tools.Env{Root: t.TempDir()}, map[string]any{"prompt": "x"})
	if res.IsError || res.Content != `The song is still being made by Kyro Cloud (id ks1_abcdefghijklmnopqrstuvwxyz0123456789). Call make_song with song_id "ks1_abcdefghijklmnopqrstuvwxyz0123456789" to get it; Kyro Cloud keeps it for 24 hours.` ||
		res.Display != "song still being made · Kyro stopped waiting" {
		t.Fatalf("past the wait: %+v", res)
	}
}

// The SSE reader takes a done event far larger than a plain reader's line
// (a picture of 20 MB of base64).
func TestSSEReadsAHugeLine(t *testing.T) {
	big := strings.Repeat("A", 20<<20)
	in := ": kyro-ping\n\nevent: progress\ndata: {\"text\":\"a\"}\n\nevent: done\ndata: " + big + "\n\n"
	r := newSSE(strings.NewReader(in))
	ev, data, err := r.next()
	if err != nil || ev != "progress" || string(data) != `{"text":"a"}` {
		t.Fatalf("first: %q %q %v", ev, data, err)
	}
	ev, data, err = r.next()
	if err != nil || ev != "done" || len(data) != len(big) {
		t.Fatalf("done: %q %d %v", ev, len(data), err)
	}
	if _, _, err := r.next(); err == nil {
		t.Fatal("no end")
	}
	two := newSSE(strings.NewReader("data: one\ndata: two\n\n"))
	if _, d, _ := two.next(); string(d) != "one\ntwo" {
		t.Fatalf("two data lines: %q", d)
	}
}

// Probe reads the console's answer: on with its caps; off, signed out, not
// set up (a 404 of an older console too) with their lines; no answer is
// unreachable.
func TestProbe(t *testing.T) {
	f := newFake(t)
	base := f.srv.URL + "/v1/cloud"
	caps, st := Probe(context.Background(), f.srv.Client(), base, "kyro")
	if !st.On || caps.Upstream != "ok" || caps.Songs.Duration.Max != 300 || len(caps.PictureTools()) != 4 {
		t.Fatalf("on: %+v %+v", st, caps)
	}
	cases := []struct {
		answer func(w http.ResponseWriter)
		code   string
		line   string
	}{
		{func(w http.ResponseWriter) { cloudError(w, 403, "cloud_off", offLine) }, CodeOff, offLine},
		{func(w http.ResponseWriter) {
			cloudError(w, 403, "cloud_off_all", "Kyro Cloud is switched off on this console.")
		}, CodeOffAll, "Kyro Cloud is switched off on this console."},
		{func(w http.ResponseWriter) {
			cloudError(w, 503, "cloud_not_set_up", "Kyro Cloud is not set up on this console.", "X-Should-Retry", "false")
		}, CodeNotSetUp, "Kyro Cloud is not set up on this console."},
		{func(w http.ResponseWriter) {
			writeJSON(w, 404, map[string]any{"error": map[string]any{"code": "not_found"}})
		}, CodeNotSetUp,
			"Kyro Cloud is not on kyro (it may be running an older version). Pick another model with /model."},
		{func(w http.ResponseWriter) {
			w.Header().Set(provider.SignInHeader, "Not signed in to this Kyro console: sign in with /connect.")
			cloudError(w, 401, "sign_in", "x")
		}, CodeSignedOut, "Kyro Cloud needs your Kyro sign-in on kyro: sign in with /connect."},
		{func(w http.ResponseWriter) { w.WriteHeader(502) }, CodeUnreachable, ""},
	}
	for _, c := range cases {
		f.status = c.answer
		_, st := Probe(context.Background(), f.srv.Client(), base, "kyro")
		if st.On || st.Code != c.code || c.line != "" && st.Line != c.line {
			t.Errorf("%s: %+v", c.code, st)
		}
		if st.Answered() == (c.code == CodeUnreachable) {
			t.Errorf("%s: answered %v", c.code, st.Answered())
		}
	}
	f.status = func(w http.ResponseWriter) { time.Sleep(300 * time.Millisecond) }
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, st := Probe(ctx, f.srv.Client(), base, "kyro"); st.Code != CodeUnreachable {
		t.Errorf("timeout: %+v", st)
	}
}

// The three definitions together stay within 700 tokens (Kyro's 3.5
// characters a token): they are in every request of a signed-in session.
// make_song's longest song is the account's.
func TestToolsBudget(t *testing.T) {
	var defs []provider.ToolDef
	for _, tl := range Tools(NewLive(nil, State{}, Caps{}), Defaults()) {
		defs = append(defs, tools.Def(tl))
	}
	if len(defs) != 3 || defs[0].Function.Name != "make_picture" || defs[1].Function.Name != "retouch_picture" || defs[2].Function.Name != "make_song" {
		t.Fatalf("tools: %v", defs)
	}
	b, _ := json.Marshal(defs)
	tokens := float64(len(b)) / 3.5
	t.Logf("cloud tools: %d characters, ~%.0f tokens", len(b), tokens)
	if tokens > 700 {
		t.Fatalf("%d characters, ~%.0f tokens: over 700", len(b), tokens)
	}
	if !strings.Contains(string(b), `"maximum":300`) || !strings.Contains(string(b), "wav up to 120 s") {
		t.Fatalf("the account's caps are not in it: %s", b)
	}
	// No picture tools: no retouch_picture; no songs: no make_song.
	c := Defaults()
	c.Images.Tools, c.Songs = nil, nil
	if n := len(Tools(nil, c)); n != 1 {
		t.Fatalf("%d tools without picture tools and songs", n)
	}
	// Same caps, same bytes.
	again, _ := json.Marshal(func() []provider.ToolDef {
		var d []provider.ToolDef
		for _, tl := range Tools(nil, Defaults()) {
			d = append(d, tools.Def(tl))
		}
		return d
	}())
	if !bytes.Equal(b, again) {
		t.Fatal("the same caps gave other bytes")
	}
}

// A console with no Kyro Cloud (an older one, after a rollback) answers 404
// on every /v1/cloud route: the call says so in Kyro's line.
func TestOlderConsoleSaysNotOn(t *testing.T) {
	f := newFake(t)
	svc := f.service(nil)
	f.picture = func(w http.ResponseWriter, r *http.Request, rec fakeReq) {
		writeJSON(w, 404, map[string]any{"error": map[string]any{"code": "not_found", "message": "no such route"}})
	}
	res, _ := runTool(t, liveOn(svc), "make_picture", t.TempDir(), map[string]any{"prompt": "x"})
	if !res.IsError || res.Content != "Kyro Cloud is not on kyro (it may be running an older version). Pick another model with /model." {
		t.Fatalf("%+v", res)
	}
}
